package catalog

import (
	"strings"
	"testing"
)

func TestClosedPackPriceIsChargedAsIs(t *testing.T) {
	tier := bulto
	quote, err := NewQuote(PriceList{
		Currency: USD, ShowPrices: true,
		Prices: map[int64]TierPrice{tier.ID: PerPack(100000, tier.UnitsPerPack)},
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
