// Package catalog holds Bulto's pure wholesale pricing rules: packaging tiers,
// MOQ snapping, price-list lookup, quote totals, and the WhatsApp order message.
// It has no HTTP or database dependencies and never uses floating-point money.
package catalog

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

type Currency string

const (
	USD Currency = "USD"
	ARS Currency = "ARS"
)

var (
	ErrUnknownCurrency  = errors.New("catalog: unknown currency")
	ErrCurrencyMismatch = errors.New("catalog: currency mismatch")
	ErrOverflow         = errors.New("catalog: amount overflows int64 cents")
)

func ParseCurrency(s string) (Currency, error) {
	switch c := Currency(strings.ToUpper(strings.TrimSpace(s))); c {
	case USD, ARS:
		return c, nil
	}
	return "", fmt.Errorf("%w: %q", ErrUnknownCurrency, s)
}

func (c Currency) symbol() string {
	if c == USD {
		return "US$"
	}
	return "$"
}

// Money is an amount in integer minor units (cents) of an explicit currency.
type Money struct {
	Cents    int64
	Currency Currency
}

// String formats money for Spanish-speaking buyers: "US$ 1.234,56" or "$ 1.234,56".
func (m Money) String() string {
	cents := m.Cents
	sign := ""
	if cents < 0 {
		sign = "-"
	}
	abs := uint64(cents)
	if cents < 0 {
		abs = uint64(-(cents + 1)) + 1
	}
	return fmt.Sprintf("%s%s %s,%02d", sign, m.Currency.symbol(), groupThousands(abs/100), abs%100)
}

func groupThousands(n uint64) string {
	s := strconv.FormatUint(n, 10)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func mulCents(a, b int64) (int64, error) {
	if a == 0 || b == 0 {
		return 0, nil
	}
	if a < 0 || b < 0 || a > math.MaxInt64/b {
		return 0, ErrOverflow
	}
	return a * b, nil
}

func addCents(a, b int64) (int64, error) {
	if b > 0 && a > math.MaxInt64-b {
		return 0, ErrOverflow
	}
	return a + b, nil
}
