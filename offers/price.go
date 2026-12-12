package offers

import (
	"context"
	"errors"
	"fmt"

	"go.laravel.com/model"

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

	tiers, err := model.Query[models.PackagingTier]().
		WhereEq("workspace_id", o.link.WorkspaceID).WhereIn("id", tierIDs).Get(ctx)
	if err != nil {
		return Priced{}, err
	}
	tiersByID := make(map[int64]models.PackagingTier, len(tiers))
	productIDs := make([]int64, 0, len(tiers))
	for _, tier := range tiers {
		tiersByID[tier.ID] = tier
		productIDs = append(productIDs, tier.ProductID)
	}
	products, err := o.activeProducts(ctx, productIDs)
	if err != nil {
		return Priced{}, err
	}
	resolved, err := o.prices(ctx, tierIDs)
	if err != nil {
		return Priced{}, err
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
