package catalog

import (
	"errors"
	"math"
	"testing"
)

func TestMoneyString(t *testing.T) {
	tests := []struct {
		name string
		m    Money
		want string
	}{
		{"usd zero", Money{0, USD}, "US$ 0,00"},
		{"usd cents only", Money{5, USD}, "US$ 0,05"},
		{"usd simple", Money{150, USD}, "US$ 1,50"},
		{"usd thousands", Money{123456, USD}, "US$ 1.234,56"},
		{"ars millions", Money{1234567890, ARS}, "$ 12.345.678,90"},
		{"ars exact thousand", Money{100000, ARS}, "$ 1.000,00"},
		{"negative", Money{-123456, USD}, "-US$ 1.234,56"},
		{"min int64", Money{math.MinInt64, ARS}, "-$ 92.233.720.368.547.758,08"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.m.String(); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseCurrency(t *testing.T) {
	tests := []struct {
		in      string
		want    Currency
		wantErr bool
	}{
		{"USD", USD, false},
		{" ars ", ARS, false},
		{"EUR", "", true},
		{"", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseCurrency(tt.in)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Fatalf("ParseCurrency(%q) = %q, %v", tt.in, got, err)
			}
			if tt.wantErr && !errors.Is(err, ErrUnknownCurrency) {
				t.Errorf("err = %v, want ErrUnknownCurrency", err)
			}
		})
	}
}
