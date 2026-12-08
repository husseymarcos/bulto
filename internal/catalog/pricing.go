package catalog

import (
	"errors"
	"fmt"
)

var ErrNoPrice = errors.New("catalog: no price for packaging tier")

// PriceList maps packaging tier IDs to per-unit prices in cents.
// When ShowPrices is false (e.g. "Sin precios") every lookup is quote-only.
type PriceList struct {
	Name       string
	Currency   Currency
	ShowPrices bool
	UnitCents  map[int64]int64
}

// Price is a resolved per-unit price, or a hidden quote-only price.
type Price struct {
	Hidden    bool
	UnitPrice Money
}

func (p Price) String() string {
	if p.Hidden {
		return "A cotizar"
	}
	return p.UnitPrice.String()
}

func (pl PriceList) Lookup(tierID int64) (Price, error) {
	if _, err := ParseCurrency(string(pl.Currency)); err != nil {
		return Price{}, err
	}
	if !pl.ShowPrices {
		return Price{Hidden: true, UnitPrice: Money{Currency: pl.Currency}}, nil
	}
	cents, ok := pl.UnitCents[tierID]
	if !ok {
		return Price{}, fmt.Errorf("%w: tier %d in %q", ErrNoPrice, tierID, pl.Name)
	}
	if cents < 0 {
		return Price{}, fmt.Errorf("%w: negative price for tier %d", ErrNoPrice, tierID)
	}
	return Price{UnitPrice: Money{Cents: cents, Currency: pl.Currency}}, nil
}
