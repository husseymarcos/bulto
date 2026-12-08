package catalog

import "fmt"

// Line is one product/tier entry in a buyer's quote cart.
type Line struct {
	SKU         string
	ProductName string
	Tier        Tier
	Packs       int64
	Price       Price
}

func (l Line) Units() int64 { return l.Packs * l.Tier.UnitsPerPack }

// Subtotal is unit price × total units; hidden prices yield a hidden subtotal.
func (l Line) Subtotal() (Price, error) {
	if l.Price.Hidden {
		return l.Price, nil
	}
	cents, err := mulCents(l.Price.UnitPrice.Cents, l.Units())
	if err != nil {
		return Price{}, fmt.Errorf("%s: %w", l.SKU, err)
	}
	return Price{UnitPrice: Money{Cents: cents, Currency: l.Price.UnitPrice.Currency}}, nil
}

// Quote is a buyer's cart priced against a single price list.
type Quote struct {
	PriceList PriceList
	Lines     []Line
}

func NewQuote(pl PriceList) (*Quote, error) {
	if _, err := ParseCurrency(string(pl.Currency)); err != nil {
		return nil, err
	}
	return &Quote{PriceList: pl}, nil
}

// Add prices a line from the quote's price list after enforcing the tier's MOQ.
func (q *Quote) Add(sku, name string, tier Tier, packs int64) (Line, error) {
	if err := tier.CheckPacks(packs); err != nil {
		return Line{}, fmt.Errorf("%s: %w", sku, err)
	}
	if _, err := mulCents(packs, tier.UnitsPerPack); err != nil {
		return Line{}, fmt.Errorf("%s: %w", sku, err)
	}
	price, err := q.PriceList.Lookup(tier.ID)
	if err != nil {
		return Line{}, fmt.Errorf("%s: %w", sku, err)
	}
	line := Line{SKU: sku, ProductName: name, Tier: tier, Packs: packs, Price: price}
	if _, err := line.Subtotal(); err != nil {
		return Line{}, err
	}
	q.Lines = append(q.Lines, line)
	return line, nil
}

func (q *Quote) TotalUnits() int64 {
	var n int64
	for _, l := range q.Lines {
		n += l.Units()
	}
	return n
}

// Total sums line subtotals. It is hidden when the price list hides prices.
func (q *Quote) Total() (Price, error) {
	cur := q.PriceList.Currency
	if !q.PriceList.ShowPrices {
		return Price{Hidden: true, UnitPrice: Money{Currency: cur}}, nil
	}
	var total int64
	for _, l := range q.Lines {
		sub, err := l.Subtotal()
		if err != nil {
			return Price{}, err
		}
		if sub.Hidden || sub.UnitPrice.Currency != cur {
			return Price{}, fmt.Errorf("%s: %w", l.SKU, ErrCurrencyMismatch)
		}
		if total, err = addCents(total, sub.UnitPrice.Cents); err != nil {
			return Price{}, err
		}
	}
	return Price{UnitPrice: Money{Cents: total, Currency: cur}}, nil
}
