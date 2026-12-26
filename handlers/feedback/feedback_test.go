package feedback

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNormalizePathUTF8Truncation(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		wantLen int
	}{
		{"ascii over 255", "/" + strings.Repeat("a", 260), 255},
		{"2-byte rune straddling 255", "/" + strings.Repeat("a", 253) + "é", 254},
		{"3-byte rune straddling 255", "/" + strings.Repeat("a", 252) + "€", 253},
		{"4-byte rune straddling 255", "/" + strings.Repeat("a", 252) + "🚀", 253},
		{"2-byte rune ending exactly at 255", "/" + strings.Repeat("a", 252) + "é", 255},
		{"rune starting at 255", "/" + strings.Repeat("a", 254) + "é", 255},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := normalizePath(tt.raw)
			if !utf8.ValidString(got) {
				t.Fatalf("normalizePath produced invalid UTF-8: %q", got)
			}
			if len(got) != tt.wantLen {
				t.Fatalf("len(normalizePath) = %d, want %d", len(got), tt.wantLen)
			}
		})
	}
}
