package catalog

import (
	"errors"
	"math"
	"testing"
)

func TestPriceListLookup(t *testing.T) {
	mayorista := PriceList{Name: "Mayorista", Currency: USD, ShowPrices: true, Prices: perUnit(map[int64]int64{1: 250, 2: 199, 3: 150})}
	sinPrecios := PriceList{Name: "Sin precios", Currency: ARS, ShowPrices: false, Prices: perUnit(map[int64]int64{1: 250})}
	tests := []struct {
		name       string
		pl         PriceList
		tierID     int64
		wantHidden bool
		wantCents  int64
		wantStr    string
		wantErr    error
	}{
		{"unit price", mayorista, 1, false, 250, "US$ 2,50", nil},
		{"carton cheaper per unit", mayorista, 3, false, 150, "US$ 1,50", nil},
		{"missing tier", mayorista, 9, false, 0, "", ErrNoPrice},
		{"hidden even with item", sinPrecios, 1, true, 0, "A cotizar", nil},
		{"hidden for unpriced tier", sinPrecios, 9, true, 0, "A cotizar", nil},
		{"bad currency", PriceList{Currency: "EUR", ShowPrices: true}, 1, false, 0, "", ErrUnknownCurrency},
		{"negative price", PriceList{Currency: USD, ShowPrices: true, Prices: perUnit(map[int64]int64{1: -1})}, 1, false, 0, "", ErrNoPrice},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.pl.Lookup(tt.tierID)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if got.Hidden != tt.wantHidden || got.UnitPrice.Cents != tt.wantCents || got.String() != tt.wantStr {
				t.Errorf("got %+v (%q)", got, got.String())
			}
		})
	}
}

// Price.String has a fast formatter; it must stay byte-identical to
// Money.String, including the non-USD "$" fallback and MinInt64.
func TestPriceStringMatchesMoney(t *testing.T) {
	moneys := []Money{
		{0, USD}, {5, USD}, {150, USD}, {123456, USD}, {1234567890, ARS},
		{100000, ARS}, {-123456, USD}, {math.MinInt64, ARS}, {math.MaxInt64, USD},
		{99, "EUR"}, {-1, ARS},
	}
	for _, m := range moneys {
		if got, want := (Price{UnitPrice: m}).String(), m.String(); got != want {
			t.Errorf("Price%+v.String() = %q, Money.String() = %q", m, got, want)
		}
	}
	if got := (Price{Hidden: true, UnitPrice: Money{150, USD}}).String(); got != "A cotizar" {
		t.Errorf("hidden Price.String() = %q, want %q", got, "A cotizar")
	}
}

// Lookup's currency fast path must preserve ParseCurrency's acceptance
// of lowercase/padded currencies and rejection of unknown ones.
func TestPriceListLookupCurrencyForms(t *testing.T) {
	for _, cur := range []Currency{"usd", " ars ", USD, ARS} {
		pl := PriceList{Currency: cur, ShowPrices: true, Prices: perUnit(map[int64]int64{1: 100})}
		if _, err := pl.Lookup(1); err != nil {
			t.Errorf("Lookup with currency %q: %v", cur, err)
		}
		if _, err := NewQuote(pl); err != nil {
			t.Errorf("NewQuote with currency %q: %v", cur, err)
		}
	}
	pl := PriceList{Currency: "BRL", ShowPrices: true, Prices: perUnit(map[int64]int64{1: 100})}
	if _, err := pl.Lookup(1); !errors.Is(err, ErrUnknownCurrency) {
		t.Errorf("Lookup with BRL err = %v, want ErrUnknownCurrency", err)
	}
}
