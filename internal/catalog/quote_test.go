package catalog

import (
	"errors"
	"math"
	"testing"
)

type addReq struct {
	tier  Tier
	packs int64
}

func TestQuoteTotals(t *testing.T) {
	prices := map[int64]int64{1: 250, 2: 199, 3: 150}
	tests := []struct {
		name       string
		pl         PriceList
		adds       []addReq
		wantUnits  int64
		wantTotal  string
		wantHidden bool
		wantErr    error
	}{
		{
			name:      "usd mixed tiers",
			pl:        PriceList{Currency: USD, ShowPrices: true, Prices: perUnit(prices)},
			adds:      []addReq{{unidad, 6}, {caja, 2}, {bulto, 2}},
			wantUnits: 6 + 24 + 96,
			wantTotal: "US$ 206,76", // 6*2.50 + 24*1.99 + 96*1.50 = 15 + 47.76 + 144
		},
		{
			name:      "ars large amounts",
			pl:        PriceList{Currency: ARS, ShowPrices: true, Prices: perUnit(map[int64]int64{3: 1234500})},
			adds:      []addReq{{bulto, 10}},
			wantUnits: 480,
			wantTotal: "$ 5.925.600,00",
		},
		{
			name:       "hidden price list",
			pl:         PriceList{Currency: ARS, ShowPrices: false},
			adds:       []addReq{{caja, 3}},
			wantUnits:  36,
			wantTotal:  "A cotizar",
			wantHidden: true,
		},
		{
			name:      "empty cart",
			pl:        PriceList{Currency: USD, ShowPrices: true},
			wantTotal: "US$ 0,00",
		},
		{
			name:    "moq enforced on add",
			pl:      PriceList{Currency: USD, ShowPrices: true, Prices: perUnit(prices)},
			adds:    []addReq{{bulto, 1}},
			wantErr: ErrBelowMOQ,
		},
		{
			name:    "unpriced tier",
			pl:      PriceList{Currency: USD, ShowPrices: true, Prices: perUnit(map[int64]int64{})},
			adds:    []addReq{{caja, 1}},
			wantErr: ErrNoPrice,
		},
		{
			name:    "overflow rejected",
			pl:      PriceList{Currency: USD, ShowPrices: true, Prices: perUnit(map[int64]int64{2: math.MaxInt64 / 2})},
			adds:    []addReq{{caja, 1}},
			wantErr: ErrOverflow,
		},
		{
			name:    "packs overflow rejected before lookup",
			pl:      PriceList{Currency: USD, ShowPrices: true, Prices: perUnit(map[int64]int64{})},
			adds:    []addReq{{bulto, math.MaxInt64 / 2}},
			wantErr: ErrOverflow,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q, err := NewQuote(tt.pl)
			if err != nil {
				t.Fatal(err)
			}
			for _, a := range tt.adds {
				if _, err = q.Add("SKU", "Producto", a.tier, a.packs); err != nil {
					break
				}
			}
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			total, err := q.Total()
			if err != nil {
				t.Fatal(err)
			}
			if q.TotalUnits() != tt.wantUnits || total.String() != tt.wantTotal || total.Hidden != tt.wantHidden {
				t.Errorf("units=%d total=%q hidden=%v", q.TotalUnits(), total, total.Hidden)
			}
		})
	}
}

func TestQuoteTotalOverflow(t *testing.T) {
	pl := PriceList{Currency: USD, ShowPrices: true, Prices: perUnit(map[int64]int64{1: math.MaxInt64 / 6})}
	q, _ := NewQuote(pl)
	for range 2 {
		if _, err := q.Add("A", "A", unidad, 6); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := q.Total(); !errors.Is(err, ErrOverflow) {
		t.Errorf("err = %v, want ErrOverflow", err)
	}
}

func TestNewQuoteRejectsUnknownCurrency(t *testing.T) {
	if _, err := NewQuote(PriceList{Currency: "BRL"}); !errors.Is(err, ErrUnknownCurrency) {
		t.Errorf("err = %v", err)
	}
}
