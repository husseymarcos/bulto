package feature_test

import (
	"testing"

	"app/tests"
)

func TestTheWelcomePageRenders(t *testing.T) {
	t.Setenv("CONTACT_WHATSAPP", "")
	client := tests.New(t)

	client.Get("/").AssertOK().AssertInertia("Welcome").AssertProp("contact_url", nil)
}

func TestTheWelcomePageLinksToTheContactNumber(t *testing.T) {
	client := tests.New(t)

	t.Setenv("CONTACT_WHATSAPP", "+54 9 11 5555-0000")
	client.Get("/").AssertProp("contact_url", "https://wa.me/5491155550000?text=Hola%2C%20quiero%20saber%20m%C3%A1s%20de%20Bulto.")

	t.Setenv("CONTACT_WHATSAPP", "pendiente")
	client.Get("/").AssertOK().AssertProp("contact_url", nil)
}

func TestTheSampleCatalogNeedsNoAccount(t *testing.T) {
	tests.New(t).Get("/demo").AssertOK().AssertInertia("Demo")
}
