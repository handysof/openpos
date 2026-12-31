package quantity

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/handysof/openpos/internal/money"
)

const (
	// Scale is the fixed-point multiplier for Quantity (thousandths: 1.000 = 1000).
	Scale int64 = 1000
	// Decimals is the number of fractional decimal places represented by Scale.
	Decimals = 3
)

var (
	ErrInvalidQuantity = errors.New("quantity: invalid quantity")
	ErrOverflow        = errors.New("quantity: integer overflow")
)

// Quantity is a fixed-point decimal stored as integer thousandths (Scale = 1000).
// 1.000 is one unit, 0.250 is 250g, and 12.450 is 12.450g.
type Quantity int64

const (
	Zero Quantity = 0
	One  Quantity = Quantity(Scale)
)

// FromInt converts a whole integer count into a Quantity (n * Scale), guarding overflow.
func FromInt(n int64) (Quantity, error) {
	if n > math.MaxInt64/Scale || n < math.MinInt64/Scale {
		return 0, ErrOverflow
	}
	return Quantity(n * Scale), nil
}

// FromMilli creates a Quantity directly from thousandths.
func FromMilli(m int64) Quantity {
	return Quantity(m)
}

// Parse parses a decimal string with up to 3 fractional digits (e.g. "1", "0.25", "12.450", "-0.5")
// into a Quantity without using floating-point arithmetic.
func Parse(s string) (Quantity, error) {
	if s == "" {
		return 0, fmt.Errorf("%w: empty string", ErrInvalidQuantity)
	}

	raw := s
	neg := false
	switch raw[0] {
	case '-':
		neg = true
		raw = raw[1:]
	case '+':
		raw = raw[1:]
	}
	if raw == "" {
		return 0, fmt.Errorf("%w: %q", ErrInvalidQuantity, s)
	}

	intPart, fracPart, hasDot := strings.Cut(raw, ".")
	if hasDot && strings.Contains(fracPart, ".") {
		return 0, fmt.Errorf("%w: multiple decimal points in %q", ErrInvalidQuantity, s)
	}
	if intPart == "" && fracPart == "" {
		return 0, fmt.Errorf("%w: %q", ErrInvalidQuantity, s)
	}
	if len(fracPart) > Decimals {
		return 0, fmt.Errorf("%w: %q exceeds %d decimal places", ErrInvalidQuantity, s, Decimals)
	}
	if !isAllDigits(intPart) || !isAllDigits(fracPart) {
		return 0, fmt.Errorf("%w: non-digit characters in %q", ErrInvalidQuantity, s)
	}

	paddedFrac := fracPart + strings.Repeat("0", Decimals-len(fracPart))
	digits := intPart + paddedFrac
	if digits == "" {
		digits = "0"
	}

	val, ok := new(big.Int).SetString(digits, 10)
	if !ok {
		return 0, fmt.Errorf("%w: %q", ErrInvalidQuantity, s)
	}
	if neg {
		val.Neg(val)
	}
	if !val.IsInt64() {
		return 0, ErrOverflow
	}
	return Quantity(val.Int64()), nil
}

// String formats q as a fixed 3-decimal string (e.g. "1.000", "0.250", "-0.500").
func (q Quantity) String() string {
	neg := q < 0
	var mag uint64
	if neg {
		// Safe for math.MinInt64 without overflow.
		mag = uint64(-(int64(q) + 1)) + 1
	} else {
		mag = uint64(q)
	}

	scale := uint64(Scale)
	whole := mag / scale
	frac := mag % scale

	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	b.WriteString(strconv.FormatUint(whole, 10))
	b.WriteByte('.')
	fracStr := strconv.FormatUint(frac, 10)
	for range Decimals - len(fracStr) {
		b.WriteByte('0')
	}
	b.WriteString(fracStr)
	return b.String()
}

// MarshalText encodes q as its exact decimal string (e.g. "12.450").
func (q Quantity) MarshalText() ([]byte, error) {
	return []byte(q.String()), nil
}

// UnmarshalText decodes a decimal string into q.
func (q *Quantity) UnmarshalText(text []byte) error {
	parsed, err := Parse(string(text))
	if err != nil {
		return err
	}
	*q = parsed
	return nil
}

func (q Quantity) IsZero() bool     { return q == 0 }
func (q Quantity) IsPositive() bool { return q > 0 }
func (q Quantity) IsNegative() bool { return q < 0 }

// Neg returns -q, guarding against math.MinInt64 overflow.
func (q Quantity) Neg() (Quantity, error) {
	if q == math.MinInt64 {
		return 0, ErrOverflow
	}
	return -q, nil
}

// Abs returns |q|, guarding against math.MinInt64 overflow.
func (q Quantity) Abs() (Quantity, error) {
	if q < 0 {
		return q.Neg()
	}
	return q, nil
}

// Add returns q + other with overflow checking.
func (q Quantity) Add(other Quantity) (Quantity, error) {
	a, b := int64(q), int64(other)
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, ErrOverflow
	}
	return Quantity(a + b), nil
}

// Sub returns q - other with overflow checking.
func (q Quantity) Sub(other Quantity) (Quantity, error) {
	a, b := int64(q), int64(other)
	if (b < 0 && a > math.MaxInt64+b) || (b > 0 && a < math.MinInt64+b) {
		return 0, ErrOverflow
	}
	return Quantity(a - b), nil
}

// MultiplyMoney computes unitPrice * q using exact integer arithmetic and rounds
// the result to minor units using mode.
func (q Quantity) MultiplyMoney(unitPrice money.Money, mode money.RoundingMode) (money.Money, error) {
	return unitPrice.MulRatio(int64(q), Scale, mode)
}

func isAllDigits(s string) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
