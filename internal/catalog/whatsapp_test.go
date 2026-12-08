package catalog

import (
	"errors"
	"net/url"
	"testing"
)

func TestWhatsAppMessage(t *testing.T) {
	priced := PriceList{Currency: USD, ShowPrices: true, UnitCents: map[int64]int64{2: 199, 3: 150}}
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

func TestWhatsAppURL(t *testing.T) {
	tests := []struct {
		name    string
		phone   string
		text    string
		want    string
		wantErr bool
	}{
		{"formatted ar mobile", "+54 9 11 1234-5678", "", "https://wa.me/5491112345678", false},
		{"spaces as %20", "5491112345678", "Hola mundo", "https://wa.me/5491112345678?text=Hola%20mundo", false},
		{"reserved chars escaped", "5491112345678", "a&b=c?d#e+f", "https://wa.me/5491112345678?text=a%26b%3Dc%3Fd%23e%2Bf", false},
		{"newlines and accents", "5491112345678", "*Café*\nÑ", "https://wa.me/5491112345678?text=%2ACaf%C3%A9%2A%0A%C3%91", false},
		{"letters rejected", "54911abc5678", "", "", true},
		{"too short", "1234", "", "", true},
		{"too long", "1234567890123456", "", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := WhatsAppURL(tt.phone, tt.text)
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidPhone) {
					t.Errorf("err = %v, want ErrInvalidPhone", err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("got %q, %v; want %q", got, err, tt.want)
			}
			u, err := url.Parse(got)
			if err != nil {
				t.Fatal(err)
			}
			if u.Query().Get("text") != tt.text {
				t.Errorf("round-trip text = %q, want %q", u.Query().Get("text"), tt.text)
			}
		})
	}
}
