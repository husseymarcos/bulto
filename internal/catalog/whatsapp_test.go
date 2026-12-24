package catalog

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func TestWhatsAppMessage(t *testing.T) {
	priced := PriceList{Currency: USD, ShowPrices: true, Prices: perUnit(map[int64]int64{2: 199, 3: 150})}
	hidden := PriceList{Currency: ARS, ShowPrices: false}
	tests := []struct {
		name  string
		pl    PriceList
		buyer string
		note  string
		ref   string
		want  string
	}{
		{
			name:  "priced with buyer and note",
			pl:    priced,
			buyer: "Ferretería El Tornillo",
			note:  "Entregar el martes",
			want: `*Nuevo pedido* de Ferretería El Tornillo

1. *LED-9W* · Lámpara LED 9W
   2 × Caja x12 = 24 u.
   US$ 1,99 c/u · Subtotal: US$ 47,76

2. *TOR-6* · Tornillo 6mm
   2 × Bulto x48 = 96 u.
   US$ 1,50 c/u · Subtotal: US$ 144,00

Total unidades: 120
*Total: US$ 191,76*

Nota: Entregar el martes
`,
		},
		{
			name:  "reference line after the header",
			pl:    priced,
			buyer: "Ana",
			ref:   " Pedido #42 · Catálogo Sur ",
			want: `*Nuevo pedido* de Ana
Ref: Pedido #42 · Catálogo Sur

1. *LED-9W* · Lámpara LED 9W
   2 × Caja x12 = 24 u.
   US$ 1,99 c/u · Subtotal: US$ 47,76

2. *TOR-6* · Tornillo 6mm
   2 × Bulto x48 = 96 u.
   US$ 1,50 c/u · Subtotal: US$ 144,00

Total unidades: 120
*Total: US$ 191,76*
`,
		},
		{
			name: "hidden prices, no buyer or note",
			ref:  "   ",
			pl:   hidden,
			note: "   ",
			want: `*Nuevo pedido*

1. *LED-9W* · Lámpara LED 9W
   2 × Caja x12 = 24 u.
   Precio: a cotizar

2. *TOR-6* · Tornillo 6mm
   2 × Bulto x48 = 96 u.
   Precio: a cotizar

Total unidades: 120
*Total: A cotizar*
`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q, _ := NewQuote(tt.pl)
			if _, err := q.Add("LED-9W", "Lámpara LED 9W", caja, 2); err != nil {
				t.Fatal(err)
			}
			if _, err := q.Add("TOR-6", "Tornillo 6mm", bulto, 2); err != nil {
				t.Fatal(err)
			}
			got, err := Order{Quote: q, BuyerName: tt.buyer, BuyerNote: tt.note, Reference: tt.ref}.WhatsAppMessage()
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("message mismatch\ngot:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

// TestWhatsAppMessageErrors pins the failure behavior the single-pass
// renderer must keep from the old Total()-then-render version: the
// first failing line wins, hidden price lists still surface a priced
// line's overflow, and a failed message is always empty.
func TestWhatsAppMessageErrors(t *testing.T) {
	pricedLine := func(sku string, cents int64, currency Currency) Line {
		return Line{SKU: sku, ProductName: "Producto", Tier: caja, Packs: 1,
			Price: Price{UnitPrice: Money{Cents: cents, Currency: currency}}}
	}
	tests := []struct {
		name    string
		quote   *Quote
		wantErr error
		wantSKU string
	}{
		{
			name: "subtotal overflow",
			quote: &Quote{
				PriceList: PriceList{Currency: USD, ShowPrices: true},
				Lines:     []Line{pricedLine("BIG-1", math.MaxInt64, USD)},
			},
			wantErr: ErrOverflow, wantSKU: "BIG-1",
		},
		{
			name: "currency mismatch",
			quote: &Quote{
				PriceList: PriceList{Currency: USD, ShowPrices: true},
				Lines: []Line{
					pricedLine("OK-1", 100, USD),
					pricedLine("ARS-1", 100, ARS),
				},
			},
			wantErr: ErrCurrencyMismatch, wantSKU: "ARS-1",
		},
		{
			name: "hidden list still reports priced line overflow",
			quote: &Quote{
				PriceList: PriceList{Currency: USD, ShowPrices: false},
				Lines:     []Line{pricedLine("BIG-2", math.MaxInt64, USD)},
			},
			wantErr: ErrOverflow, wantSKU: "BIG-2",
		},
		{
			name: "sum overflow",
			quote: &Quote{
				PriceList: PriceList{Currency: USD, ShowPrices: true},
				Lines: []Line{
					{SKU: "SUM-1", ProductName: "Producto", Tier: Tier{ID: 9, Label: "Unidad", UnitsPerPack: 1, MinPacks: 1}, Packs: 1,
						Price: Price{UnitPrice: Money{Cents: math.MaxInt64/2 + 1, Currency: USD}}},
					{SKU: "SUM-2", ProductName: "Producto", Tier: Tier{ID: 9, Label: "Unidad", UnitsPerPack: 1, MinPacks: 1}, Packs: 1,
						Price: Price{UnitPrice: Money{Cents: math.MaxInt64/2 + 1, Currency: USD}}},
				},
			},
			wantErr: ErrOverflow,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Order{Quote: tt.quote}.WhatsAppMessage()
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if got != "" {
				t.Fatalf("message = %q, want empty on error", got)
			}
			if tt.wantSKU != "" && !strings.Contains(err.Error(), tt.wantSKU) {
				t.Fatalf("err = %v, want it to name line %s", err, tt.wantSKU)
			}
		})
	}
}
