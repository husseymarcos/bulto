package catalog

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

var ErrInvalidPhone = errors.New("catalog: invalid WhatsApp phone number")

// Order is what the buyer sends to their rep. Reference, when set, lets the
// rep match the message to the logged quote request.
type Order struct {
	Quote     *Quote
	BuyerName string
	BuyerNote string
	Reference string
}

// WhatsAppMessage renders the order as a structured Spanish summary using
// WhatsApp's *bold* markup.
func (o Order) WhatsAppMessage() (string, error) {
	total, err := o.Quote.Total()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("*Nuevo pedido*")
	if name := strings.TrimSpace(o.BuyerName); name != "" {
		fmt.Fprintf(&b, " de %s", name)
	}
	b.WriteString("\n")
	if ref := strings.TrimSpace(o.Reference); ref != "" {
		fmt.Fprintf(&b, "Ref: %s\n", ref)
	}
	for i, l := range o.Quote.Lines {
		sub, err := l.Subtotal()
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "\n%d. *%s* · %s\n", i+1, l.SKU, l.ProductName)
		fmt.Fprintf(&b, "   %d × %s = %d u.\n", l.Packs, l.Tier.Label, l.Units())
		if l.Price.Hidden {
			b.WriteString("   Precio: a cotizar\n")
		} else {
			fmt.Fprintf(&b, "   %s c/u · Subtotal: %s\n", l.Price, sub)
		}
	}
	fmt.Fprintf(&b, "\nTotal unidades: %d\n", o.Quote.TotalUnits())
	fmt.Fprintf(&b, "*Total: %s*\n", total)
	if note := strings.TrimSpace(o.BuyerNote); note != "" {
		fmt.Fprintf(&b, "\nNota: %s\n", note)
	}
	return b.String(), nil
}

// WhatsAppURL builds https://wa.me/<digits>?text=<escaped>. Spaces are encoded
// as %20 because wa.me does not decode "+" as a space.
func WhatsAppURL(phone, text string) (string, error) {
	var digits strings.Builder
	for _, r := range phone {
		switch {
		case r >= '0' && r <= '9':
			digits.WriteRune(r)
		case strings.ContainsRune("+ -().", r):
		default:
			return "", fmt.Errorf("%w: %q", ErrInvalidPhone, phone)
		}
	}
	d := digits.String()
	if len(d) < 8 || len(d) > 15 {
		return "", fmt.Errorf("%w: %q", ErrInvalidPhone, phone)
	}
	u := "https://wa.me/" + d
	if text != "" {
		u += "?text=" + strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
	}
	return u, nil
}
