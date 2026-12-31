package money

import (
	"fmt"
	"strings"
)

// Currency describes an ISO-4217 currency and its minor-unit decimal places (0, 2, or 3).
type Currency struct {
	Code     string
	Decimals int
}

// NewCurrency validates and constructs a Currency.
func NewCurrency(code string, decimals int) (Currency, error) {
	norm, err := normalizeCurrencyCode(code)
	if err != nil {
		return Currency{}, err
	}
	if decimals < 0 || decimals > 3 {
		return Currency{}, fmt.Errorf("%w: decimals must be between 0 and 3, got %d", ErrInvalidCurrency, decimals)
	}
	return Currency{Code: norm, Decimals: decimals}, nil
}

// Validate checks that c has a valid 3-letter ISO-4217 code and 0..3 decimals.
func (c Currency) Validate() error {
	_, err := NewCurrency(c.Code, c.Decimals)
	return err
}

// String returns the ISO-4217 currency code.
func (c Currency) String() string {
	return c.Code
}

// MinorFactor returns 10^Decimals (1, 10, 100, or 1000).
func (c Currency) MinorFactor() int64 {
	factor := int64(1)
	for range c.Decimals {
		factor *= 10
	}
	return factor
}

func normalizeCurrencyCode(code string) (string, error) {
	if len(code) != 3 {
		return "", fmt.Errorf("%w: %q must be a 3-letter ISO-4217 code", ErrInvalidCurrency, code)
	}
	upper := strings.ToUpper(code)
	for i := range len(upper) {
		if upper[i] < 'A' || upper[i] > 'Z' {
			return "", fmt.Errorf("%w: %q must contain only ASCII letters", ErrInvalidCurrency, code)
		}
	}
	return upper, nil
}

// Common ISO-4217 currencies. Stores may also define any valid currency via NewCurrency.
var defaultCurrencies = map[string]Currency{
	// 0-decimal currencies
	"JPY": {Code: "JPY", Decimals: 0},
	"KRW": {Code: "KRW", Decimals: 0},
	"VND": {Code: "VND", Decimals: 0},

	// 2-decimal currencies
	"AED": {Code: "AED", Decimals: 2},
	"AUD": {Code: "AUD", Decimals: 2},
	"CAD": {Code: "CAD", Decimals: 2},
	"CHF": {Code: "CHF", Decimals: 2},
	"CNY": {Code: "CNY", Decimals: 2},
	"EUR": {Code: "EUR", Decimals: 2},
	"GBP": {Code: "GBP", Decimals: 2},
	"INR": {Code: "INR", Decimals: 2},
	"LKR": {Code: "LKR", Decimals: 2},
	"MYR": {Code: "MYR", Decimals: 2},
	"NZD": {Code: "NZD", Decimals: 2},
	"SAR": {Code: "SAR", Decimals: 2},
	"SGD": {Code: "SGD", Decimals: 2},
	"THB": {Code: "THB", Decimals: 2},
	"USD": {Code: "USD", Decimals: 2},
	"ZAR": {Code: "ZAR", Decimals: 2},

	// 3-decimal currencies
	"BHD": {Code: "BHD", Decimals: 3},
	"JOD": {Code: "JOD", Decimals: 3},
	"KWD": {Code: "KWD", Decimals: 3},
	"OMR": {Code: "OMR", Decimals: 3},
	"TND": {Code: "TND", Decimals: 3},
}

// LookupCurrency looks up a built-in ISO-4217 currency by code (case-insensitive).
func LookupCurrency(code string) (Currency, bool) {
	c, ok := defaultCurrencies[strings.ToUpper(code)]
	return c, ok
}

// MustCurrency returns the built-in Currency for code or panics if unknown.
func MustCurrency(code string) Currency {
	c, ok := LookupCurrency(code)
	if !ok {
		panic(fmt.Sprintf("money: unknown currency %q", code))
	}
	return c
}
