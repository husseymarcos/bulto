package catalog

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// ParsePriceText converts a spreadsheet price to integer cents. It accepts
// LATAM ("1.234,56") and US ("1,234.56") grouping, an optional "$" or "US$"
// prefix, and plain integers ("850" means 850.00). A lone separator followed
// by exactly three digits reads as a thousands group ("1.234" is 1234), never
// as three decimal places; money never carries more than two decimal digits.
// Empty text returns present=false.
func ParsePriceText(text string) (cents int64, present bool, err error) {
	s := trimSpaceFast(text)
	if s == "" {
		return 0, false, nil
	}
	if len(s) >= 3 && lowerASCII(s[0]) == 'u' && lowerASCII(s[1]) == 's' && s[2] == '$' {
		s = trimSpaceFast(s[3:])
	} else if s[0] == '$' {
		s = trimSpaceFast(s[1:])
	}
	if s == "" {
		return 0, false, fmt.Errorf("price %q has no amount", text)
	}
	if s[0] == '-' {
		return 0, false, fmt.Errorf("price %q must not be negative", text)
	}
	total, err := priceCents(s)
	if err != nil {
		if errors.Is(err, errPriceOutOfRange) {
			return 0, false, fmt.Errorf("price %q is out of range", text)
		}
		return 0, false, fmt.Errorf("price %q: %w", text, err)
	}
	return total, true, nil
}

// ParsePriceNumber converts a plain decimal such as "12.125", a number that
// was never typed with separators, to integer cents. Halves round up.
func ParsePriceNumber(text string) (int64, error) {
	if strings.HasPrefix(text, "-") {
		return 0, fmt.Errorf("price %q must not be negative", text)
	}
	whole, frac, _ := strings.Cut(text, ".")
	if !allDigits(whole) || (frac != "" && !allDigits(frac)) {
		return 0, fmt.Errorf("price %q: %w", text, errNotNumber)
	}
	padded := frac + "000"
	var acc priceAcc
	acc.addString(whole)
	acc.addString(padded[:2])
	cents, err := acc.result()
	if err == nil && padded[2] >= '5' {
		if cents == math.MaxInt64 {
			err = errPriceOutOfRange
		}
		cents++
	}
	if err != nil {
		return 0, fmt.Errorf("price %q is out of range", text)
	}
	return cents, nil
}

var (
	errNotNumber       = errors.New("not a number")
	errInvalidGrouping = errors.New("invalid grouping")
	errTooManyDecimals = errors.New("more than two decimal digits")
	errPriceOutOfRange = errors.New("price out of range")
)

// priceCents validates s (prefix already stripped) and returns integer
// cents, accumulating digits without allocating. Validation order and inner
// error texts match the previous split-then-parse implementation exactly.
func priceCents(s string) (int64, error) {
	// One scan locates both separators; the rightmost one is decimal.
	lastDot, lastComma := -1, -1
	dotCount, commaCount := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '.':
			lastDot = i
			dotCount++
		case ',':
			lastComma = i
			commaCount++
		}
	}
	decimal := byte(0)
	sepCount := 0
	switch {
	case lastDot >= 0 && lastComma >= 0:
		if lastDot > lastComma {
			decimal, sepCount = '.', dotCount
		} else {
			decimal, sepCount = ',', commaCount
		}
	case lastComma >= 0:
		decimal, sepCount = ',', commaCount
	case lastDot >= 0:
		decimal, sepCount = '.', dotCount
	}
	var acc priceAcc
	if decimal == 0 {
		if !allDigits(s) {
			return 0, errNotNumber
		}
		acc.addString(s)
		acc.add('0')
		acc.add('0')
		return acc.result()
	}
	if sepCount > 1 {
		// Repeated decimal separator: every group must be a thousands group.
		if !validGroupsSep(s, decimal) {
			return 0, errInvalidGrouping
		}
		for i := 0; i < len(s); i++ {
			if s[i] != decimal {
				acc.add(s[i])
			}
		}
		acc.add('0')
		acc.add('0')
		return acc.result()
	}
	decimalPos := lastDot
	if decimal == ',' {
		decimalPos = lastComma
	}
	intPart := s[:decimalPos]
	tail := s[decimalPos+1:]
	if intPart == "" || !allDigits(tail) {
		return 0, errNotNumber
	}
	// The other separator, when present, is a thousands separator in the
	// integer part. A lone separator with three trailing digits and a short
	// integer part is a thousands group, not three decimal places. Group
	// validity is recorded during this scan (validGroupsSep semantics for
	// intPart) but only applied after the too-many-decimals check, exactly
	// as before.
	other := otherSep(decimal)
	otherCount := 0
	digitLen := 0
	segLen := 0
	groupingBad := false
	for i := 0; i < len(intPart); i++ {
		c := intPart[i]
		if c == other {
			if otherCount == 0 {
				if segLen == 0 || segLen > 3 {
					groupingBad = true
				}
			} else if segLen != 3 {
				groupingBad = true
			}
			otherCount++
			segLen = 0
			continue
		}
		if c < '0' || c > '9' {
			return 0, errInvalidGrouping
		}
		acc.add(c)
		digitLen++
		segLen++
	}
	if otherCount > 0 && segLen != 3 {
		groupingBad = true
	}
	if digitLen == 0 {
		return 0, errInvalidGrouping
	}
	if otherCount == 0 && len(tail) == 3 && digitLen <= 3 {
		acc.addString(tail)
		acc.add('0')
		acc.add('0')
		return acc.result()
	}
	if len(tail) > 2 {
		return 0, errTooManyDecimals
	}
	if groupingBad {
		return 0, errInvalidGrouping
	}
	acc.addString(tail)
	if len(tail) == 1 {
		acc.add('0')
	}
	return acc.result()
}

type priceAcc struct {
	v        int64
	overflow bool
}

func (a *priceAcc) add(c byte) {
	if a.overflow {
		return
	}
	d := int64(c - '0')
	if a.v > (math.MaxInt64-d)/10 {
		a.overflow = true
		return
	}
	a.v = a.v*10 + d
}

func (a *priceAcc) addString(s string) {
	for i := 0; i < len(s); i++ {
		a.add(s[i])
	}
}

func (a *priceAcc) result() (int64, error) {
	if a.overflow {
		return 0, errPriceOutOfRange
	}
	return a.v, nil
}

func otherSep(decimal byte) byte {
	if decimal == '.' {
		return ','
	}
	return '.'
}

func validGroupsSep(s string, sep byte) bool {
	groups := 0
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == sep {
			seg := s[start:i]
			groups++
			if !allDigits(seg) {
				return false
			}
			if groups == 1 {
				if len(seg) > 3 {
					return false
				}
			} else if len(seg) != 3 {
				return false
			}
			start = i + 1
		}
	}
	return groups > 1
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

// trimSpaceFast is strings.TrimSpace with an identity fast path: when both
// ends are ASCII graphic bytes, no Unicode space can be trimmed.
func trimSpaceFast(s string) string {
	if s == "" {
		return s
	}
	if b0, b1 := s[0], s[len(s)-1]; b0 > ' ' && b0 < 0x7f && b1 > ' ' && b1 < 0x7f {
		return s
	}
	return strings.TrimSpace(s)
}

func lowerASCII(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}
