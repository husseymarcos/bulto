package welcome

import (
	"log/slog"
	"os"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/phone"
	"app/referral"
)

func Show(r *web.Request) *web.Response {
	referral.Remember(r)
	return inertia.Render("Welcome", inertia.Props{"contact_url": contactURL()})
}

// contactURL opens a WhatsApp chat with whoever answers for Bulto. It is nil,
// and the landing hides its contact links, until CONTACT_WHATSAPP is set.
func contactURL() *string {
	number := strings.TrimSpace(os.Getenv("CONTACT_WHATSAPP"))
	if number == "" {
		return nil
	}
	url, err := phone.WhatsAppURL(number, "Hola, quiero saber más de Bulto.")
	if err != nil {
		slog.Warn("CONTACT_WHATSAPP is not a phone number", "err", err)
		return nil
	}
	return &url
}
