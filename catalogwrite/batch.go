package catalogwrite

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	pricing "app/internal/catalog"
	"app/internal/sqlutil"
	"app/models"
	"app/pricelists"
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
// product's category by name: nil leaves any stored category alone. A
// row with neither price leaves any stored price alone.
type Row struct {
	Category   *string
	Patch      ProductPatch
	Tier       TierInput
	PriceCents *int64
	// PackPriceCents is a closed price for the whole pack. It wins over
	// PriceCents when a row has both.
	PackPriceCents *int64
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
		categoriesBySlug:    make(map[string]models.Category, 16),
		slugsByCategoryName: make(map[string]string, 16),
		productsBySKU:       make(map[string]models.Product, len(skus)),
		tiersByProductID:    make(map[int64][]models.PackagingTier, len(skus)),
		pricesByTierID:      make(map[int64]models.PriceListItem, len(skus)),
	}
	slugs := make([]string, 0, 16)
	seenSlug := make(map[string]bool, 16)
	for _, name := range categoryNames {
		trimmed := strings.TrimSpace(name)
		slug, cached := b.slugsByCategoryName[trimmed]
		if !cached {
			slug = Slug(trimmed)
			b.slugsByCategoryName[trimmed] = slug
		}
		if slug != "" && !seenSlug[slug] {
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
	uniqSKUs := make([]string, 0, len(skus))
	seenSKU := make(map[string]bool, len(skus))
	for _, sku := range skus {
		if !seenSKU[sku] {
			seenSKU[sku] = true
			uniqSKUs = append(uniqSKUs, sku)
		}
	}
	slices.Sort(uniqSKUs)
	if err := b.preloadProducts(ctx, uniqSKUs); err != nil {
		return nil, err
	}
	return b, nil
}

// batchRow is one joined preload row: every column of the product (p_),
// one of its tiers (t_, null when it has none), and that tier's item in
// the batch's price list (i_, null when unpriced there). The tables share
// column names, so the aliases are explicit.
type batchRow struct {
	PID          int64              `db:"p_id"`
	PWorkspaceID int64              `db:"p_workspace_id"`
	PCategoryID  *int64             `db:"p_category_id"`
	PSKU         string             `db:"p_sku"`
	PName        string             `db:"p_name"`
	PDescription *string            `db:"p_description"`
	PStockStatus models.StockStatus `db:"p_stock_status"`
	PActive      bool               `db:"p_active"`
	PSortOrder   int64              `db:"p_sort_order"`
	PCreatedAt   time.Time          `db:"p_created_at"`
	PUpdatedAt   time.Time          `db:"p_updated_at"`

	TID           *int64     `db:"t_id"`
	TWorkspaceID  *int64     `db:"t_workspace_id"`
	TProductID    *int64     `db:"t_product_id"`
	TLabel        *string    `db:"t_label"`
	TUnitsPerPack *int64     `db:"t_units_per_pack"`
	TMinPacks     *int64     `db:"t_min_packs"`
	TSortOrder    *int64     `db:"t_sort_order"`
	TCreatedAt    *time.Time `db:"t_created_at"`
	TUpdatedAt    *time.Time `db:"t_updated_at"`

	IID              *int64     `db:"i_id"`
	IWorkspaceID     *int64     `db:"i_workspace_id"`
	IPriceListID     *int64     `db:"i_price_list_id"`
	IPackagingTierID *int64     `db:"i_packaging_tier_id"`
	IUnitPriceCents  *int64     `db:"i_unit_price_cents"`
	IPackPriceCents  *int64     `db:"i_pack_price_cents"`
	ICreatedAt       *time.Time `db:"i_created_at"`
	IUpdatedAt       *time.Time `db:"i_updated_at"`
}

// preloadProducts fills productsBySKU, tiersByProductID, and
// pricesByTierID with one joined scan per SKU chunk, replacing three
// chunked IN-queries. SKUs are unique per workspace and items unique per
// (price list, tier), so the join neither multiplies products nor tiers;
// the qualified tier order keeps each product's tier sequence identical
// to the old global sort. All three tables are workspace-scoped in the
// join conditions, as the separate scoped queries were.
func (b *Batch) preloadProducts(ctx context.Context, uniqSKUs []string) error {
	for chunk := range slices.Chunk(uniqSKUs, maxBound) {
		rows, err := db.Table("products").
			LeftJoinOn("packaging_tiers", func(q *db.Query) *db.Query {
				return q.WhereColumn("packaging_tiers.product_id", "=", "products.id").
					WhereColumn("packaging_tiers.workspace_id", "=", "products.workspace_id")
			}).
			LeftJoinOn("price_list_items", func(q *db.Query) *db.Query {
				return q.WhereColumn("price_list_items.packaging_tier_id", "=", "packaging_tiers.id").
					WhereColumn("price_list_items.workspace_id", "=", "products.workspace_id").
					WhereEq("price_list_items.price_list_id", b.priceListID)
			}).
			WhereEq("products.workspace_id", b.workspaceID).
			WhereIn("products.sku", chunk).
			Select("products.id as p_id", "products.workspace_id as p_workspace_id", "products.category_id as p_category_id",
				"products.sku as p_sku", "products.name as p_name", "products.description as p_description",
				"products.stock_status as p_stock_status", "products.active as p_active", "products.sort_order as p_sort_order",
				"products.created_at as p_created_at", "products.updated_at as p_updated_at",
				"packaging_tiers.id as t_id", "packaging_tiers.workspace_id as t_workspace_id", "packaging_tiers.product_id as t_product_id",
				"packaging_tiers.label as t_label", "packaging_tiers.units_per_pack as t_units_per_pack", "packaging_tiers.min_packs as t_min_packs",
				"packaging_tiers.sort_order as t_sort_order", "packaging_tiers.created_at as t_created_at", "packaging_tiers.updated_at as t_updated_at",
				"price_list_items.id as i_id", "price_list_items.workspace_id as i_workspace_id", "price_list_items.price_list_id as i_price_list_id",
				"price_list_items.packaging_tier_id as i_packaging_tier_id", "price_list_items.unit_price_cents as i_unit_price_cents",
				"price_list_items.pack_price_cents as i_pack_price_cents", "price_list_items.created_at as i_created_at", "price_list_items.updated_at as i_updated_at").
			OrderBy("packaging_tiers.sort_order").OrderBy("packaging_tiers.id").
			Get[batchRow](ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if _, ok := b.productsBySKU[row.PSKU]; !ok {
				b.productsBySKU[row.PSKU] = models.Product{
					ID: row.PID, WorkspaceID: row.PWorkspaceID, CategoryID: row.PCategoryID,
					SKU: row.PSKU, Name: row.PName, Description: row.PDescription,
					StockStatus: row.PStockStatus, Active: row.PActive, SortOrder: row.PSortOrder,
					CreatedAt: row.PCreatedAt, UpdatedAt: row.PUpdatedAt,
				}
			}
			if row.TID == nil {
				continue
			}
			tierID := *row.TID
			b.tiersByProductID[row.PID] = append(b.tiersByProductID[row.PID], models.PackagingTier{
				ID: tierID, WorkspaceID: *row.TWorkspaceID, ProductID: *row.TProductID,
				Label: *row.TLabel, UnitsPerPack: *row.TUnitsPerPack, MinPacks: *row.TMinPacks,
				SortOrder: *row.TSortOrder, CreatedAt: *row.TCreatedAt, UpdatedAt: *row.TUpdatedAt,
			})
			if row.IID != nil {
				b.pricesByTierID[tierID] = models.PriceListItem{
					ID: *row.IID, WorkspaceID: *row.IWorkspaceID, PriceListID: *row.IPriceListID,
					PackagingTierID: *row.IPackagingTierID, UnitPriceCents: *row.IUnitPriceCents,
					PackPriceCents: row.IPackPriceCents, CreatedAt: *row.ICreatedAt, UpdatedAt: *row.IUpdatedAt,
				}
			}
		}
	}
	return nil
}

// ApplyRows writes rows in order, isolating each row's failure: a row that
// breaks a rule or that the database refuses leaves no trace and comes
// back in errs, and the rest are applied.
//
// All rows normally land in one bulk write. If the database refuses that
// write, nothing says which row is at fault, so the rows run again one at
// a time through the same write.
//
// err is reserved for fatal failures no single row owns (a canceled
// context). Work already applied is counted in applied.
func (b *Batch) ApplyRows(ctx context.Context, rows []Row) (applied int, errs []RowError, err error) {
	if applied, errs, err = b.write(ctx, rows); err == nil {
		return applied, errs, nil
	}
	applied, errs = 0, nil
	for i := range rows {
		n, rowErrs, err := b.write(ctx, rows[i:i+1])
		switch {
		case err == nil:
			applied += n
			for _, rowErr := range rowErrs {
				rowErr.Index = i
				errs = append(errs, rowErr)
			}
		case ctx.Err() != nil:
			return applied, errs, ctx.Err()
		case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
			return applied, errs, err
		default:
			errs = append(errs, RowError{Index: i, SKU: rows[i].Patch.SKU, Err: err})
		}
	}
	return applied, errs, nil
}

// write stages rows against a copy of the state they name, flushes the valid ones in
// one transaction, and keeps the copy only if that commits. err means
// nothing was written.
func (b *Batch) write(ctx context.Context, rows []Row) (applied int, errs []RowError, err error) {
	staged := b.newStagedBatch(rows)
	for i, row := range rows {
		if err := ctx.Err(); err != nil {
			return 0, nil, err
		}
		if _, err := staged.stageRow(row); err != nil {
			errs = append(errs, RowError{Index: i, SKU: row.Patch.SKU, Err: err})
			continue
		}
		applied++
	}
	if err := db.Transaction(ctx, staged.flush); err != nil {
		return 0, nil, err
	}
	staged.commit(b)
	return applied, errs, nil
}

// stagedBatch is the in-memory plan for one write: copies of the batch state
// its rows name (so a failed flush leaves the batch untouched) plus change
// lists for the bulk flush. New rows carry temporary negative IDs, remapped
// to real IDs by flush; commit writes the remapped state back to the Batch.
type stagedBatch struct {
	workspaceID int64
	priceListID int64

	categories    map[string]*models.Category
	categorySlugs map[string]string
	products      map[string]*stagedProduct
	tiers         map[int64][]*stagedTier
	prices        map[int64]*stagedItem

	newCategories  []*models.Category
	newProducts    []*stagedProduct
	productUpdates []*stagedProduct
	newTiers       []*stagedTier
	tierUpdates    []*stagedTier
	newItems       []*stagedItem
	itemUpdates    []*stagedItem
	// resized holds stored tiers whose units per pack changed.
	resized []int64

	prodRemap map[int64]int64
	tierRemap map[int64]int64
	nextTemp  int64
	now       time.Time
}

type stagedProduct struct {
	models.Product
	isNew bool
	dirty bool
}

type stagedTier struct {
	models.PackagingTier
	isNew bool
	dirty bool
}

type stagedItem struct {
	models.PriceListItem
	isNew bool
	dirty bool
}

func (i *stagedItem) price() pricing.TierPrice { return storedPrice(i.PriceListItem) }

func (i *stagedItem) setPrice(price pricing.TierPrice) {
	i.UnitPriceCents, i.PackPriceCents = price.UnitCents, price.PackCents
}

func storedPrice(item models.PriceListItem) pricing.TierPrice {
	return pricing.TierPrice{UnitCents: item.UnitPriceCents, PackCents: item.PackPriceCents}
}

// newStagedBatch copies only what rows can reach, so writing one row does
// not cost a copy of the whole batch.
func (b *Batch) newStagedBatch(rows []Row) *stagedBatch {
	s := &stagedBatch{
		workspaceID: b.workspaceID,
		priceListID: b.priceListID,
		categories:  make(map[string]*models.Category),
		// Shared, not copied: a name always has the same slug.
		categorySlugs: b.slugsByCategoryName,
		products:      make(map[string]*stagedProduct, len(rows)),
		tiers:         make(map[int64][]*stagedTier, len(rows)),
		prices:        make(map[int64]*stagedItem, len(rows)),
		prodRemap:     map[int64]int64{},
		tierRemap:     map[int64]int64{},
	}
	for _, row := range rows {
		if row.Category != nil {
			slug := s.categorySlug(strings.TrimSpace(*row.Category))
			if stored, ok := b.categoriesBySlug[slug]; ok && s.categories[slug] == nil {
				s.categories[slug] = &stored
			}
		}
		product, ok := b.productsBySKU[row.Patch.SKU]
		if !ok || s.products[row.Patch.SKU] != nil {
			continue
		}
		s.products[row.Patch.SKU] = &stagedProduct{Product: product}
		for _, tier := range b.tiersByProductID[product.ID] {
			s.tiers[product.ID] = append(s.tiers[product.ID], &stagedTier{PackagingTier: tier})
			if item, ok := b.pricesByTierID[tier.ID]; ok {
				s.prices[tier.ID] = &stagedItem{PriceListItem: item}
			}
		}
	}
	return s
}

func (s *stagedBatch) categorySlug(name string) string {
	slug, ok := s.categorySlugs[name]
	if !ok {
		slug = Slug(name)
		s.categorySlugs[name] = slug
	}
	return slug
}

func (s *stagedBatch) tempID() int64 {
	s.nextTemp--
	return s.nextTemp
}

func (s *stagedBatch) resolveProd(id int64) int64 {
	if id < 0 {
		return s.prodRemap[id]
	}
	return id
}

func (s *stagedBatch) resolveTier(id int64) int64 {
	if id < 0 {
		return s.tierRemap[id]
	}
	return id
}

// ptrEqual reports whether two optional fields hold the same value,
// with nil equal only to nil.
func ptrEqual[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// stageRow validates one row and, when valid, stages its writes.
// Validation reads staged state but mutates none of it (except the
// deterministic slug cache), so a rejected
// row leaves no trace: no category, product, tier, or price is staged.
// It answers the tier the row landed on.
func (s *stagedBatch) stageRow(row Row) (*stagedTier, error) {
	// Category: slug must be usable, checked before every other step.
	var (
		cat         *models.Category
		categoryID  *int64
		pendingName string
		pendingSlug string
	)
	if row.Category != nil {
		name := strings.TrimSpace(*row.Category)
		slug := s.categorySlug(name)
		if slug == "" {
			return nil, fmt.Errorf("%w: %q", ErrCategoryName, *row.Category)
		}
		cat = s.categories[slug]
		pendingName, pendingSlug = name, slug
	}
	// Product: stock status, then create requirements.
	if row.Patch.StockStatus != nil && !validStockStatus(*row.Patch.StockStatus) {
		return nil, fmt.Errorf("catalogwrite: stock status %q must be in_stock, low_stock or out_of_stock", *row.Patch.StockStatus)
	}
	sp, productExists := s.products[row.Patch.SKU]
	if !productExists && (row.Patch.SKU == "" || row.Patch.Name == "") {
		return nil, fmt.Errorf("catalogwrite: sku and name are required to create a product")
	}
	// Tier: shape, then match against the product's staged tiers, then the duplicate-label
	// guard for ID-matched renames.
	if err := pricingTier(row.Tier).Validate(); err != nil {
		return nil, err
	}
	var tierList []*stagedTier
	var matched *stagedTier
	if productExists {
		tierList = s.tiers[sp.ID]
		matched = matchStagedTier(tierList, row.Tier)
	}
	if matched != nil && row.Tier.Label != matched.Label {
		if matchStagedTier(tierList, TierInput{Label: row.Tier.Label}) != nil {
			return nil, ErrDuplicateTierLabel
		}
	}
	if row.Tier.ID != 0 && matched == nil {
		return nil, ErrTierNotOnProduct
	}
	// Price: shared limits, checked before anything is staged.
	var price *pricing.TierPrice
	switch {
	case row.PackPriceCents != nil:
		if err := pricelists.ValidateCents(*row.PackPriceCents); err != nil {
			return nil, err
		}
		closed := pricing.PerPack(*row.PackPriceCents, row.Tier.UnitsPerPack)
		price = &closed
	case row.PriceCents != nil:
		if err := pricelists.ValidateCents(*row.PriceCents); err != nil {
			return nil, err
		}
		unit := pricing.PerUnit(*row.PriceCents)
		price = &unit
	}

	// Stage: category, created on its first successful sighting.
	if row.Category != nil {
		if cat == nil {
			cat = &models.Category{
				ID: s.tempID(), WorkspaceID: s.workspaceID,
				Name: pendingName, Slug: pendingSlug,
			}
			s.categories[pendingSlug] = cat
			s.newCategories = append(s.newCategories, cat)
		}
		categoryID = &cat.ID
	}
	// Stage: product create-or-patch.
	if !productExists {
		sp = &stagedProduct{Product: models.Product{
			ID: s.tempID(), WorkspaceID: s.workspaceID, CategoryID: categoryID,
			SKU: row.Patch.SKU, Name: row.Patch.Name, Description: row.Patch.Description,
			StockStatus: models.InStock, Active: true,
		}, isNew: true}
		if row.Patch.StockStatus != nil {
			sp.StockStatus = *row.Patch.StockStatus
		}
		if row.Patch.Active != nil {
			sp.Active = *row.Patch.Active
		}
		s.products[row.Patch.SKU] = sp
		s.newProducts = append(s.newProducts, sp)
	} else {
		changed := false
		if row.Patch.Name != "" && row.Patch.Name != sp.Name {
			sp.Name = row.Patch.Name
			changed = true
		}
		if row.Patch.Description != nil && !ptrEqual(row.Patch.Description, sp.Description) {
			sp.Description = row.Patch.Description
			changed = true
		}
		if categoryID != nil && !ptrEqual(categoryID, sp.CategoryID) {
			sp.CategoryID = categoryID
			changed = true
		}
		if row.Patch.StockStatus != nil && *row.Patch.StockStatus != sp.StockStatus {
			sp.StockStatus = *row.Patch.StockStatus
			changed = true
		}
		if row.Patch.Active != nil && *row.Patch.Active != sp.Active {
			sp.Active = *row.Patch.Active
			changed = true
		}
		// A product created earlier in this batch needs no update entry:
		// its insert reads the final staged values at flush time.
		if changed && !sp.dirty && !sp.isNew {
			sp.dirty = true
			s.productUpdates = append(s.productUpdates, sp)
		}
	}
	// Stage: tier update-or-create.
	var tier *stagedTier
	if matched != nil {
		tier = matched
		if row.Tier.Label != tier.Label || row.Tier.UnitsPerPack != tier.UnitsPerPack ||
			row.Tier.MinPacks != tier.MinPacks {
			if row.Tier.UnitsPerPack != tier.UnitsPerPack {
				if item, ok := s.prices[tier.ID]; ok {
					item.setPrice(item.price().Resized())
				}
				if !tier.isNew {
					// flush does the same in every other list.
					s.resized = append(s.resized, tier.ID)
				}
			}
			tier.Label, tier.UnitsPerPack, tier.MinPacks = row.Tier.Label, row.Tier.UnitsPerPack, row.Tier.MinPacks
			if !tier.dirty && !tier.isNew {
				tier.dirty = true
				s.tierUpdates = append(s.tierUpdates, tier)
			}
		}
	} else {
		tier = &stagedTier{PackagingTier: models.PackagingTier{
			ID: s.tempID(), WorkspaceID: s.workspaceID, ProductID: sp.ID,
			Label: row.Tier.Label, UnitsPerPack: row.Tier.UnitsPerPack, MinPacks: row.Tier.MinPacks,
			SortOrder: nextStagedTierSortOrder(tierList),
		}, isNew: true}
		s.tiers[sp.ID] = append(s.tiers[sp.ID], tier)
		s.newTiers = append(s.newTiers, tier)
	}
	// Stage: price update-or-create.
	if price != nil {
		if item, ok := s.prices[tier.ID]; ok {
			if !price.Equal(item.price()) {
				item.setPrice(*price)
				if !item.dirty && !item.isNew {
					item.dirty = true
					s.itemUpdates = append(s.itemUpdates, item)
				}
			}
		} else {
			item := &stagedItem{PriceListItem: models.PriceListItem{
				ID: s.tempID(), WorkspaceID: s.workspaceID, PriceListID: s.priceListID,
				PackagingTierID: tier.ID, UnitPriceCents: price.UnitCents, PackPriceCents: price.PackCents,
			}, isNew: true}
			s.prices[tier.ID] = item
			s.newItems = append(s.newItems, item)
		}
	}
	return tier, nil
}

func (s *stagedBatch) hasWrites() bool {
	return len(s.newCategories)+len(s.newProducts)+len(s.productUpdates)+
		len(s.newTiers)+len(s.tierUpdates)+len(s.newItems)+len(s.itemUpdates) > 0
}

// flush writes every staged change in dependency order: categories,
// product updates then inserts, tier updates then inserts, price updates
// then inserts. The caller runs it inside one transaction, so any error
// leaves zero writes behind and ApplyRows can fall back per row.
func (s *stagedBatch) flush(ctx context.Context) error {
	if !s.hasWrites() {
		return nil
	}
	now := date.Now(ctx)
	s.now = now
	ws := s.workspaceID

	// Categories: reuse any row a preload missed , bulk-insert the rest.
	if len(s.newCategories) > 0 {
		slugs := make([]string, 0, len(s.newCategories))
		for _, c := range s.newCategories {
			slugs = append(slugs, c.Slug)
		}
		found := map[string]models.Category{}
		cats, err := scoped[models.Category](ws).WhereIn("slug", slugs).Get(ctx)
		if err != nil {
			return err
		}
		for _, c := range cats {
			found[c.Slug] = c
		}
		var rows []db.Values
		for _, c := range s.newCategories {
			if f, ok := found[c.Slug]; ok {
				*c = f
				continue
			}
			rows = append(rows, db.Values{
				"workspace_id": ws, "name": c.Name, "slug": c.Slug,
				"sort_order": c.SortOrder, "created_at": now, "updated_at": now,
			})
		}
		if len(rows) > 0 {
			inserted, err := bulkInsertReturning[models.Category](ctx, "categories", rows)
			if err != nil {
				return err
			}
			bySlug := make(map[string]models.Category, len(inserted))
			for _, ic := range inserted {
				bySlug[ic.Slug] = ic
			}
			for _, c := range s.newCategories {
				if _, ok := found[c.Slug]; ok {
					continue
				}
				ic, ok := bySlug[c.Slug]
				if !ok {
					return fmt.Errorf("catalogwrite: category %q not returned by insert", c.Slug)
				}
				*c = ic
			}
		}
	}

	// Product updates in ascending ID order.
	if len(s.productUpdates) > 0 {
		err := bulkUpdate(ctx, "products",
			[]string{"name", "description", "category_id", "stock_status", "active"},
			ws, now, s.productUpdates,
			func(sp *stagedProduct) int64 { return sp.ID },
			func(args []any, sp *stagedProduct) []any {
				var catVal any
				if sp.CategoryID != nil {
					catVal = *sp.CategoryID
				}
				var descVal any
				if sp.Description != nil {
					descVal = *sp.Description
				}
				return append(args, sp.ID, sp.Name, descVal, catVal, string(sp.StockStatus), sp.Active)
			},
		)
		if err != nil {
			return err
		}
	}

	// Product inserts, in row order.
	if len(s.newProducts) > 0 {
		rows := make([]db.Values, 0, len(s.newProducts))
		for _, sp := range s.newProducts {
			rows = append(rows, db.Values{
				"workspace_id": ws, "category_id": sp.CategoryID,
				"sku": sp.SKU, "name": sp.Name, "description": sp.Description,
				"stock_status": sp.StockStatus, "active": sp.Active,
				"sort_order": sp.SortOrder, "created_at": now, "updated_at": now,
			})
		}
		inserted, err := bulkInsertReturning[models.Product](ctx, "products", rows)
		if err != nil {
			return err
		}
		bySKU := make(map[string]models.Product, len(inserted))
		for _, ip := range inserted {
			bySKU[ip.SKU] = ip
		}
		for _, sp := range s.newProducts {
			ip, ok := bySKU[sp.SKU]
			if !ok {
				return fmt.Errorf("catalogwrite: product %q not returned by insert", sp.SKU)
			}
			temp := sp.ID
			sp.ID = ip.ID
			sp.CreatedAt, sp.UpdatedAt = now, now
			s.prodRemap[temp] = ip.ID
		}
	}

	// Tier updates in ascending ID order.
	if len(s.tierUpdates) > 0 {
		err := bulkUpdate(ctx, "packaging_tiers",
			[]string{"label", "units_per_pack", "min_packs"},
			ws, now, s.tierUpdates,
			func(st *stagedTier) int64 { return st.ID },
			func(args []any, st *stagedTier) []any {
				return append(args, st.ID, st.Label, st.UnitsPerPack, st.MinPacks)
			},
		)
		if err != nil {
			return err
		}
		if err := dropPackPrices(ctx, ws, s.resized); err != nil {
			return err
		}
	}

	// Tier inserts. New tiers per product have distinct sort orders
	// (nextStagedTierSortOrder over the staged list), so (product, sort_order)
	// identifies each returned row.
	if len(s.newTiers) > 0 {
		rows := make([]db.Values, 0, len(s.newTiers))
		for _, st := range s.newTiers {
			rows = append(rows, db.Values{
				"workspace_id": ws, "product_id": s.resolveProd(st.ProductID),
				"label": st.Label, "units_per_pack": st.UnitsPerPack, "min_packs": st.MinPacks,
				"sort_order": st.SortOrder, "created_at": now, "updated_at": now,
			})
		}
		inserted, err := bulkInsertReturning[models.PackagingTier](ctx, "packaging_tiers", rows)
		if err != nil {
			return err
		}
		type tierKey struct{ productID, sortOrder int64 }
		byKey := make(map[tierKey]models.PackagingTier, len(inserted))
		for _, it := range inserted {
			byKey[tierKey{it.ProductID, it.SortOrder}] = it
		}
		for _, st := range s.newTiers {
			it, ok := byKey[tierKey{s.resolveProd(st.ProductID), st.SortOrder}]
			if !ok {
				return fmt.Errorf("catalogwrite: tier %q not returned by insert", st.Label)
			}
			temp := st.ID
			st.ID = it.ID
			st.ProductID = it.ProductID
			st.CreatedAt, st.UpdatedAt = now, now
			s.tierRemap[temp] = it.ID
		}
	}

	// Price updates in ascending ID order.
	if len(s.itemUpdates) > 0 {
		err := bulkUpdate(ctx, "price_list_items",
			[]string{"unit_price_cents", "pack_price_cents"},
			ws, now, s.itemUpdates,
			func(si *stagedItem) int64 { return si.ID },
			func(args []any, si *stagedItem) []any {
				return append(args, si.ID, si.UnitPriceCents, si.PackPriceCents)
			},
		)
		if err != nil {
			return err
		}
	}

	// Price inserts.
	if len(s.newItems) > 0 {
		rows := make([]db.Values, 0, len(s.newItems))
		for _, si := range s.newItems {
			rows = append(rows, db.Values{
				"workspace_id": ws, "price_list_id": s.priceListID,
				"packaging_tier_id": s.resolveTier(si.PackagingTierID),
				"unit_price_cents":  si.UnitPriceCents,
				"pack_price_cents":  si.PackPriceCents,
				"created_at":        now, "updated_at": now,
			})
		}
		inserted, err := bulkInsertReturning[models.PriceListItem](ctx, "price_list_items", rows)
		if err != nil {
			return err
		}
		byTier := make(map[int64]models.PriceListItem, len(inserted))
		for _, ii := range inserted {
			byTier[ii.PackagingTierID] = ii
		}
		for _, si := range s.newItems {
			ii, ok := byTier[s.resolveTier(si.PackagingTierID)]
			if !ok {
				return fmt.Errorf("catalogwrite: price item for tier %d not returned by insert", si.PackagingTierID)
			}
			si.ID = ii.ID
			si.PackagingTierID = ii.PackagingTierID
			si.CreatedAt, si.UpdatedAt = now, now
		}
	}
	return nil
}

// commit folds the flushed plan back into the batch maps with real IDs.
func (s *stagedBatch) commit(b *Batch) {
	for slug, c := range s.categories {
		b.categoriesBySlug[slug] = *c
	}
	for sku, sp := range s.products {
		p := sp.Product
		if sp.isNew || sp.dirty {
			p.UpdatedAt = s.now
		}
		b.productsBySKU[sku] = p
	}
	for pid, list := range s.tiers {
		if len(list) == 0 {
			continue
		}
		out := make([]models.PackagingTier, len(list))
		for i, st := range list {
			t := st.PackagingTier
			if st.isNew || st.dirty {
				t.UpdatedAt = s.now
			}
			out[i] = t
		}
		b.tiersByProductID[s.resolveProd(pid)] = out
	}
	for _, si := range s.prices {
		it := si.PriceListItem
		if si.isNew || si.dirty {
			it.UpdatedAt = s.now
		}
		b.pricesByTierID[it.PackagingTierID] = it
	}
}

// maxBound keeps a query far below the database's limit of bound parameters.
const maxBound = 5000

// getWhereIn is a query's rows whose column is one of values, however many
// there are. Its order holds among the rows of one value.
func getWhereIn[T, V any](ctx context.Context, query *model.Builder[T], column string, values []V) ([]T, error) {
	var out []T
	for part := range slices.Chunk(values, maxBound) {
		rows, err := query.WhereIn(column, part).Get(ctx)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

func matchStagedTier(siblings []*stagedTier, in TierInput) *stagedTier {
	for _, st := range siblings {
		if (in.ID != 0 && st.ID == in.ID) || (in.ID == 0 && st.Label == in.Label) {
			return st
		}
	}
	return nil
}

func nextStagedTierSortOrder(siblings []*stagedTier) int64 {
	sortOrder := int64(0)
	for _, st := range siblings {
		if st.SortOrder >= sortOrder {
			sortOrder = st.SortOrder + 1
		}
	}
	return sortOrder
}

func bulkUpdate[T any](
	ctx context.Context,
	table string,
	columns []string,
	workspaceID int64,
	now time.Time,
	rows []T,
	idOf func(T) int64,
	appendRow func(args []any, row T) []any,
) error {
	slices.SortFunc(rows, func(a, b T) int { return cmp.Compare(idOf(a), idOf(b)) })
	conn := db.From(ctx)
	const chunk = 500

	var prefix strings.Builder
	prefix.WriteString("WITH v(id")
	for _, col := range columns {
		prefix.WriteString(", ")
		prefix.WriteString(col)
	}
	prefix.WriteString(") AS (VALUES ")

	tuple := "(" + strings.Repeat("?,", len(columns)) + "?)"

	var suffix strings.Builder
	suffix.WriteString(") UPDATE ")
	suffix.WriteString(table)
	suffix.WriteString(" SET ")
	for _, col := range columns {
		suffix.WriteString(col)
		suffix.WriteString(" = v.")
		suffix.WriteString(col)
		suffix.WriteString(", ")
	}
	suffix.WriteString("updated_at = ? FROM v WHERE ")
	suffix.WriteString(table)
	suffix.WriteString(".workspace_id = ? AND ")
	suffix.WriteString(table)
	suffix.WriteString(".id = v.id")

	prefixStr := prefix.String()
	suffixStr := suffix.String()
	colsPerRow := len(columns) + 1

	var sb strings.Builder
	for part := range slices.Chunk(rows, chunk) {
		sb.Reset()
		sb.Grow(len(prefixStr) + len(suffixStr) + len(part)*(len(tuple)+1))
		sb.WriteString(prefixStr)
		args := make([]any, 0, len(part)*colsPerRow+2)
		for i, row := range part {
			if i > 0 {
				sb.WriteByte(',')
			}
			sb.WriteString(tuple)
			args = appendRow(args, row)
		}
		sb.WriteString(suffixStr)
		args = append(args, now, workspaceID)
		res, err := conn.ExecContext(ctx, sqlutil.RebindPlaceholders(conn.Dialect(), sb.String()), args...)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != int64(len(part)) {
			return fmt.Errorf("catalogwrite: bulk update of %s affected %d rows, want %d", table, n, len(part))
		}
	}
	return nil
}

// bulkInsertReturning inserts rows in chunks and returns every stored row.
func bulkInsertReturning[T any](ctx context.Context, table string, rows []db.Values) ([]T, error) {
	var out []T
	const chunk = 500
	for start := 0; start < len(rows); start += chunk {
		part := rows[start:min(start+chunk, len(rows))]
		inserted, err := db.Table(table).InsertReturning[[]T](ctx, part...)
		if err != nil {
			return nil, err
		}
		out = append(out, inserted...)
	}
	return out, nil
}
