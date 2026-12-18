package catalogwrite

import (
	"context"
	"errors"
	"slices"
	"strings"

	"go.laravel.com/db"

	"app/models"
)

// Batch is preloaded catalog state for applying many import-style rows
// (see ApplyRows) inside one caller transaction without re-reading the
// workspace's categories, products, tiers, and prices for every row.
//
// It is the single writer of import rows: ApplyRows applies each row
// through the same writeProduct/writeTier rules the single-row
// operations (UpsertProduct, UpsertTier) use, and the same price limits
// as SetPrice, so
// there is no second row pipeline to keep in sync. The caller validates
// that priceListID belongs to the workspace before building the batch;
// the batch never re-checks it.
type Batch struct {
	workspaceID   int64
	priceListID   int64
	categories    map[string]models.Category       // by slug
	categorySlugs map[string]string                // trimmed category name -> slug
	products      map[string]models.Product        // by SKU
	tierLists     map[int64][]models.PackagingTier // product ID -> tiers
	prices        map[int64]models.PriceListItem   // tier ID -> item in priceListID
}

// Row is one import-style row for Batch.ApplyRows. Category decides the
// product's category by name: nil leaves any stored category alone, and
// the patch's CategoryID is ignored. A nil PriceCents leaves any stored
// price alone; clearing a price stays SetPrice's job.
type Row struct {
	Category   *string
	Patch      ProductPatch
	Tier       TierInput
	PriceCents *int64
}

// RowError reports one row ApplyRows rejected. Index is the row's
// position in the slice passed to ApplyRows; Err is the failing step's
// error (match with errors.Is).
type RowError struct {
	Index int
	SKU   string
	Err   error
}

func (e RowError) Error() string {
	if e.Err == nil {
		return "catalogwrite: row failed"
	}
	return e.Err.Error()
}

func (e RowError) Unwrap() error { return e.Err }

// NewBatch preloads the categories named by categoryNames, the products
// with the given SKUs, their packaging tiers, and those tiers' prices in
// priceListID. Lists may repeat or name records that do not exist yet;
// missing categories and products are created by ApplyRows.
func (w Writer) NewBatch(ctx context.Context, priceListID int64, categoryNames, skus []string) (*Batch, error) {
	b := &Batch{
		workspaceID: w.workspaceID, priceListID: priceListID,
		categories: map[string]models.Category{}, categorySlugs: map[string]string{},
		products:  map[string]models.Product{},
		tierLists: map[int64][]models.PackagingTier{},
		prices:    map[int64]models.PriceListItem{},
	}
	slugs := []string{}
	seenSlug := map[string]bool{}
	for _, name := range categoryNames {
		if slug := Slug(strings.TrimSpace(name)); slug != "" && !seenSlug[slug] {
			seenSlug[slug] = true
			slugs = append(slugs, slug)
		}
	}
	// Every preload below runs in canonical key order: batch writes
	// then follow one deterministic row order, so concurrent workspace
	// writers cannot lock the same rows in opposite orders.
	slices.Sort(slugs)
	if len(slugs) > 0 {
		cats, err := scoped[models.Category](w.workspaceID).WhereIn("slug", slugs).Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, c := range cats {
			b.categories[c.Slug] = c
		}
	}
	uniqSKUs := []string{}
	seenSKU := map[string]bool{}
	for _, sku := range skus {
		if !seenSKU[sku] {
			seenSKU[sku] = true
			uniqSKUs = append(uniqSKUs, sku)
		}
	}
	slices.Sort(uniqSKUs)
	productIDs := []int64{}
	if len(uniqSKUs) > 0 {
		products, err := scoped[models.Product](w.workspaceID).WhereIn("sku", uniqSKUs).Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, p := range products {
			b.products[p.SKU] = p
			productIDs = append(productIDs, p.ID)
		}
	}
	slices.Sort(productIDs)
	tierIDs := []int64{}
	if len(productIDs) > 0 {
		tiers, err := scoped[models.PackagingTier](w.workspaceID).WhereIn("product_id", productIDs).
			OrderBy("sort_order").OrderBy("id").Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, tier := range tiers {
			b.tierLists[tier.ProductID] = append(b.tierLists[tier.ProductID], tier)
			tierIDs = append(tierIDs, tier.ID)
		}
	}
	slices.Sort(tierIDs)
	if len(tierIDs) > 0 {
		items, err := scoped[models.PriceListItem](w.workspaceID).
			WhereEq("price_list_id", priceListID).WhereIn("packaging_tier_id", tierIDs).Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			b.prices[item.PackagingTierID] = item
		}
	}
	return b, nil
}

// ApplyRows writes rows in order, isolating each row's failure: every row
// runs in its own (nested) transaction, so a failing row rolls back to
// its savepoint, reports a RowError, and never discards the rows that
// succeeded around it. Staged batch state commits only when a row
// succeeds, so a rolled-back row leaves no trace in the batch either —
// the next row for the same SKU or category starts clean.
//
// err is reserved for fatal failures no single row owns (a canceled
// context); row-level problems come back in errs. Work already applied
// is counted in applied, but a fatal error usually means the caller is
// about to roll its whole transaction back.
func (b *Batch) ApplyRows(ctx context.Context, rows []Row) (applied int, errs []RowError, err error) {
	for i, row := range rows {
		if err := db.Transaction(ctx, func(rowTx context.Context) error {
			return b.applyRow(rowTx, row.Category, row.Patch, row.Tier, row.PriceCents)
		}); err != nil {
			if ctx.Err() != nil {
				return applied, errs, ctx.Err()
			}
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return applied, errs, err
			}
			errs = append(errs, RowError{Index: i, SKU: row.Patch.SKU, Err: err})
			continue
		}
		applied++
	}
	return applied, errs, nil
}

// applyRow writes one import-style row through the shared single-row
// rules: ensure the category (when category is non-nil), upsert the
// product by SKU, upsert the tier, and set the tier's price in the
// batch's price list. Steps run in the same order as the single-row
// writers, so the first failing step's error is the row's error. The
// caller must run it inside a transaction it can roll back per row:
// writes before the failing step are undone by that rollback, and this
// batch commits its staged state only when applyRow returns nil.
func (b *Batch) applyRow(ctx context.Context, category *string, patch ProductPatch, tierIn TierInput, priceCents *int64) error {
	writes := Writer{workspaceID: b.workspaceID}

	var stagedCategory *models.Category
	categorySlug := ""
	if category != nil {
		name := strings.TrimSpace(*category)
		if b.categorySlugs == nil {
			b.categorySlugs = map[string]string{}
		}
		if slug, ok := b.categorySlugs[name]; ok {
			categorySlug = slug
		} else {
			categorySlug = Slug(name)
			b.categorySlugs[name] = categorySlug
		}
		if cached, ok := b.categories[categorySlug]; ok {
			stagedCategory = &cached
		} else {
			ensured, err := writes.EnsureCategory(ctx, *category)
			if err != nil {
				return err
			}
			stagedCategory = &ensured
		}
	}
	var categoryID *int64
	if stagedCategory != nil {
		categoryID = &stagedCategory.ID
	}

	var existingProduct *models.Product
	if stored, ok := b.products[patch.SKU]; ok {
		existingProduct = &stored
	}
	stagedProduct, err := writes.writeProduct(ctx, existingProduct, categoryID, patch)
	if err != nil {
		return err
	}

	stagedTier, err := writes.writeTier(ctx, stagedProduct.ID, b.tierLists[stagedProduct.ID], tierIn)
	if err != nil {
		return err
	}

	var stagedItem *models.PriceListItem
	if priceCents != nil {
		var existingItem *models.PriceListItem
		if stored, ok := b.prices[stagedTier.ID]; ok {
			existingItem = &stored
		}
		item, err := writes.writePrice(ctx, b.priceListID, existingItem, stagedTier.ID, *priceCents)
		if err != nil {
			return err
		}
		stagedItem = &item
	}

	if stagedCategory != nil {
		b.categories[categorySlug] = *stagedCategory
	}
	b.products[patch.SKU] = stagedProduct
	b.storeTier(stagedProduct.ID, stagedTier)
	if stagedItem != nil {
		b.prices[stagedTier.ID] = *stagedItem
	}
	return nil
}

func (b *Batch) storeTier(productID int64, tier models.PackagingTier) {
	for i, held := range b.tierLists[productID] {
		if held.ID == tier.ID {
			b.tierLists[productID][i] = tier
			return
		}
	}
	b.tierLists[productID] = append(b.tierLists[productID], tier)
}

// updateRow updates one workspace row by ID, reporting a missing row
// the way model.Update does.
func updateRow(ctx context.Context, table string, workspaceID, id int64, values db.Values) error {
	n, err := db.Table(table).WhereEq("workspace_id", workspaceID).WhereEq("id", id).Update(ctx, values)
	if err != nil {
		return err
	}
	if n == 0 {
		return &db.NotFoundError{Table: table}
	}
	return nil
}

// ptrEqual reports whether two optional fields hold the same value,
// with nil equal only to nil.
func ptrEqual[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
