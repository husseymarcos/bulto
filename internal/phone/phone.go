// Package phone is the one place that decides what a typed phone number
// means. Every stored number — rep, workspace, buyer — goes through Parse
// (or ParseAR for the workspace default), so a number saved anywhere can
// always build a wa.me link, and an Argentine number typed nationally
// ("11 5555-0142") is upgraded to the 549 international mobile form
// WhatsApp expects instead of being stored as typed.
package phone

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

var ErrInvalidPhone = errors.New("phone: invalid WhatsApp phone number")

// Phone is a validated WhatsApp number in canonical digits-only form:
// country code plus subscriber number, no formatting (5491155550142).
type Phone struct {
	digits string
}

// Parse validates a number typed in any common format and returns its
// canonical form. Formatting characters (spaces, "+", "-", "(", ")",
// ".") are stripped; anything else is rejected. Argentine numbers typed
// without the full international mobile format — national ("11 5555-0142"),
// trunk-prefixed ("011 5555 0142"), or international without the mobile 9
// ("+54 11 5555-0142") — are upgraded to 549 + ten national digits. Any
// other number must already carry its country code and passes through
// stripped of formatting. The result always has 8 to 15 digits.
func Parse(raw string) (Phone, error) {
	digits, err := phoneDigits(raw)
	if err != nil {
		return Phone{}, err
	}
	if national, ok := arNational(digits); ok {
		return Phone{digits: "549" + national}, nil
	}
	if len(digits) < 8 || len(digits) > 15 {
		return Phone{}, fmt.Errorf("%w: %q", ErrInvalidPhone, raw)
	}
	return Phone{digits: digits}, nil
}

// ParseAR is Parse restricted to Argentine numbers: a foreign number is
// an error rather than a pass-through. The workspace default uses it —
// onboarding presents a +54 number with a national-format hint, so a
// non-AR workspace number is rejected there even though reps and buyers
// may save foreign numbers. That asymmetry is deliberate: the workspace
// field is AR-only by UI contract, the others are not.
func ParseAR(raw string) (Phone, error) {
	digits, err := phoneDigits(raw)
	if err != nil {
		return Phone{}, err
	}
	national, ok := arNational(digits)
	if !ok {
		return Phone{}, fmt.Errorf("%w: %q", ErrInvalidPhone, raw)
	}
	return Phone{digits: "549" + national}, nil
}

// Digits returns the canonical digits-only form (5491155550142).
func (p Phone) Digits() string { return p.digits }

// String returns the canonical digits, like Digits.
func (p Phone) String() string { return p.digits }

// IsAR reports whether the number is an Argentine mobile in canonical
// 549 form.
func (p Phone) IsAR() bool {
	return strings.HasPrefix(p.digits, "549") && len(p.digits) == 13
}

// National returns the ten-digit Argentine national number behind a
// canonical AR number, or the canonical digits for a foreign number.
func (p Phone) National() string {
	if p.IsAR() {
		return p.digits[len("549"):]
	}
	return p.digits
}

// Local returns the form a user types nationally: the formatted AR
// national number ("11 5555 0142") for AR numbers, the canonical digits
// for foreign numbers.
func (p Phone) Local() string {
	if p.IsAR() {
		return formatNational(p.National())
	}
	return p.digits
}

// Display returns a human-readable international form: "+54 9 11 5555 0142"
// for AR numbers, "+" plus the canonical digits otherwise.
func (p Phone) Display() string {
	if p.digits == "" {
		return ""
	}
	if p.IsAR() {
		return "+54 9 " + formatNational(p.National())
	}
	return "+" + p.digits
}

// WhatsAppURL builds https://wa.me/<digits>?text=<escaped> for an
// already-validated number. Spaces are encoded as %20 because wa.me
// does not decode "+" as a space.
func (p Phone) WhatsAppURL(text string) string {
	if p.digits == "" {
		return ""
	}
	u := "https://wa.me/" + p.digits
	if text != "" {
		u += "?text=" + strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
	}
	return u
}

// WhatsAppURL parses raw (any format Parse accepts) and builds its
// wa.me URL with an optional prefilled text.
func WhatsAppURL(raw, text string) (string, error) {
	p, err := Parse(raw)
	if err != nil {
		return "", err
	}
	return p.WhatsAppURL(text), nil
}

// NormalizePhone returns the canonical digits-only form of raw. It is
// Parse for callers that only need the stored digits.
func NormalizePhone(raw string) (string, error) {
	p, err := Parse(raw)
	if err != nil {
		return "", err
	}
	return p.Digits(), nil
}

// NormalizeARPhone returns the canonical digits of an AR-only parse.
// It is ParseAR for callers that only need the stored digits.
func NormalizeARPhone(raw string) (string, error) {
	p, err := ParseAR(raw)
	if err != nil {
		return "", err
	}
	return p.Digits(), nil
}

// DisplayAndURL renders a possibly-legacy stored value for display:
// values Parse accepts get the canonical display form and wa.me link;
// anything else falls back to its digits (and the raw text as the
// display), so a pre-normalization row still links somewhere sensible
// instead of disappearing from the UI.
func DisplayAndURL(raw string) (display, link string) {
	if p, err := Parse(raw); err == nil {
		return p.Display(), p.WhatsAppURL("")
	}
	digits := digitsOnly(raw)
	if digits == "" {
		return raw, ""
	}
	return raw, "https://wa.me/" + digits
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

func digitsOnly(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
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

// formatNational groups a ten-digit AR national number for display:
// "11 5555 0142" for the 2-digit Buenos Aires area code, "221 555 1234"
// for the common 3-digit provincial area codes. Other area-code lengths
// keep every digit, just grouped 3-3-4.
func formatNational(national string) string {
	if len(national) != 10 {
		return national
	}
	if strings.HasPrefix(national, "11") {
		return national[:2] + " " + national[2:6] + " " + national[6:]
	}
	return national[:3] + " " + national[3:6] + " " + national[6:]
}
