package phone

import (
	"errors"
	"net/url"
	"testing"
)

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

func TestParseDigits(t *testing.T) {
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
			parsed, err := Parse(tt.phone)
			got := parsed.Digits()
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

func TestParseARDigits(t *testing.T) {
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
			parsed, err := ParseAR(tt.phone)
			got := parsed.Digits()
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

func TestParseForms(t *testing.T) {
	ar, err := Parse("11 5555-0142")
	if err != nil {
		t.Fatal(err)
	}
	if ar.Digits() != "5491155550142" || !ar.IsAR() {
		t.Fatalf("ar = %+v digits %q", ar, ar.Digits())
	}
	if ar.National() != "1155550142" {
		t.Errorf("National = %q, want 1155550142", ar.National())
	}
	if ar.Local() != "11 5555 0142" {
		t.Errorf("Local = %q, want %q", ar.Local(), "11 5555 0142")
	}
	if ar.Display() != "+54 9 11 5555 0142" {
		t.Errorf("Display = %q, want %q", ar.Display(), "+54 9 11 5555 0142")
	}
	if got := ar.WhatsAppURL("Hola mundo"); got != "https://wa.me/5491155550142?text=Hola%20mundo" {
		t.Errorf("WhatsAppURL = %q", got)
	}

	prov, err := Parse("221 555 1234")
	if err != nil {
		t.Fatal(err)
	}
	if prov.Local() != "221 555 1234" || prov.Display() != "+54 9 221 555 1234" {
		t.Errorf("provincial Local/Display = %q / %q", prov.Local(), prov.Display())
	}

	for raw, want := range map[string]string{
		"351 456 7890": "351 456 7890",
		"2966 12 3456": "2966 12 3456",
		"2954 41 2345": "2954 41 2345",
		"3838 45 6789": "3838 45 6789",
		"383 345 6789": "383 345 6789",
		"223 456 7890": "223 456 7890",
	} {
		got, err := Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got.Local() != want {
			t.Errorf("Parse(%q).Local() = %q, want %q", raw, got.Local(), want)
		}
	}

	foreign, err := Parse("+1 (555) 123-4567")
	if err != nil {
		t.Fatal(err)
	}
	if foreign.IsAR() || foreign.National() != "15551234567" || foreign.Local() != "15551234567" {
		t.Fatalf("foreign = digits %q national %q local %q", foreign.Digits(), foreign.National(), foreign.Local())
	}
	if foreign.Display() != "+15551234567" {
		t.Errorf("foreign Display = %q", foreign.Display())
	}

	if _, err := ParseAR("+1 555 123 4567"); !errors.Is(err, ErrInvalidPhone) {
		t.Errorf("ParseAR foreign err = %v, want ErrInvalidPhone", err)
	}
	if p, err := ParseAR("011 5555 0142"); err != nil || p.Digits() != "5491155550142" {
		t.Errorf("ParseAR trunk = %+v, %v", p, err)
	}
}

func TestDisplayAndURL(t *testing.T) {
	tests := []struct {
		name        string
		raw         string
		wantDisplay string
		wantURL     string
	}{
		{"canonical", "5491155550142", "+54 9 11 5555 0142", "https://wa.me/5491155550142"},
		{"legacy formatted ar", "11 5555-0142", "+54 9 11 5555 0142", "https://wa.me/5491155550142"},
		{"legacy foreign formatted", "+1 (555) 123-4567", "+15551234567", "https://wa.me/15551234567"},
		{"unparseable falls back to digits", "llamar al 123", "llamar al 123", "https://wa.me/123"},
		{"no digits", "sin numero", "sin numero", ""},
		{"empty", "", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			display, link := DisplayAndURL(tt.raw)
			if display != tt.wantDisplay || link != tt.wantURL {
				t.Fatalf("DisplayAndURL(%q) = %q, %q; want %q, %q", tt.raw, display, link, tt.wantDisplay, tt.wantURL)
			}
		})
	}
}
