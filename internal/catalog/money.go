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

func (c Currency) validate() error {
	if c == USD || c == ARS {
		return nil
	}
	_, err := ParseCurrency(string(c))
	return err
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

// String formats money for Spanish-speaking buyers: "US$ 1.234,56" or "$ 1.234,56",
// using a stack buffer to avoid fmt.Sprintf allocations on per-line formatting.
func (m Money) String() string {
	cents := m.Cents
	abs := uint64(cents)
	if cents < 0 {
		abs = uint64(-(cents + 1)) + 1
	}
	var buf [48]byte
	b := buf[:0]
	if cents < 0 {
		b = append(b, '-')
	}
	b = append(b, m.Currency.symbol()...)
	b = append(b, ' ')
	var tmp [20]byte
	digits := strconv.AppendUint(tmp[:0], abs/100, 10)
	for i, c := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b = append(b, '.')
		}
		b = append(b, c)
	}
	frac := abs % 100
	b = append(b, ',', byte('0'+frac/10), byte('0'+frac%10))
	return string(b)
}

func addCents(a, b int64) (int64, error) {
	if b > 0 && a > math.MaxInt64-b {
		return 0, ErrOverflow
	}
	return a + b, nil
}
