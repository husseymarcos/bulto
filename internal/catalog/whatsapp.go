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

// NormalizePhone returns the canonical digits-only form of a WhatsApp
// number typed in any common format: formatting characters (spaces, "+",
// "-", "(", ")", ".") are stripped and anything else is rejected. The
// result always has 8 to 15 digits, so a normalized number always builds
// a wa.me URL.
//
// Argentine numbers typed without the full international mobile format —
// national ("11 5555-0142"), trunk-prefixed ("011 5555 0142"), or
// international without the mobile 9 ("+54 11 5555-0142") — are upgraded
// to the 549 + ten national digits form WhatsApp expects. Any other
// number must already carry its country code and passes through stripped
// of formatting.
func NormalizePhone(raw string) (string, error) {
	digits, err := phoneDigits(raw)
	if err != nil {
		return "", err
	}
	if national, ok := arNational(digits); ok {
		return "549" + national, nil
	}
	if len(digits) < 8 || len(digits) > 15 {
		return "", fmt.Errorf("%w: %q", ErrInvalidPhone, raw)
	}
	return digits, nil
}

// NormalizeARPhone turns an Argentine mobile number as a wholesaler types
// it ("11 5555-0142", "011 5555 0142", "+54 11 ...", "+54 9 11 ...") into
// the international digits WhatsApp links need: 549 and ten national
// digits (5491155550142). Unlike NormalizePhone it accepts only Argentine
// numbers, so a foreign number is an error rather than a pass-through.
func NormalizeARPhone(raw string) (string, error) {
	digits, err := phoneDigits(raw)
	if err != nil {
		return "", err
	}
	national, ok := arNational(digits)
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrInvalidPhone, raw)
	}
	return "549" + national, nil
}

// phoneDigits extracts the digits of a typed phone number. Spaces, "+",
// "-", "(", ")" and "." are formatting and dropped; any other character
// (letters included) makes the number invalid.
func phoneDigits(raw string) (string, error) {
	var digits strings.Builder
	for _, r := range raw {
		switch {
		case r >= '0' && r <= '9':
			digits.WriteRune(r)
		case strings.ContainsRune("+ -().", r):
		default:
			return "", fmt.Errorf("%w: %q", ErrInvalidPhone, raw)
		}
	}
	return digits.String(), nil
}

// arNational extracts the ten-digit Argentine national number (area code
// plus subscriber number) from its written shapes: national, 0-prefixed
// trunk, 54-prefixed international, or 549-prefixed mobile. The boolean
// is false when the digits are none of those forms.
func arNational(digits string) (string, bool) {
	switch {
	case strings.HasPrefix(digits, "549"):
		digits = digits[len("549"):]
	case strings.HasPrefix(digits, "54"):
		digits = digits[len("54"):]
	case strings.HasPrefix(digits, "0"):
		digits = digits[len("0"):]
	}
	if len(digits) == 10 && !strings.HasPrefix(digits, "0") {
		return digits, true
	}
	return "", false
}

// WhatsAppURL builds https://wa.me/<digits>?text=<escaped> for a number in
// any format NormalizePhone accepts. Spaces are encoded as %20 because
// wa.me does not decode "+" as a space.
func WhatsAppURL(phone, text string) (string, error) {
	d, err := NormalizePhone(phone)
	if err != nil {
		return "", err
	}
	u := "https://wa.me/" + d
	if text != "" {
		u += "?text=" + strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
	}
	return u, nil
}
