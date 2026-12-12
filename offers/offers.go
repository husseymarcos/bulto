// Package offers is the one place that decides what a share link
// (/c/{token}) offers its buyers, and at what price.
//
// The rules it owns:
//
//   - Offered products are active products of the link's workspace. A
//     curated link offers only its picked products, in pick order.
//   - A tier with no price in the link's price list (a shown list with no
//     item for the tier) is not shown on the buyer page and is rejected
//     at quote time with ErrNoPrice: the tiers buyers see are exactly the
//     tiers they can quote. A list that hides prices shows every tier as
//     hidden and quotes it at hidden prices, with no price item needed.
//   - Out-of-stock products are shown on the buyer page but cannot be
//     quoted (ErrOutOfStock).
package offers

import (
	"context"
	"strconv"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"

	pricing "app/internal/catalog"
	"app/models"
)

// Offer is what one share link offers: its workspace catalog scope priced
// from one price list. Build it from a link buyers may open (see
// handlers/catalog.Available) and that link's price list.
type Offer struct {
	link      models.CatalogLink
	priceList models.PriceList
}

func New(link models.CatalogLink, priceList models.PriceList) Offer {
	return Offer{link: link, priceList: priceList}
}

// Tier is one packaging tier as buyers see it. UnitPriceCents is the
// per-unit price in minor units, as a string; it is nil when the price
// list hides prices.
type Tier struct {
	ID             int64   `json:"id"`
	Label          string  `json:"label"`
	UnitsPerPack   int64   `json:"units_per_pack"`
	MinPacks       int64   `json:"min_packs"`
	UnitPriceCents *string `json:"unit_price_cents"`
	Hidden         bool    `json:"hidden"`
}

// Product is one offered product on the buyer page.
type Product struct {
	ID          int64   `json:"id"`
	CategoryID  *int64  `json:"category_id"`
	SKU         string  `json:"sku"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	StockStatus string  `json:"stock_status"`
	ThumbURL    *string `json:"thumb_url"`
	Tiers       []Tier  `json:"tiers"`
}

// Products returns the buyer view of this link: offered products in link
// order, each with its shown tiers priced from the link's price list.
func (o Offer) Products(ctx context.Context) ([]Product, error) {
	products, err := o.offeredProducts(ctx)
	if err != nil {
		return nil, err
	}
	if len(products) == 0 {
		return []Product{}, nil
	}
	ids := make([]int64, 0, len(products))
	for _, product := range products {
		ids = append(ids, product.ID)
	}
	tiers, err := o.pricedTiers(ctx, ids)
	if err != nil {
		return nil, err
	}
	if _, err := pricing.ParseCurrency(string(o.priceList.Currency)); err != nil {
		return nil, err
	}
	thumbs, err := o.firstThumbs(ctx, ids)
	if err != nil {
		return nil, err
	}
	tiersByProduct := make(map[int64][]Tier, len(products))
	for _, tier := range tiers {
		row := Tier{
			ID: tier.ID, Label: tier.Label, UnitsPerPack: tier.UnitsPerPack,
			MinPacks: tier.MinPacks, Hidden: !o.priceList.ShowPrices,
		}
		if o.priceList.ShowPrices {
			if tier.UnitPriceCents == nil || *tier.UnitPriceCents < 0 {
				continue
			}
			centsText := strconv.FormatInt(*tier.UnitPriceCents, 10)
			row.UnitPriceCents = &centsText
		}
		tiersByProduct[tier.ProductID] = append(tiersByProduct[tier.ProductID], row)
	}
	out := make([]Product, 0, len(products))
	for _, product := range products {
		row := Product{
			ID: product.ID, CategoryID: product.CategoryID, SKU: product.SKU, Name: product.Name,
			Description: product.Description, StockStatus: string(product.StockStatus),
			ThumbURL: thumbs[product.ID], Tiers: tiersByProduct[product.ID],
		}
		if row.Tiers == nil {
			row.Tiers = []Tier{}
		}
		out = append(out, row)
	}
	return out, nil
}

// pricedTier is one packaging tier with its price from the link's price
// list; UnitPriceCents is nil when the list has no item for the tier.
type pricedTier struct {
	ID             int64
	ProductID      int64
	Label          string
	UnitsPerPack   int64
	MinPacks       int64
	UnitPriceCents *int64
}

// pricedTiers loads the offered products' tiers in tier order. A list
// that shows prices joins its items in the same scan; a hidden list
// needs no price column.
func (o Offer) pricedTiers(ctx context.Context, productIDs []int64) ([]pricedTier, error) {
	query := db.Table("packaging_tiers").
		WhereEq("packaging_tiers.workspace_id", o.link.WorkspaceID).
		WhereIn("packaging_tiers.product_id", productIDs).
		OrderBy("packaging_tiers.sort_order").OrderBy("packaging_tiers.id")
	columns := []string{
		"packaging_tiers.id", "packaging_tiers.product_id", "packaging_tiers.label",
		"packaging_tiers.units_per_pack", "packaging_tiers.min_packs",
	}
	if o.priceList.ShowPrices {
		columns = append(columns, "price_list_items.unit_price_cents")
		query = query.LeftJoinOn("price_list_items", func(q *db.Query) *db.Query {
			return q.WhereColumn("price_list_items.packaging_tier_id", "=", "packaging_tiers.id").
				WhereEq("price_list_items.workspace_id", o.priceList.WorkspaceID).
				WhereEq("price_list_items.price_list_id", o.priceList.ID)
		})
	}
	return query.Select(columns...).Get[pricedTier](ctx)
}

// Offers reports whether buyers of this link can see the product: an
// active product of the workspace, picked for curated links.
func (o Offer) Offers(ctx context.Context, productID int64) (bool, error) {
	found, err := model.Query[models.Product]().
		WhereEq("workspace_id", o.link.WorkspaceID).
		WhereEq("id", productID).
		WhereEq("active", true).
		Exists(ctx)
	if err != nil || !found || o.link.Scope == models.ScopeFull {
		return found, err
	}
	return model.Query[models.CatalogLinkProduct]().
		WhereEq("workspace_id", o.link.WorkspaceID).
		WhereEq("catalog_link_id", o.link.ID).
		WhereEq("product_id", productID).
		Exists(ctx)
}

// offeredProducts lists the products this link shows, in link order: by
// sort order for a full link, by pick order for a curated one.
func (o Offer) offeredProducts(ctx context.Context) ([]models.Product, error) {
	base := func() *db.Query {
		return db.Table("products").
			Select("id", "category_id", "sku", "name", "description", "stock_status").
			WhereEq("workspace_id", o.link.WorkspaceID).WhereEq("active", true)
	}
	if o.link.Scope == models.ScopeFull {
		return base().OrderBy("sort_order").OrderBy("id").Get[models.Product](ctx)
	}
	picks, err := o.picks(ctx, nil)
	if err != nil {
		return nil, err
	}
	if len(picks) == 0 {
		return []models.Product{}, nil
	}
	rows, err := base().WhereIn("id", picks).Get[models.Product](ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]models.Product, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	ordered := make([]models.Product, 0, len(picks))
	for _, productID := range picks {
		if product, found := byID[productID]; found {
			ordered = append(ordered, product)
		}
	}
	return ordered, nil
}

// activeProducts returns the active products among ids that this link
// offers, keyed by product ID.
func (o Offer) activeProducts(ctx context.Context, ids []int64) (map[int64]models.Product, error) {
	offered := map[int64]models.Product{}
	if len(ids) == 0 {
		return offered, nil
	}
	if o.link.Scope != models.ScopeFull {
		picked, err := o.picks(ctx, ids)
		if err != nil {
			return nil, err
		}
		if len(picked) == 0 {
			return offered, nil
		}
		ids = picked
	}
	products, err := model.Query[models.Product]().
		WhereEq("workspace_id", o.link.WorkspaceID).WhereEq("active", true).WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, product := range products {
		offered[product.ID] = product
	}
	return offered, nil
}

// picks returns the link's curated product IDs in pick order. When only
// is non-empty, picks outside it are dropped.
func (o Offer) picks(ctx context.Context, only []int64) ([]int64, error) {
	query := db.Table("catalog_link_products").Select("product_id").
		WhereEq("workspace_id", o.link.WorkspaceID).WhereEq("catalog_link_id", o.link.ID).
		OrderBy("sort_order").OrderBy("id")
	if len(only) > 0 {
		query = query.WhereIn("product_id", only)
	}
	rows, err := query.Get[models.CatalogLinkProduct](ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ProductID)
	}
	return ids, nil
}

// prices resolves the link's price list for the given tiers: every price
// item of the list for those tiers, or none when the list hides prices
// (lookups then answer hidden without an item).
func (o Offer) prices(ctx context.Context, tierIDs []int64) (pricing.PriceList, error) {
	if _, err := pricing.ParseCurrency(string(o.priceList.Currency)); err != nil {
		return pricing.PriceList{}, err
	}
	resolved := pricing.PriceList{
		Name: o.priceList.Name, Currency: pricing.Currency(o.priceList.Currency),
		ShowPrices: o.priceList.ShowPrices, UnitCents: map[int64]int64{},
	}
	if !o.priceList.ShowPrices || len(tierIDs) == 0 {
		return resolved, nil
	}
	items, err := db.Table("price_list_items").
		Select("packaging_tier_id", "unit_price_cents").
		WhereEq("workspace_id", o.priceList.WorkspaceID).WhereEq("price_list_id", o.priceList.ID).
		WhereIn("packaging_tier_id", tierIDs).Get[models.PriceListItem](ctx)
	if err != nil {
		return pricing.PriceList{}, err
	}
	for _, item := range items {
		resolved.UnitCents[item.PackagingTierID] = item.UnitPriceCents
	}
	return resolved, nil
}

func (o Offer) firstThumbs(ctx context.Context, productIDs []int64) (map[int64]*string, error) {
	thumbs := make(map[int64]*string, len(productIDs))
	if len(productIDs) == 0 {
		return thumbs, nil
	}
	images, err := db.Table("product_images").
		Select("product_id", "storage_path", "thumb_path").
		WhereEq("workspace_id", o.link.WorkspaceID).WhereIn("product_id", productIDs).
		OrderBy("sort_order").OrderBy("id").Limit(1).LimitPer("product_id").
		Get[models.ProductImage](ctx)
	if err != nil {
		return nil, err
	}
	disk := storage.Use("public")
	for _, image := range images {
		path := image.StoragePath
		if image.ThumbPath != nil && *image.ThumbPath != "" {
			path = *image.ThumbPath
		}
		url, err := disk.URL(ctx, path)
		if err != nil {
			return nil, err
		}
		thumbs[image.ProductID] = &url
	}
	return thumbs, nil
}

func pricingTier(tier models.PackagingTier) pricing.Tier {
	return pricing.Tier{
		ID: tier.ID, Label: tier.Label, UnitsPerPack: tier.UnitsPerPack, MinPacks: tier.MinPacks,
	}
}
