package catalog

import (
	"strings"
	"testing"
)

func TestClosedPackPriceIsChargedAsIs(t *testing.T) {
	unit, closed := ClosedPack(100000, 60)
	if unit != 1667 || closed == nil || *closed != 100000 {
		t.Fatalf("ClosedPack = %d, %v; want a rounded unit price beside the closed one", unit, closed)
	}
	if unit, closed := ClosedPack(2000, 1); unit != 2000 || closed != nil {
		t.Fatalf("ClosedPack of one unit = %d, %v; want a plain unit price", unit, closed)
	}

	tier := bulto
	quote, err := NewQuote(PriceList{
		Currency: USD, ShowPrices: true,
		UnitCents: map[int64]int64{tier.ID: 2083}, PackCents: map[int64]int64{tier.ID: 100000},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := quote.Add("FOC-1", "Foco", tier, 3); err != nil {
		t.Fatal(err)
	}
	total, err := quote.Total()
	if err != nil || total.String() != "US$ 3.000,00" {
		t.Fatalf("total = %v, %v; want three packs at US$ 1.000,00", total, err)
	}
	message, err := Order{Quote: quote}.WhatsAppMessage()
	if err != nil {
		t.Fatal(err)
	}
	if want := "US$ 1.000,00 por pack · Subtotal: US$ 3.000,00"; !strings.Contains(message, want) {
		t.Fatalf("message lacks %q:\n%s", want, message)
	}
}
