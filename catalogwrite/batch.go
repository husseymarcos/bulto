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
	productIDs := make([]int64, 0, len(uniqSKUs))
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
	tierIDs := make([]int64, 0, len(productIDs))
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

// ApplyRows writes rows in order, isolating each row's failure. Rows are
// validated and staged against copies of the batch state first: a row
// failing validation stages nothing and reports a RowError, exactly as
// the legacy per-row savepoint rollback left no trace, so the next row
// for the same SKU or category starts clean. The staged writes then
// flush in bulk inside one transaction (a few statements per batch
// instead of a savepoint plus three statements per row). If the flush
// fails at the database it rolls back and the rows replay through
// applyRowsPerRow, whose applyRow opens the per-row transaction, so
// DB-level failures keep their original isolation; batch state commits
// only after a successful flush.
//
// err is reserved for fatal failures no single row owns (a canceled
// context); row-level problems come back in errs. Work already applied
// is counted in applied.
func (b *Batch) ApplyRows(ctx context.Context, rows []Row) (applied int, errs []RowError, err error) {
	if len(rows) == 0 {
		return 0, nil, nil
	}
	staged, applied, errs, ok := b.planRows(ctx, rows)
	if !ok {
		return b.applyRowsPerRow(ctx, rows)
	}
	if err := db.Transaction(ctx, func(tx context.Context) error {
		return staged.flush(tx)
	}); err != nil {
		return b.applyRowsPerRow(ctx, rows)
	}
	staged.commit(b)
	return applied, errs, nil
}

// planRows stages rows without touching the database. ok is false when
// the context died mid-plan; the caller then runs the legacy path, which
// owns the canceled-context return semantics.
func (b *Batch) planRows(ctx context.Context, rows []Row) (s *stagedBatch, applied int, errs []RowError, ok bool) {
	s = b.newStagedBatch()
	for i, row := range rows {
		if ctx.Err() != nil {
			return nil, 0, nil, false
		}
		if err := s.stageRow(row); err != nil {
			errs = append(errs, RowError{Index: i, SKU: row.Patch.SKU, Err: err})
			continue
		}
		applied++
	}
	return s, applied, errs, true
}

// applyRowsPerRow writes one row at a time through applyRow, which opens
// the per-row transaction its isolation needs. It runs only when
// planning was interrupted or the bulk flush failed.
func (b *Batch) applyRowsPerRow(ctx context.Context, rows []Row) (applied int, errs []RowError, err error) {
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

// stagedBatch is the in-memory plan for one ApplyRows call: copies of the
// batch maps (so a failed flush leaves the batch untouched) plus change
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

	catRemap  map[int64]int64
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

func (b *Batch) newStagedBatch() *stagedBatch {
	s := &stagedBatch{
		workspaceID:   b.workspaceID,
		priceListID:   b.priceListID,
		categories:    make(map[string]*models.Category, len(b.categoriesBySlug)),
		categorySlugs: make(map[string]string, len(b.slugsByCategoryName)),
		products:      make(map[string]*stagedProduct, len(b.productsBySKU)),
		tiers:         make(map[int64][]*stagedTier, len(b.tiersByProductID)),
		prices:        make(map[int64]*stagedItem, len(b.pricesByTierID)),
		catRemap:      map[int64]int64{},
		prodRemap:     map[int64]int64{},
		tierRemap:     map[int64]int64{},
	}
	catPool := make([]models.Category, len(b.categoriesBySlug))
	ci := 0
	for slug, c := range b.categoriesBySlug {
		catPool[ci] = c
		s.categories[slug] = &catPool[ci]
		ci++
	}
	for name, slug := range b.slugsByCategoryName {
		s.categorySlugs[name] = slug
	}
	prodPool := make([]stagedProduct, len(b.productsBySKU))
	pi := 0
	for sku, p := range b.productsBySKU {
		prodPool[pi].Product = p
		s.products[sku] = &prodPool[pi]
		pi++
	}
	totalTiers := 0
	for _, list := range b.tiersByProductID {
		totalTiers += len(list)
	}
	tierPool := make([]stagedTier, totalTiers)
	tierPtrs := make([]*stagedTier, totalTiers)
	ti := 0
	for pid, list := range b.tiersByProductID {
		start := ti
		for _, tier := range list {
			tierPool[ti].PackagingTier = tier
			tierPtrs[ti] = &tierPool[ti]
			ti++
		}
		s.tiers[pid] = tierPtrs[start:ti:ti]
	}
	itemPool := make([]stagedItem, len(b.pricesByTierID))
	ii := 0
	for tid, item := range b.pricesByTierID {
		itemPool[ii].PriceListItem = item
		s.prices[tid] = &itemPool[ii]
		ii++
	}
	return s
}

func (s *stagedBatch) tempID() int64 {
	s.nextTemp--
	return s.nextTemp
}

func (s *stagedBatch) resolveCat(id int64) int64 {
	if id < 0 {
		return s.catRemap[id]
	}
	return id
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

// stageRow validates one row in writeRow's step order and, when valid,
// stages its writes. Validation reads staged state but mutates none of it
// (except the deterministic slug cache, as writeRow does), so a rejected
// row leaves no trace: no category, product, tier, or price is staged.
func (s *stagedBatch) stageRow(row Row) error {
	// Category: slug must be usable, checked before every other step.
	var (
		cat         *models.Category
		categoryID  *int64
		pendingName string
		pendingSlug string
	)
	if row.Category != nil {
		name := strings.TrimSpace(*row.Category)
		slug, ok := s.categorySlugs[name]
		if !ok {
			slug = Slug(name)
			s.categorySlugs[name] = slug
		}
		if slug == "" {
			return fmt.Errorf("category %q has no usable name", *row.Category)
		}
		cat = s.categories[slug]
		pendingName, pendingSlug = name, slug
	}
	// Product: stock status, then create requirements.
	if row.Patch.StockStatus != nil && !validStockStatus(*row.Patch.StockStatus) {
		return fmt.Errorf("catalogwrite: stock status %q must be in_stock, low_stock or out_of_stock", *row.Patch.StockStatus)
	}
	sp, productExists := s.products[row.Patch.SKU]
	if !productExists && (row.Patch.SKU == "" || row.Patch.Name == "") {
		return fmt.Errorf("catalogwrite: sku and name are required to create a product")
	}
	// Tier: shape, then match against the product's staged tiers (in
	// staged order, as writeTier sees them), then the duplicate-label
	// guard for ID-matched renames.
	if err := pricingTier(row.Tier).Validate(); err != nil {
		return err
	}
	var tierList []*stagedTier
	var matched *stagedTier
	if productExists {
		tierList = s.tiers[sp.ID]
		matched = matchStagedTier(tierList, row.Tier)
	}
	if matched != nil && row.Tier.Label != matched.Label {
		if matchStagedTier(tierList, TierInput{Label: row.Tier.Label}) != nil {
			return ErrDuplicateTierLabel
		}
	}
	if row.Tier.ID != 0 && matched == nil {
		return ErrTierNotOnProduct
	}
	// Price: shared limits, checked before anything is staged.
	if row.PriceCents != nil {
		if err := priceError(pricelists.ValidateCents(*row.PriceCents)); err != nil {
			return err
		}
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
	// Stage: product create-or-patch, mirroring writeProduct's changes.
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
	// Stage: tier update-or-create, mirroring writeTier.
	var tier *stagedTier
	if matched != nil {
		tier = matched
		if row.Tier.Label != tier.Label || row.Tier.UnitsPerPack != tier.UnitsPerPack ||
			row.Tier.MinPacks != tier.MinPacks {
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
	// Stage: price update-or-create, mirroring writePrice.
	if row.PriceCents != nil {
		if item, ok := s.prices[tier.ID]; ok {
			if *row.PriceCents != item.UnitPriceCents {
				item.UnitPriceCents = *row.PriceCents
				if !item.dirty && !item.isNew {
					item.dirty = true
					s.itemUpdates = append(s.itemUpdates, item)
				}
			}
		} else {
			item := &stagedItem{PriceListItem: models.PriceListItem{
				ID: s.tempID(), WorkspaceID: s.workspaceID, PriceListID: s.priceListID,
				PackagingTierID: tier.ID, UnitPriceCents: *row.PriceCents,
			}, isNew: true}
			s.prices[tier.ID] = item
			s.newItems = append(s.newItems, item)
		}
	}
	return nil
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

	// Categories: reuse any row a preload missed (as EnsureCategory's
	// SELECT would), bulk-insert the rest.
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
				temp := c.ID
				*c = f
				s.catRemap[temp] = f.ID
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
				temp := c.ID
				*c = ic
				s.catRemap[temp] = ic.ID
			}
		}
	}

	// Product updates via a single prepared statement in ascending ID order.
	if len(s.productUpdates) > 0 {
		if err := s.flushProductUpdates(ctx, ws, now); err != nil {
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

	// Tier updates via a single prepared statement in ascending ID order.
	if len(s.tierUpdates) > 0 {
		if err := s.flushTierUpdates(ctx, ws, now); err != nil {
			return err
		}
	}

	// Tier inserts. New tiers per product have distinct sort orders
	// (nextTierSortOrder over the staged list), so (product, sort_order)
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

	// Price updates via a single prepared statement in ascending ID order.
	if len(s.itemUpdates) > 0 {
		if err := s.flushItemUpdates(ctx, ws, now); err != nil {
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
	return models.BumpCatalogVersion(ctx, ws)
}

// commit folds the flushed plan back into the batch maps with real IDs,
// mirroring what applyRow stores per successful row.
func (s *stagedBatch) commit(b *Batch) {
	b.slugsByCategoryName = s.categorySlugs
	for slug, c := range s.categories {
		b.categoriesBySlug[slug] = *c
	}
	for sku, sp := range s.products {
		p := sp.Product
		if p.CategoryID != nil {
			v := s.resolveCat(*p.CategoryID)
			p.CategoryID = &v
		}
		if sp.isNew || sp.dirty {
			p.UpdatedAt = s.now
		}
		b.productsBySKU[sku] = p
	}
	tiers := make(map[int64][]models.PackagingTier, len(s.tiers))
	for pid, list := range s.tiers {
		if len(list) == 0 {
			continue
		}
		out := make([]models.PackagingTier, len(list))
		for i, st := range list {
			t := st.PackagingTier
			if t.ProductID < 0 {
				t.ProductID = s.prodRemap[t.ProductID]
			}
			if st.isNew || st.dirty {
				t.UpdatedAt = s.now
			}
			out[i] = t
		}
		tiers[s.resolveProd(pid)] = out
	}
	b.tiersByProductID = tiers
	prices := make(map[int64]models.PriceListItem, len(s.prices))
	for _, si := range s.prices {
		it := si.PriceListItem
		if it.PackagingTierID < 0 {
			it.PackagingTierID = s.tierRemap[it.PackagingTierID]
		}
		if si.isNew || si.dirty {
			it.UpdatedAt = s.now
		}
		prices[it.PackagingTierID] = it
	}
	b.pricesByTierID = prices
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

func bindPlaceholders(d db.Dialect, query string) string {
	if d != db.Postgres {
		return query
	}
	var sb strings.Builder
	sb.Grow(len(query) + 16)
	n := 0
	for i := 0; i < len(query); i++ {
		if query[i] == '?' {
			n++
			fmt.Fprintf(&sb, "$%d", n)
		} else {
			sb.WriteByte(query[i])
		}
	}
	return sb.String()
}

func (s *stagedBatch) flushProductUpdates(ctx context.Context, workspaceID int64, now time.Time) error {
	slices.SortFunc(s.productUpdates, func(a, b *stagedProduct) int { return cmp.Compare(a.ID, b.ID) })
	conn := db.From(ctx)
	const chunk = 500
	var sb strings.Builder
	for start := 0; start < len(s.productUpdates); start += chunk {
		part := s.productUpdates[start:min(start+chunk, len(s.productUpdates))]
		sb.Reset()
		sb.Grow(256 + len(part)*20)
		sb.WriteString("WITH v(id, name, description, category_id, stock_status, active) AS (VALUES ")
		args := make([]any, 0, len(part)*6+2)
		for i, sp := range part {
			if i > 0 {
				sb.WriteByte(',')
			}
			sb.WriteString("(?,?,?,?,?,?)")
			var catVal any
			if sp.CategoryID != nil {
				catVal = s.resolveCat(*sp.CategoryID)
			}
			var descVal any
			if sp.Description != nil {
				descVal = *sp.Description
			}
			args = append(args, sp.ID, sp.Name, descVal, catVal, string(sp.StockStatus), sp.Active)
		}
		sb.WriteString(") UPDATE products SET name = v.name, description = v.description, category_id = v.category_id, stock_status = v.stock_status, active = v.active, updated_at = ? FROM v WHERE products.workspace_id = ? AND products.id = v.id")
		args = append(args, now, workspaceID)
		res, err := conn.ExecContext(ctx, bindPlaceholders(conn.Dialect(), sb.String()), args...)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != int64(len(part)) {
			return fmt.Errorf("catalogwrite: bulk update of products affected %d rows, want %d", n, len(part))
		}
	}
	return nil
}

func (s *stagedBatch) flushTierUpdates(ctx context.Context, workspaceID int64, now time.Time) error {
	slices.SortFunc(s.tierUpdates, func(a, b *stagedTier) int { return cmp.Compare(a.ID, b.ID) })
	conn := db.From(ctx)
	const chunk = 500
	var sb strings.Builder
	for start := 0; start < len(s.tierUpdates); start += chunk {
		part := s.tierUpdates[start:min(start+chunk, len(s.tierUpdates))]
		sb.Reset()
		sb.Grow(220 + len(part)*12)
		sb.WriteString("WITH v(id, label, units_per_pack, min_packs) AS (VALUES ")
		args := make([]any, 0, len(part)*4+2)
		for i, st := range part {
			if i > 0 {
				sb.WriteByte(',')
			}
			sb.WriteString("(?,?,?,?)")
			args = append(args, st.ID, st.Label, st.UnitsPerPack, st.MinPacks)
		}
		sb.WriteString(") UPDATE packaging_tiers SET label = v.label, units_per_pack = v.units_per_pack, min_packs = v.min_packs, updated_at = ? FROM v WHERE packaging_tiers.workspace_id = ? AND packaging_tiers.id = v.id")
		args = append(args, now, workspaceID)
		res, err := conn.ExecContext(ctx, bindPlaceholders(conn.Dialect(), sb.String()), args...)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != int64(len(part)) {
			return fmt.Errorf("catalogwrite: bulk update of packaging_tiers affected %d rows, want %d", n, len(part))
		}
	}
	return nil
}

func (s *stagedBatch) flushItemUpdates(ctx context.Context, workspaceID int64, now time.Time) error {
	slices.SortFunc(s.itemUpdates, func(a, b *stagedItem) int { return cmp.Compare(a.ID, b.ID) })
	conn := db.From(ctx)
	const chunk = 500
	var sb strings.Builder
	for start := 0; start < len(s.itemUpdates); start += chunk {
		part := s.itemUpdates[start:min(start+chunk, len(s.itemUpdates))]
		sb.Reset()
		sb.Grow(180 + len(part)*8)
		sb.WriteString("WITH v(id, unit_price_cents) AS (VALUES ")
		args := make([]any, 0, len(part)*2+2)
		for i, si := range part {
			if i > 0 {
				sb.WriteByte(',')
			}
			sb.WriteString("(?,?)")
			args = append(args, si.ID, si.UnitPriceCents)
		}
		sb.WriteString(") UPDATE price_list_items SET unit_price_cents = v.unit_price_cents, updated_at = ? FROM v WHERE price_list_items.workspace_id = ? AND price_list_items.id = v.id")
		args = append(args, now, workspaceID)
		res, err := conn.ExecContext(ctx, bindPlaceholders(conn.Dialect(), sb.String()), args...)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != int64(len(part)) {
			return fmt.Errorf("catalogwrite: bulk update of price_list_items affected %d rows, want %d", n, len(part))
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
