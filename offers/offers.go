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
	"errors"
	"fmt"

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
	tiers, err := model.Query[models.PackagingTier]().
		WhereEq("workspace_id", o.link.WorkspaceID).WhereIn("product_id", ids).
		OrderBy("sort_order").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	tierIDs := make([]int64, 0, len(tiers))
	for _, tier := range tiers {
		tierIDs = append(tierIDs, tier.ID)
	}
	resolved, err := o.prices(ctx, tierIDs)
	if err != nil {
		return nil, err
	}
	thumbs, err := o.firstThumbs(ctx, ids)
	if err != nil {
		return nil, err
	}
	tiersByProduct := make(map[int64][]Tier, len(products))
	for _, tier := range tiers {
		price, err := resolved.Lookup(tier.ID)
		if errors.Is(err, pricing.ErrNoPrice) {
			continue
		}
		if err != nil {
			return nil, err
		}
		row := Tier{
			ID: tier.ID, Label: tier.Label, UnitsPerPack: tier.UnitsPerPack,
			MinPacks: tier.MinPacks, Hidden: price.Hidden,
		}
		if !price.Hidden {
			cents := fmt.Sprint(price.UnitPrice.Cents)
			row.UnitPriceCents = &cents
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
	base := model.Query[models.Product]().WhereEq("workspace_id", o.link.WorkspaceID).WhereEq("active", true)
	if o.link.Scope == models.ScopeFull {
		return base.OrderBy("sort_order").OrderBy("id").Get(ctx)
	}
	picks, err := o.picks(ctx, nil)
	if err != nil {
		return nil, err
	}
	if len(picks) == 0 {
		return []models.Product{}, nil
	}
	rows, err := base.WhereIn("id", picks).Get(ctx)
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
	query := model.Query[models.CatalogLinkProduct]().
		WhereEq("workspace_id", o.link.WorkspaceID).WhereEq("catalog_link_id", o.link.ID).
		OrderBy("sort_order").OrderBy("id")
	if len(only) > 0 {
		query = query.WhereIn("product_id", only)
	}
	rows, err := query.Get(ctx)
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
	items, err := model.Query[models.PriceListItem]().
		WhereEq("workspace_id", o.priceList.WorkspaceID).WhereEq("price_list_id", o.priceList.ID).
		WhereIn("packaging_tier_id", tierIDs).Get(ctx)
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
	images, err := model.Query[models.ProductImage]().
		WhereEq("workspace_id", o.link.WorkspaceID).WhereIn("product_id", productIDs).
		OrderBy("sort_order").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	disk := storage.Use("public")
	for _, image := range images {
		if _, done := thumbs[image.ProductID]; done {
			continue
		}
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
