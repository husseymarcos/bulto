package catalogwrite

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	pricing "app/internal/catalog"
	"app/models"
)

// ProductPatch describes an import-style product write, keyed by SKU.
// Pointer fields stay nil when the source left them alone: an existing
// product keeps the stored value, a new one takes the default (in stock,
// active, uncategorized, no description).
type ProductPatch struct {
	SKU         string
	Name        string
	CategoryID  *int64
	Description *string
	StockStatus *models.StockStatus
	Active      *bool
}

// ProductInput is a full product record for the editor: every field
// replaces the stored one, including clearing the category or
// description with nil.
type ProductInput struct {
	CategoryID  *int64
	SKU         string
	Name        string
	Description *string
	StockStatus models.StockStatus
	Active      bool
}

// TierInput is one packaging tier to store. ID names an existing tier
// when the caller knows it (the product editor); zero matches an
// existing tier by label instead, which is how the importer, whose
// spreadsheets have no IDs, finds its tiers. When a product holds
// several tiers with the same label, the first by (sort_order, id)
// matches — see matchTier.
type TierInput struct {
	ID           int64
	Label        string
	UnitsPerPack int64
	MinPacks     int64
}

// UpsertProduct creates the product with the patch's SKU, or patches the
// existing one in place so its ID — and every curated link pick pointing
// at it — survives a re-import. It is the single-row face of the same
// writeProduct rule Batch.applyRow uses per row.
func (w Writer) UpsertProduct(ctx context.Context, in ProductPatch) (models.Product, error) {
	product, err := scoped[models.Product](w.workspaceID).WhereEq("sku", in.SKU).First(ctx)
	if err != nil && !db.IsNotFound(err) {
		return models.Product{}, err
	}
	var existing *models.Product
	if err == nil {
		existing = &product
	}
	return w.writeProduct(ctx, existing, in.CategoryID, in)
}

// writeProduct applies one ProductPatch to an existing product (nil
// when the SKU is new) and returns the stored row. Only fields whose
// stored value would change are written, so an unchanged patch writes
// nothing at all. categoryID is the effective category (nil leaves an
// existing product's category alone; a new product starts
// uncategorized); Batch passes the category ensured from the row's
// category name, UpsertProduct passes the patch's CategoryID.
//
// Writes go straight through db.Table instead of
// model.Create/model.Update: these models have no hooks and no event
// listeners, so the model layer only adds reflection, RETURNING scans,
// and event bookkeeping around the same SQL. An update whose row has
// vanished still fails with NotFoundError, as model.Update would.
func (w Writer) writeProduct(ctx context.Context, existing *models.Product, categoryID *int64, patch ProductPatch) (models.Product, error) {
	if patch.StockStatus != nil && !validStockStatus(*patch.StockStatus) {
		return models.Product{}, fmt.Errorf("catalogwrite: stock status %q must be in_stock, low_stock or out_of_stock", *patch.StockStatus)
	}
	if existing != nil {
		staged := *existing
		values := db.Values{}
		if patch.Name != "" && patch.Name != staged.Name {
			values["name"] = patch.Name
			staged.Name = patch.Name
		}
		if patch.Description != nil && !ptrEqual(patch.Description, staged.Description) {
			values["description"] = patch.Description
			staged.Description = patch.Description
		}
		if categoryID != nil && !ptrEqual(categoryID, staged.CategoryID) {
			values["category_id"] = categoryID
			staged.CategoryID = categoryID
		}
		if patch.StockStatus != nil && *patch.StockStatus != staged.StockStatus {
			values["stock_status"] = *patch.StockStatus
			staged.StockStatus = *patch.StockStatus
		}
		if patch.Active != nil && *patch.Active != staged.Active {
			values["active"] = patch.Active
			staged.Active = *patch.Active
		}
		if len(values) > 0 {
			now := date.Now(ctx)
			values["updated_at"] = now
			if err := updateRow(ctx, "products", w.workspaceID, staged.ID, values); err != nil {
				return models.Product{}, err
			}
			staged.UpdatedAt = now
		}
		return staged, nil
	}
	if patch.SKU == "" || patch.Name == "" {
		return models.Product{}, fmt.Errorf("catalogwrite: sku and name are required to create a product")
	}
	staged := models.Product{
		WorkspaceID: w.workspaceID, CategoryID: categoryID, SKU: patch.SKU, Name: patch.Name,
		Description: patch.Description, StockStatus: models.InStock, Active: true,
	}
	if patch.StockStatus != nil {
		staged.StockStatus = *patch.StockStatus
	}
	if patch.Active != nil {
		staged.Active = *patch.Active
	}
	now := date.Now(ctx)
	staged.CreatedAt, staged.UpdatedAt = now, now
	id, err := db.Table("products").InsertGetID(ctx, db.Values{
		"workspace_id": staged.WorkspaceID, "category_id": staged.CategoryID,
		"sku": staged.SKU, "name": staged.Name, "description": staged.Description,
		"stock_status": staged.StockStatus, "active": staged.Active,
		"sort_order": staged.SortOrder, "created_at": now, "updated_at": now,
	})
	if err != nil {
		return models.Product{}, err
	}
	staged.ID = id
	return staged, nil
}

// SaveProduct stores a full product record from the editor. A zero-ID
// product is created; any other product is replaced in place, keeping
// its ID and curated link picks. The SKU must stay unique in the
// workspace, and a named category must belong to it.
func (w Writer) SaveProduct(ctx context.Context, product models.Product, in ProductInput) (models.Product, error) {
	if !validStockStatus(in.StockStatus) {
		return models.Product{}, fmt.Errorf("catalogwrite: stock status %q must be in_stock, low_stock or out_of_stock", in.StockStatus)
	}
	if in.CategoryID != nil {
		found, err := scoped[models.Category](w.workspaceID).WhereEq("id", *in.CategoryID).Exists(ctx)
		if err != nil {
			return models.Product{}, err
		}
		if !found {
			return models.Product{}, ErrCategoryNotFound
		}
	}
	exists, err := scoped[models.Product](w.workspaceID).WhereEq("sku", in.SKU).WhereNe("id", product.ID).Exists(ctx)
	if err != nil {
		return models.Product{}, err
	}
	if exists {
		return models.Product{}, ErrSKUInUse
	}
	if product.ID == 0 {
		product.WorkspaceID = w.workspaceID
		product.CategoryID, product.SKU, product.Name = in.CategoryID, in.SKU, in.Name
		product.Description, product.StockStatus, product.Active = in.Description, in.StockStatus, in.Active
		if err := model.Create(ctx, &product); err != nil {
			return models.Product{}, err
		}
		return product, nil
	}
	if err := model.Update(ctx, &product, db.Values{
		"category_id": in.CategoryID, "sku": in.SKU, "name": in.Name,
		"description": in.Description, "stock_status": in.StockStatus, "active": in.Active,
	}); err != nil {
		return models.Product{}, err
	}
	return product, nil
}

// SetTiers replaces a product's tiers with the inputs, in input order:
// matched tiers keep their IDs (and the prices hanging off them),
// unmatched inputs are created, and tiers nobody claimed are deleted.
// Every tier is validated before anything is written. The diff is
// claimed in memory first, so a foreign tier rejects the whole set
// before any row moves; the writes then run as one update, one
// insert, and one delete, all inside the caller's transaction.
func (w Writer) SetTiers(ctx context.Context, product models.Product, inputs []TierInput) ([]models.PackagingTier, error) {
	for i, in := range inputs {
		if err := pricingTier(in).Validate(); err != nil {
			return nil, &Error{Index: i, Kind: err}
		}
	}
	remaining, err := w.productTiers(ctx, product.ID)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]models.PackagingTier, len(remaining))
	for _, tier := range remaining {
		byID[tier.ID] = tier
	}
	now := date.Now(ctx)
	result := make([]models.PackagingTier, len(inputs))
	claimed := make(map[int64]bool, len(remaining))
	var updates []tierChange
	var creates []int
	for i, in := range inputs {
		stored, found := w.claimTier(remaining, byID, claimed, in)
		if in.ID != 0 && !found {
			return nil, &Error{Index: i, Kind: ErrTierNotOnProduct}
		}
		if !found {
			creates = append(creates, i)
			continue
		}
		claimed[stored.ID] = true
		tier := stored
		tier.Label, tier.UnitsPerPack, tier.MinPacks = in.Label, in.UnitsPerPack, in.MinPacks
		tier.SortOrder = int64(i)
		result[i] = tier
		if tier.Label != stored.Label || tier.UnitsPerPack != stored.UnitsPerPack ||
			tier.MinPacks != stored.MinPacks || tier.SortOrder != stored.SortOrder {
			result[i].UpdatedAt = now
			updates = append(updates, tierChange{stored: stored, input: in, index: i})
		}
	}
	if len(updates) > 0 {
		if err := w.updateTiers(ctx, product, updates, now); err != nil {
			return nil, err
		}
	}
	if len(creates) > 0 {
		rows := make([]db.Values, 0, len(creates))
		for _, i := range creates {
			in := inputs[i]
			rows = append(rows, db.Values{
				"workspace_id": w.workspaceID, "product_id": product.ID, "label": in.Label,
				"units_per_pack": in.UnitsPerPack, "min_packs": in.MinPacks, "sort_order": int64(i),
				"created_at": now, "updated_at": now,
			})
		}
		inserted, err := db.Table("packaging_tiers").InsertReturning[[]models.PackagingTier](ctx, rows...)
		if err != nil {
			return nil, err
		}
		for _, tier := range inserted {
			result[tier.SortOrder] = tier
		}
	}
	var removed []int64
	for _, tier := range remaining {
		if !claimed[tier.ID] {
			removed = append(removed, tier.ID)
		}
	}
	if len(removed) > 0 {
		// Canonical ID order keeps concurrent workspace writers from
		// locking tier rows in opposite orders.
		slices.Sort(removed)
		if _, err := scoped[models.PackagingTier](w.workspaceID).
			WhereEq("product_id", product.ID).WhereIn("id", removed).Delete(ctx); err != nil {
			return nil, err
		}
	}
	return result, nil
}

type tierChange struct {
	stored models.PackagingTier
	input  TierInput
	index  int
}

// updateTiers rewrites every changed tier in one statement: each
// column takes its new value from a CASE keyed by tier ID. Changes run
// in ascending tier-ID order so concurrent workspace writers lock the
// rows in the same order.
func (w Writer) updateTiers(ctx context.Context, product models.Product, changes []tierChange, now time.Time) error {
	slices.SortFunc(changes, func(a, b tierChange) int {
		return cmp.Compare(a.stored.ID, b.stored.ID)
	})
	ids := make([]int64, 0, len(changes))
	caseFor := func(column string, value func(tierChange) any) db.Expr {
		var b strings.Builder
		b.WriteString("CASE id")
		args := make([]any, 0, len(changes)*2)
		for _, change := range changes {
			b.WriteString(" WHEN ? THEN ?")
			args = append(args, change.stored.ID, value(change))
		}
		b.WriteString(" ELSE ")
		b.WriteString(column)
		b.WriteString(" END")
		return db.Raw(b.String(), args...)
	}
	for _, change := range changes {
		ids = append(ids, change.stored.ID)
	}
	slices.Sort(ids)
	_, err := db.Table("packaging_tiers").
		WhereEq("workspace_id", w.workspaceID).WhereEq("product_id", product.ID).
		WhereIn("id", ids).
		Update(ctx, db.Values{
			"label":          caseFor("label", func(c tierChange) any { return c.input.Label }),
			"units_per_pack": caseFor("units_per_pack", func(c tierChange) any { return c.input.UnitsPerPack }),
			"min_packs":      caseFor("min_packs", func(c tierChange) any { return c.input.MinPacks }),
			"sort_order":     caseFor("sort_order", func(c tierChange) any { return int64(c.index) }),
			"updated_at":     now,
		})
	return err
}

// UpsertTier stores one tier on a product without disturbing its
// siblings: a matched tier (by ID, else by label) keeps its ID and sort
// order, a new one is appended after the last tier. It is the
// single-row face of the same writeTier rule Batch.applyRow uses per
// row, with the same deterministic label matching (see matchTier).
func (w Writer) UpsertTier(ctx context.Context, product models.Product, in TierInput) (models.PackagingTier, error) {
	siblings, err := w.productTiers(ctx, product.ID)
	if err != nil {
		return models.PackagingTier{}, err
	}
	return w.writeTier(ctx, product.ID, siblings, in)
}

// writeTier validates in, then updates the matched sibling tier (by ID,
// else the deterministic label match) or appends a new one after the
// last sibling. An unchanged match writes nothing. siblings are the
// product's tiers in any order; matching never depends on their order.
func (w Writer) writeTier(ctx context.Context, productID int64, siblings []models.PackagingTier, in TierInput) (models.PackagingTier, error) {
	if err := pricingTier(in).Validate(); err != nil {
		return models.PackagingTier{}, err
	}
	if stored, ok := matchTier(siblings, in); ok {
		staged := stored
		if in.Label != staged.Label || in.UnitsPerPack != staged.UnitsPerPack || in.MinPacks != staged.MinPacks {
			now := date.Now(ctx)
			if err := updateRow(ctx, "packaging_tiers", w.workspaceID, staged.ID, db.Values{
				"label": in.Label, "units_per_pack": in.UnitsPerPack, "min_packs": in.MinPacks,
				"updated_at": now,
			}); err != nil {
				return models.PackagingTier{}, err
			}
			staged.Label, staged.UnitsPerPack, staged.MinPacks = in.Label, in.UnitsPerPack, in.MinPacks
			staged.UpdatedAt = now
		}
		return staged, nil
	}
	if in.ID != 0 {
		return models.PackagingTier{}, ErrTierNotOnProduct
	}
	staged := models.PackagingTier{
		WorkspaceID: w.workspaceID, ProductID: productID, Label: in.Label,
		UnitsPerPack: in.UnitsPerPack, MinPacks: in.MinPacks,
		SortOrder: nextTierSortOrder(siblings),
	}
	now := date.Now(ctx)
	staged.CreatedAt, staged.UpdatedAt = now, now
	id, err := db.Table("packaging_tiers").InsertGetID(ctx, db.Values{
		"workspace_id": staged.WorkspaceID, "product_id": staged.ProductID,
		"label": staged.Label, "units_per_pack": staged.UnitsPerPack,
		"min_packs": staged.MinPacks, "sort_order": staged.SortOrder,
		"created_at": now, "updated_at": now,
	})
	if err != nil {
		return models.PackagingTier{}, err
	}
	staged.ID = id
	return staged, nil
}

// matchTier finds the stored tier an input refers to: by ID when the
// input carries one, otherwise by label. Label matching is
// deterministic when a product holds several tiers with the same label:
// the first by (sort_order, id) wins, in every writer. There is
// deliberately no unique (product_id, label) index to make the label
// unambiguous instead: workspaces may already hold duplicate labels
// (the product editor allowed creating them), so the index migration
// would fail or force a lossy merge of the duplicates' prices. First
// match keeps imports stable (the earliest presentation keeps taking
// the row's values) without a data migration; SetTiers' claimTier
// applies the same first-in-stored-order rule to unclaimed tiers.
func matchTier(siblings []models.PackagingTier, in TierInput) (models.PackagingTier, bool) {
	if in.ID != 0 {
		for _, tier := range siblings {
			if tier.ID == in.ID {
				return tier, true
			}
		}
		return models.PackagingTier{}, false
	}
	var best models.PackagingTier
	found := false
	for _, tier := range siblings {
		if tier.Label != in.Label {
			continue
		}
		if !found || tier.SortOrder < best.SortOrder ||
			(tier.SortOrder == best.SortOrder && tier.ID < best.ID) {
			best, found = tier, true
		}
	}
	return best, found
}

// nextTierSortOrder is one past the largest sibling sort order, or
// zero for a product's first tier.
func nextTierSortOrder(siblings []models.PackagingTier) int64 {
	sortOrder := int64(0)
	for _, sibling := range siblings {
		if sibling.SortOrder >= sortOrder {
			sortOrder = sibling.SortOrder + 1
		}
	}
	return sortOrder
}

// claimTier finds the stored tier an input refers to: by ID when the
// input carries one, otherwise the first unclaimed tier in stored
// order with the input's label — the same first-by-(sort_order, id)
// rule matchTier applies, so duplicate labels resolve the same way in
// every writer. Claiming is recorded by the caller.
func (w Writer) claimTier(remaining []models.PackagingTier, byID map[int64]models.PackagingTier, claimed map[int64]bool, in TierInput) (models.PackagingTier, bool) {
	if in.ID != 0 {
		tier, found := byID[in.ID]
		if found && !claimed[in.ID] {
			return tier, true
		}
		return models.PackagingTier{}, false
	}
	for _, tier := range remaining {
		if !claimed[tier.ID] && tier.Label == in.Label {
			return tier, true
		}
	}
	return models.PackagingTier{}, false
}

func (w Writer) productTiers(ctx context.Context, productID int64) ([]models.PackagingTier, error) {
	return scoped[models.PackagingTier](w.workspaceID).WhereEq("product_id", productID).
		OrderBy("sort_order").OrderBy("id").Get(ctx)
}

func pricingTier(in TierInput) pricing.Tier {
	return pricing.Tier{ID: in.ID, Label: in.Label, UnitsPerPack: in.UnitsPerPack, MinPacks: in.MinPacks}
}

func validStockStatus(status models.StockStatus) bool {
	switch status {
	case models.InStock, models.LowStock, models.OutOfStock:
		return true
	}
	return false
}
