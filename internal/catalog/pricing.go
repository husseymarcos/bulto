package catalog

import (
	"errors"
	"fmt"
	"strconv"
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

// String formats like Money.String (see TestPriceStringMatchesMoney)
// without fmt.Sprintf and its extra allocations: this runs per quote
// line when the order message is rendered.
func (p Price) String() string {
	if p.Hidden {
		return "A cotizar"
	}
	m := p.UnitPrice
	cents := m.Cents
	abs := uint64(cents)
	if cents < 0 {
		abs = uint64(-(cents + 1)) + 1
	}
	var buf [48]byte
	b := buf[:0]
	if cents < 0 {
		b = append(b, '-')
	}
	if m.Currency == USD {
		b = append(b, "US$"...)
	} else {
		b = append(b, '$')
	}
	b = append(b, ' ')
	var tmp [20]byte
	digits := strconv.AppendUint(tmp[:0], abs/100, 10)
	for i, c := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b = append(b, '.')
		}
		b = append(b, c)
	}
	frac := abs % 100
	b = append(b, ',', byte('0'+frac/10), byte('0'+frac%10))
	return string(b)
}

func (pl PriceList) Lookup(tierID int64) (Price, error) {
	// Fast path: exact canonical currencies skip ParseCurrency's
	// TrimSpace+ToUpper scan on every per-line lookup. Anything else
	// falls through to ParseCurrency, preserving its behavior (and
	// errors) for lowercase, padded, or unknown currencies.
	if pl.Currency != USD && pl.Currency != ARS {
		if _, err := ParseCurrency(string(pl.Currency)); err != nil {
			return Price{}, err
		}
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
