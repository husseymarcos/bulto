package catalog

import (
	"errors"
	"testing"
)

func TestPriceListLookup(t *testing.T) {
	mayorista := PriceList{Name: "Mayorista", Currency: USD, ShowPrices: true, UnitCents: map[int64]int64{1: 250, 2: 199, 3: 150}}
	sinPrecios := PriceList{Name: "Sin precios", Currency: ARS, ShowPrices: false, UnitCents: map[int64]int64{1: 250}}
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
		{"negative price", PriceList{Currency: USD, ShowPrices: true, UnitCents: map[int64]int64{1: -1}}, 1, false, 0, "", ErrNoPrice},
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
