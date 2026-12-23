package offers

import (
	"context"
	"errors"
	"fmt"

	"go.laravel.com/db"

	pricing "app/internal/catalog"
	"app/models"
)

var (
	// ErrBelowMOQ, ErrNoPrice and ErrOverflow are the pure pricing
	// package's sentinels, re-exported so quote failures read in one place.
	ErrBelowMOQ = pricing.ErrBelowMOQ
	ErrNoPrice  = pricing.ErrNoPrice
	ErrOverflow = pricing.ErrOverflow

	ErrNotOffered    = errors.New("offers: product not offered by this link")
	ErrOutOfStock    = errors.New("offers: product out of stock")
	ErrDuplicateTier = errors.New("offers: tier repeated in quote")
	ErrEmptyCart     = errors.New("offers: quote has no lines")
)

// Error describes why Price rejected a cart. Kind is one of the Err*
// sentinels above (match with errors.Is); Index is the offending line,
// or -1 for cart-wide failures (duplicate tier, empty cart, total
// overflow). ProductName, TierLabel and MinPacks identify a below-MOQ
// line so the caller can word its field error.
type Error struct {
	Kind        error
	Index       int
	ProductName string
	TierLabel   string
	MinPacks    int64
}

func (e *Error) Error() string {
	if e.Index >= 0 {
		return fmt.Sprintf("offers: line %d: %v", e.Index, e.Kind)
	}
	return e.Kind.Error()
}

func (e *Error) Unwrap() error { return e.Kind }

// Line is one cart line: a packaging tier and a pack count.
type Line struct {
	TierID int64
	Packs  int64
}

// Priced is a cart priced against this link's offer.
type Priced struct {
	Quote *pricing.Quote
	Items []models.QuoteItem
	Total pricing.Price
}

// Price resolves every cart line against what this link actually offers:
// offered products, their tiers, and the link's price list. Prices from
// the buyer are never trusted. Failures are *Error values whose Kind
// identifies the broken rule; any other error is an infrastructure or
// corrupt-data failure for the caller to surface as-is.
func (o Offer) Price(ctx context.Context, lines []Line) (Priced, error) {
	if len(lines) == 0 {
		return Priced{}, &Error{Kind: ErrEmptyCart, Index: -1}
	}
	tierIDs := make([]int64, 0, len(lines))
	seen := make(map[int64]bool, len(lines))
	for _, line := range lines {
		if seen[line.TierID] {
			return Priced{}, &Error{Kind: ErrDuplicateTier, Index: -1}
		}
		seen[line.TierID] = true
		tierIDs = append(tierIDs, line.TierID)
	}

	if _, err := pricing.ParseCurrency(string(o.priceList.Currency)); err != nil {
		return Priced{}, err
	}
	rows, err := o.quoteRows(ctx, tierIDs)
	if err != nil {
		return Priced{}, err
	}
	tiersByID := make(map[int64]models.PackagingTier, len(rows))
	products := map[int64]models.Product{}
	unitCents, packCents := map[int64]int64{}, map[int64]int64{}
	for _, row := range rows {
		tiersByID[row.TierID] = models.PackagingTier{
			ID: row.TierID, ProductID: row.TierProductID, Label: row.Label,
			UnitsPerPack: row.UnitsPerPack, MinPacks: row.MinPacks,
		}
		if row.UnitPriceCents != nil {
			unitCents[row.TierID] = *row.UnitPriceCents
		}
		if row.PackPriceCents != nil {
			packCents[row.TierID] = *row.PackPriceCents
		}
		if row.ProductID != nil && (o.link.Scope == models.ScopeFull || row.PickID != nil) {
			products[*row.ProductID] = models.Product{
				ID: *row.ProductID, SKU: *row.SKU, Name: *row.Name,
				StockStatus: models.StockStatus(*row.StockStatus),
			}
		}
	}
	resolved := pricing.PriceList{
		Name: o.priceList.Name, Currency: pricing.Currency(o.priceList.Currency),
		ShowPrices: o.priceList.ShowPrices, UnitCents: unitCents, PackCents: packCents,
	}
	quote, err := pricing.NewQuote(resolved)
	if err != nil {
		return Priced{}, err
	}

	items := make([]models.QuoteItem, 0, len(lines))
	for i, line := range lines {
		tier, found := tiersByID[line.TierID]
		product, offered := products[tier.ProductID]
		if !found || !offered {
			return Priced{}, &Error{Kind: ErrNotOffered, Index: i}
		}
		lineErr := &Error{Index: i, ProductName: product.Name, TierLabel: tier.Label, MinPacks: tier.MinPacks}
		if product.StockStatus == models.OutOfStock {
			lineErr.Kind = ErrOutOfStock
			return Priced{}, lineErr
		}
		added, err := quote.Add(product.SKU, product.Name, pricingTier(tier), line.Packs)
		switch {
		case errors.Is(err, pricing.ErrBelowMOQ):
			lineErr.Kind = ErrBelowMOQ
			return Priced{}, lineErr
		case errors.Is(err, pricing.ErrNoPrice):
			lineErr.Kind = ErrNoPrice
			return Priced{}, lineErr
		case errors.Is(err, pricing.ErrOverflow):
			lineErr.Kind = ErrOverflow
			return Priced{}, lineErr
		case err != nil:
			return Priced{}, err
		}
		subtotal, err := added.Subtotal()
		if err != nil {
			return Priced{}, err
		}
		item := models.QuoteItem{
			ProductID: product.ID, PackagingTierID: tier.ID, SKU: product.SKU, Name: product.Name,
			TierLabel: tier.Label, UnitsPerPack: tier.UnitsPerPack, Packs: line.Packs,
			PricesHidden: added.Price.Hidden,
		}
		if !added.Price.Hidden {
			item.UnitPriceCents = added.Price.UnitPrice.Cents
			item.LineTotalCents = subtotal.UnitPrice.Cents
		}
		items = append(items, item)
	}
	total, err := quote.Total()
	if errors.Is(err, pricing.ErrOverflow) {
		return Priced{}, &Error{Kind: ErrOverflow, Index: -1}
	}
	if err != nil {
		return Priced{}, err
	}
	return Priced{Quote: quote, Items: items, Total: total}, nil
}

// quoteRow is one cart tier with its product, curated pick, and price
// from a single join. The joined fields are nil when the product is
// missing, inactive, or foreign (ProductID), the product is not picked
// for a curated link (PickID), or the price list has no item for the
// tier (UnitPriceCents).
type quoteRow struct {
	TierID         int64   `db:"tier_id"`
	TierProductID  int64   `db:"tier_product_id"`
	Label          string  `db:"label"`
	UnitsPerPack   int64   `db:"units_per_pack"`
	MinPacks       int64   `db:"min_packs"`
	ProductID      *int64  `db:"product_id"`
	SKU            *string `db:"sku"`
	Name           *string `db:"name"`
	StockStatus    *string `db:"stock_status"`
	PickID         *int64  `db:"pick_id"`
	UnitPriceCents *int64  `db:"unit_price_cents"`
	PackPriceCents *int64  `db:"pack_price_cents"`
}

// quoteRows loads the cart tiers in one scan: tiers left-joined to their
// active product in the link's workspace — and, for curated links, to
// the pick — and to the link's price list, which a hidden list needs no
// price column from.
func (o Offer) quoteRows(ctx context.Context, tierIDs []int64) ([]quoteRow, error) {
	columns := []string{
		"packaging_tiers.id AS tier_id",
		"packaging_tiers.product_id AS tier_product_id",
		"packaging_tiers.label", "packaging_tiers.units_per_pack", "packaging_tiers.min_packs",
		"products.id AS product_id", "products.sku", "products.name", "products.stock_status",
	}
	query := db.Table("packaging_tiers").
		WhereEq("packaging_tiers.workspace_id", o.link.WorkspaceID).
		WhereIn("packaging_tiers.id", tierIDs).
		LeftJoinOn("products", func(q *db.Query) *db.Query {
			return q.WhereColumn("products.id", "=", "packaging_tiers.product_id").
				WhereEq("products.workspace_id", o.link.WorkspaceID).
				WhereEq("products.active", true)
		})
	if o.link.Scope != models.ScopeFull {
		columns = append(columns, "catalog_link_products.id AS pick_id")
		query = query.LeftJoinOn("catalog_link_products", func(q *db.Query) *db.Query {
			return q.WhereColumn("catalog_link_products.product_id", "=", "packaging_tiers.product_id").
				WhereEq("catalog_link_products.workspace_id", o.link.WorkspaceID).
				WhereEq("catalog_link_products.catalog_link_id", o.link.ID)
		})
	}
	if o.priceList.ShowPrices {
		columns = append(columns, "price_list_items.unit_price_cents", "price_list_items.pack_price_cents")
		query = query.LeftJoinOn("price_list_items", func(q *db.Query) *db.Query {
			return q.WhereColumn("price_list_items.packaging_tier_id", "=", "packaging_tiers.id").
				WhereEq("price_list_items.workspace_id", o.priceList.WorkspaceID).
				WhereEq("price_list_items.price_list_id", o.priceList.ID)
		})
	}
	return query.Select(columns...).Get[quoteRow](ctx)
}
