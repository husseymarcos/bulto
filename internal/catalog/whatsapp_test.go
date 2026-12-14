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
		{"ar national upgraded", "11 5555-0142", "", "https://wa.me/5491155550142", false},
		{"ar trunk upgraded", "011 5555 0142", "", "https://wa.me/5491155550142", false},
		{"ar without mobile 9 upgraded", "+54 11 5555-0142", "", "https://wa.me/5491155550142", false},
		{"parentheses and dots", "+54 (9) 11.5555.0142", "", "https://wa.me/5491155550142", false},
		{"foreign number", "+1 (555) 123-4567", "", "https://wa.me/15551234567", false},
		{"spaces as %20", "5491112345678", "Hola mundo", "https://wa.me/5491112345678?text=Hola%20mundo", false},
		{"reserved chars escaped", "5491112345678", "a&b=c?d#e+f", "https://wa.me/5491112345678?text=a%26b%3Dc%3Fd%23e%2Bf", false},
		{"newlines and accents", "5491112345678", "*Café*\nÑ", "https://wa.me/5491112345678?text=%2ACaf%C3%A9%2A%0A%C3%91", false},
		{"letters rejected", "54911abc5678", "", "", true},
		{"extension letters rejected", "11 5555-0142 int 9", "", "", true},
		{"seven digits rejected", "1234567", "", "", true},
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

func TestNormalizePhone(t *testing.T) {
	tests := []struct {
		name    string
		phone   string
		want    string
		wantErr bool
	}{
		{"ar national", "11 5555-0142", "5491155550142", false},
		{"ar national other area code", "221 555 1234", "5492215551234", false},
		{"ar trunk", "011 5555 0142", "5491155550142", false},
		{"ar international without 9", "+54 11 5555-0142", "5491155550142", false},
		{"ar international mobile", "+54 9 11 5555-0142", "5491155550142", false},
		{"ar already canonical", "5491155550142", "5491155550142", false},
		{"ar parentheses and dots", "+54 (9) 11.5555.0142", "5491155550142", false},
		{"us number", "+1 555 123 4567", "15551234567", false},
		{"uk number", "+44 20 7946 0958", "442079460958", false},
		{"spanish number", "+34 912 345 678", "34912345678", false},
		{"eight digits minimum", "12345678", "12345678", false},
		{"fifteen digits maximum", "123456789012345", "123456789012345", false},
		{"empty", "", "", true},
		{"blank", "   ", "", true},
		{"seven digits", "1234567", "", true},
		{"sixteen digits", "1234567890123456", "", true},
		{"letters", "11-5555-0142 int 9", "", true},
		{"symbols", "+54 9 11 5555-0142#", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NormalizePhone(tt.phone)
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidPhone) {
					t.Errorf("err = %v, want ErrInvalidPhone", err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("got %q, %v; want %q", got, err, tt.want)
			}
			// A normalized number must always satisfy WhatsAppURL, so a
			// saved number can never be skipped at quote time.
			if _, err := WhatsAppURL(got, ""); err != nil {
				t.Errorf("normalized %q does not build a WhatsAppURL: %v", got, err)
			}
		})
	}
}

func TestNormalizeARPhone(t *testing.T) {
	tests := []struct {
		name    string
		phone   string
		want    string
		wantErr bool
	}{
		{"ar national", "11 5555-0142", "5491155550142", false},
		{"ar national other area code", "221 555 1234", "5492215551234", false},
		{"ar trunk", "011 5555 0142", "5491155550142", false},
		{"ar international without 9", "+54 11 5555-0142", "5491155550142", false},
		{"ar international mobile", "+54 9 11 5555-0142", "5491155550142", false},
		{"ar already canonical", "5491155550142", "5491155550142", false},
		{"us number rejected", "+1 555 123 4567", "", true},
		{"eight digits rejected", "12345678", "", true},
		{"nine digits rejected", "11 5555-014", "", true},
		{"trunk with short subscriber", "011 5555-014", "", true},
		{"empty", "", "", true},
		{"letters", "llamame al 1155550142", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NormalizeARPhone(tt.phone)
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidPhone) {
					t.Errorf("err = %v, want ErrInvalidPhone", err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("got %q, %v; want %q", got, err, tt.want)
			}
			if _, err := WhatsAppURL(got, ""); err != nil {
				t.Errorf("normalized %q does not build a WhatsAppURL: %v", got, err)
			}
		})
	}
}
