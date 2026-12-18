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
// The caller validates that priceListID belongs to the workspace before
// building the batch; the batch never re-checks it.
type Batch struct {
	workspaceID         int64
	priceListID         int64
	categoriesBySlug    map[string]models.Category
	slugsByCategoryName map[string]string
	productsBySKU       map[string]models.Product
	tiersByProductID    map[int64][]models.PackagingTier
	pricesByTierID      map[int64]models.PriceListItem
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
// missing categories and products are created by ApplyRows. A
// priceListID outside this workspace answers ErrPriceListNotFound.
func (w Writer) NewBatch(ctx context.Context, priceListID int64, categoryNames, skus []string) (*Batch, error) {
	listed, err := scoped[models.PriceList](w.workspaceID).WhereEq("id", priceListID).Exists(ctx)
	if err != nil {
		return nil, err
	}
	if !listed {
		return nil, ErrPriceListNotFound
	}
	b := &Batch{
		workspaceID: w.workspaceID, priceListID: priceListID,
		categoriesBySlug: map[string]models.Category{}, slugsByCategoryName: map[string]string{},
		productsBySKU:    map[string]models.Product{},
		tiersByProductID: map[int64][]models.PackagingTier{},
		pricesByTierID:   map[int64]models.PriceListItem{},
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
			b.categoriesBySlug[c.Slug] = c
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
			b.productsBySKU[p.SKU] = p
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
			b.tiersByProductID[tier.ProductID] = append(b.tiersByProductID[tier.ProductID], tier)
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
			b.pricesByTierID[item.PackagingTierID] = item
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
// is counted in applied.
func (b *Batch) ApplyRows(ctx context.Context, rows []Row) (applied int, errs []RowError, err error) {
	for i, row := range rows {
		if err := b.applyRow(ctx, row); err != nil {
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

type stagedRow struct {
	categorySlug string
	category     *models.Category
	product      models.Product
	tier         models.PackagingTier
	item         *models.PriceListItem
}

func (b *Batch) applyRow(ctx context.Context, row Row) error {
	var staged stagedRow
	if err := db.Transaction(ctx, func(tx context.Context) error {
		var err error
		staged, err = b.writeRow(tx, row.Category, row.Patch, row.Tier, row.PriceCents)
		return err
	}); err != nil {
		return err
	}
	if staged.category != nil {
		b.categoriesBySlug[staged.categorySlug] = *staged.category
	}
	b.productsBySKU[staged.product.SKU] = staged.product
	b.storeTier(staged.product.ID, staged.tier)
	if staged.item != nil {
		b.pricesByTierID[staged.tier.ID] = *staged.item
	}
	return nil
}

func (b *Batch) writeRow(ctx context.Context, category *string, patch ProductPatch, tierIn TierInput, priceCents *int64) (stagedRow, error) {
	writes := Writer{workspaceID: b.workspaceID}

	var stagedCategory *models.Category
	categorySlug := ""
	if category != nil {
		name := strings.TrimSpace(*category)
		if b.slugsByCategoryName == nil {
			b.slugsByCategoryName = map[string]string{}
		}
		if slug, ok := b.slugsByCategoryName[name]; ok {
			categorySlug = slug
		} else {
			categorySlug = Slug(name)
			b.slugsByCategoryName[name] = categorySlug
		}
		if cached, ok := b.categoriesBySlug[categorySlug]; ok {
			stagedCategory = &cached
		} else {
			ensured, err := writes.EnsureCategory(ctx, *category)
			if err != nil {
				return stagedRow{}, err
			}
			stagedCategory = &ensured
		}
	}
	var categoryID *int64
	if stagedCategory != nil {
		categoryID = &stagedCategory.ID
	}

	var existingProduct *models.Product
	if stored, ok := b.productsBySKU[patch.SKU]; ok {
		existingProduct = &stored
	}
	stagedProduct, err := writes.writeProduct(ctx, existingProduct, categoryID, patch)
	if err != nil {
		return stagedRow{}, err
	}

	stagedTier, err := writes.writeTier(ctx, stagedProduct.ID, b.tiersByProductID[stagedProduct.ID], tierIn)
	if err != nil {
		return stagedRow{}, err
	}

	var stagedItem *models.PriceListItem
	if priceCents != nil {
		var existingItem *models.PriceListItem
		if stored, ok := b.pricesByTierID[stagedTier.ID]; ok {
			existingItem = &stored
		}
		item, err := writes.writePrice(ctx, b.priceListID, existingItem, stagedTier.ID, *priceCents)
		if err != nil {
			return stagedRow{}, err
		}
		stagedItem = &item
	}

	return stagedRow{
		categorySlug: categorySlug, category: stagedCategory,
		product: stagedProduct, tier: stagedTier, item: stagedItem,
	}, nil
}

func (b *Batch) storeTier(productID int64, tier models.PackagingTier) {
	for i, held := range b.tiersByProductID[productID] {
		if held.ID == tier.ID {
			b.tiersByProductID[productID][i] = tier
			return
		}
	}
	b.tiersByProductID[productID] = append(b.tiersByProductID[productID], tier)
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
