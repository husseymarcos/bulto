package catalogwrite

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/models"
)

// Batch is preloaded catalog state for applying many import-style rows
// (see ApplyRow) inside one caller transaction without re-reading the
// workspace's categories, products, tiers, and prices for every row.
//
// The caller validates that priceListID belongs to the workspace before
// building the batch, so ApplyRow never re-checks it or the tiers it
// writes. ApplyRow stages its writes and commits them to the batch only
// on success, so the caller can wrap each row in a nested transaction
// (a savepoint) and roll a failed row back without poisoning the batch.
type Batch struct {
	workspaceID   int64
	priceListID   int64
	categories    map[string]models.Category                // by slug
	categorySlugs map[string]string                         // trimmed category name -> slug
	products      map[string]models.Product                 // by SKU
	tiers         map[int64]map[string]models.PackagingTier // product ID -> label -> tier
	tierLists     map[int64][]models.PackagingTier          // product ID -> tiers
	prices        map[int64]models.PriceListItem            // tier ID -> item in priceListID
}

// NewBatch preloads the categories named by categoryNames, the products
// with the given SKUs, their packaging tiers, and those tiers' prices in
// priceListID. Lists may repeat or name records that do not exist yet;
// missing categories and products are created by ApplyRow.
func (w Writer) NewBatch(ctx context.Context, priceListID int64, categoryNames, skus []string) (*Batch, error) {
	b := &Batch{
		workspaceID: w.workspaceID, priceListID: priceListID,
		categories: map[string]models.Category{}, categorySlugs: map[string]string{},
		products: map[string]models.Product{},
		tiers:    map[int64]map[string]models.PackagingTier{}, tierLists: map[int64][]models.PackagingTier{},
		prices: map[int64]models.PriceListItem{},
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
			if b.tiers[tier.ProductID] == nil {
				b.tiers[tier.ProductID] = map[string]models.PackagingTier{}
			}
			b.tiers[tier.ProductID][tier.Label] = tier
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

// ApplyRow writes one import-style row: ensure the category (when
// category is non-nil), upsert the product by SKU, upsert the tier, and
// set the tier's price in the batch's price list. The patch's
// CategoryID is ignored; the category name decides it, and a nil
// category leaves any stored category alone. A nil priceCents leaves
// any stored price alone, which is how the importer reads price-less
// rows; clearing a price stays SetPrice's job.
//
// Steps run in the same order as the one-row-at-a-time writers, so the
// first failing step's error is the row's error. The caller must run
// ApplyRow inside a transaction it can roll back per row: writes before
// the failing step are undone by that rollback, and this batch commits
// its staged state only when ApplyRow returns nil.
func (b *Batch) ApplyRow(ctx context.Context, category *string, patch ProductPatch, tierIn TierInput, priceCents *int64) error {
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

	if patch.StockStatus != nil && !validStockStatus(*patch.StockStatus) {
		return fmt.Errorf("catalogwrite: stock status %q must be in_stock, low_stock or out_of_stock", *patch.StockStatus)
	}
	var categoryID *int64
	if stagedCategory != nil {
		categoryID = &stagedCategory.ID
	}
	// Writes below go straight through db.Table instead of
	// model.Create/model.Update: these models have no hooks and no
	// event listeners, so the model layer only adds reflection,
	// RETURNING scans, and event bookkeeping around the same SQL.
	// SetTiers already writes tiers this way. An update whose row
	// has vanished still fails with NotFoundError, as model.Update
	// would.
	stagedProduct, productExists := b.products[patch.SKU]
	if productExists {
		// Only fields whose stored value would change go in the
		// update, so an unchanged row writes nothing at all.
		values := db.Values{}
		if patch.Name != "" && patch.Name != stagedProduct.Name {
			values["name"] = patch.Name
			stagedProduct.Name = patch.Name
		}
		if patch.Description != nil && !ptrEqual(patch.Description, stagedProduct.Description) {
			values["description"] = patch.Description
			stagedProduct.Description = patch.Description
		}
		if categoryID != nil && !ptrEqual(categoryID, stagedProduct.CategoryID) {
			values["category_id"] = categoryID
			stagedProduct.CategoryID = categoryID
		}
		if patch.StockStatus != nil && *patch.StockStatus != stagedProduct.StockStatus {
			values["stock_status"] = *patch.StockStatus
			stagedProduct.StockStatus = *patch.StockStatus
		}
		if patch.Active != nil && *patch.Active != stagedProduct.Active {
			values["active"] = patch.Active
			stagedProduct.Active = *patch.Active
		}
		if len(values) > 0 {
			now := date.Now(ctx)
			values["updated_at"] = now
			if err := updateRow(ctx, "products", b.workspaceID, stagedProduct.ID, values); err != nil {
				return err
			}
			stagedProduct.UpdatedAt = now
		}
	} else {
		if patch.SKU == "" || patch.Name == "" {
			return fmt.Errorf("catalogwrite: sku and name are required to create a product")
		}
		stagedProduct = models.Product{
			WorkspaceID: b.workspaceID, CategoryID: categoryID, SKU: patch.SKU, Name: patch.Name,
			Description: patch.Description, StockStatus: models.InStock, Active: true,
		}
		if patch.StockStatus != nil {
			stagedProduct.StockStatus = *patch.StockStatus
		}
		if patch.Active != nil {
			stagedProduct.Active = *patch.Active
		}
		now := date.Now(ctx)
		stagedProduct.CreatedAt, stagedProduct.UpdatedAt = now, now
		id, err := db.Table("products").InsertGetID(ctx, db.Values{
			"workspace_id": stagedProduct.WorkspaceID, "category_id": stagedProduct.CategoryID,
			"sku": stagedProduct.SKU, "name": stagedProduct.Name, "description": stagedProduct.Description,
			"stock_status": stagedProduct.StockStatus, "active": stagedProduct.Active,
			"sort_order": stagedProduct.SortOrder, "created_at": now, "updated_at": now,
		})
		if err != nil {
			return err
		}
		stagedProduct.ID = id
	}

	if err := pricingTier(tierIn).Validate(); err != nil {
		return err
	}
	stagedTier, tierExists := b.lookupTier(stagedProduct.ID, tierIn)
	if tierExists {
		if tierIn.Label != stagedTier.Label || tierIn.UnitsPerPack != stagedTier.UnitsPerPack ||
			tierIn.MinPacks != stagedTier.MinPacks {
			now := date.Now(ctx)
			if err := updateRow(ctx, "packaging_tiers", b.workspaceID, stagedTier.ID, db.Values{
				"label": tierIn.Label, "units_per_pack": tierIn.UnitsPerPack, "min_packs": tierIn.MinPacks,
				"updated_at": now,
			}); err != nil {
				return err
			}
			stagedTier.Label, stagedTier.UnitsPerPack, stagedTier.MinPacks = tierIn.Label, tierIn.UnitsPerPack, tierIn.MinPacks
			stagedTier.UpdatedAt = now
		}
	} else {
		if tierIn.ID != 0 {
			return ErrTierNotOnProduct
		}
		stagedTier = models.PackagingTier{
			WorkspaceID: b.workspaceID, ProductID: stagedProduct.ID, Label: tierIn.Label,
			UnitsPerPack: tierIn.UnitsPerPack, MinPacks: tierIn.MinPacks,
			SortOrder: nextTierSortOrder(b.tierLists[stagedProduct.ID]),
		}
		now := date.Now(ctx)
		stagedTier.CreatedAt, stagedTier.UpdatedAt = now, now
		id, err := db.Table("packaging_tiers").InsertGetID(ctx, db.Values{
			"workspace_id": stagedTier.WorkspaceID, "product_id": stagedTier.ProductID,
			"label": stagedTier.Label, "units_per_pack": stagedTier.UnitsPerPack,
			"min_packs": stagedTier.MinPacks, "sort_order": stagedTier.SortOrder,
			"created_at": now, "updated_at": now,
		})
		if err != nil {
			return err
		}
		stagedTier.ID = id
	}

	var stagedItem *models.PriceListItem
	if priceCents != nil {
		if *priceCents < 0 {
			return ErrNegativePrice
		}
		if item, ok := b.prices[stagedTier.ID]; ok {
			if *priceCents != item.UnitPriceCents {
				now := date.Now(ctx)
				if err := updateRow(ctx, "price_list_items", b.workspaceID, item.ID, db.Values{
					"unit_price_cents": *priceCents, "updated_at": now,
				}); err != nil {
					return err
				}
				item.UnitPriceCents, item.UpdatedAt = *priceCents, now
			}
			stagedItem = &item
		} else {
			now := date.Now(ctx)
			item := models.PriceListItem{
				WorkspaceID: b.workspaceID, PriceListID: b.priceListID,
				PackagingTierID: stagedTier.ID, UnitPriceCents: *priceCents,
				CreatedAt: now, UpdatedAt: now,
			}
			id, err := db.Table("price_list_items").InsertGetID(ctx, db.Values{
				"workspace_id": item.WorkspaceID, "price_list_id": item.PriceListID,
				"packaging_tier_id": item.PackagingTierID, "unit_price_cents": item.UnitPriceCents,
				"created_at": now, "updated_at": now,
			})
			if err != nil {
				return err
			}
			item.ID = id
			stagedItem = &item
		}
	}

	if stagedCategory != nil {
		b.categories[categorySlug] = *stagedCategory
	}
	b.products[patch.SKU] = stagedProduct
	b.storeTier(stagedProduct.ID, stagedTier, tierExists)
	if stagedItem != nil {
		b.prices[stagedTier.ID] = *stagedItem
	}
	return nil
}

func (b *Batch) lookupTier(productID int64, in TierInput) (models.PackagingTier, bool) {
	if in.ID != 0 {
		for _, tier := range b.tierLists[productID] {
			if tier.ID == in.ID {
				return tier, true
			}
		}
		return models.PackagingTier{}, false
	}
	tier, ok := b.tiers[productID][in.Label]
	return tier, ok
}

func (b *Batch) storeTier(productID int64, tier models.PackagingTier, existed bool) {
	if b.tiers[productID] == nil {
		b.tiers[productID] = map[string]models.PackagingTier{}
	}
	b.tiers[productID][tier.Label] = tier
	if existed {
		for i, held := range b.tierLists[productID] {
			if held.ID == tier.ID {
				if held.Label != tier.Label {
					delete(b.tiers[productID], held.Label)
					b.tiers[productID][tier.Label] = tier
				}
				b.tierLists[productID][i] = tier
				return
			}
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

// nextTierSortOrder mirrors UpsertTier: one past the largest sibling
// sort order, or zero for a product's first tier.
func nextTierSortOrder(siblings []models.PackagingTier) int64 {
	sortOrder := int64(0)
	for _, sibling := range siblings {
		if sibling.SortOrder >= sortOrder {
			sortOrder = sibling.SortOrder + 1
		}
	}
	return sortOrder
}
