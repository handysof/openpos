package money

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

var (
	ErrCurrencyMismatch = errors.New("money: currency mismatch")
	ErrOverflow         = errors.New("money: integer overflow")
	ErrInvalidCurrency  = errors.New("money: invalid currency")
	ErrInvalidRounding  = errors.New("money: invalid rounding mode")
	ErrInvalidAmount    = errors.New("money: invalid amount")
	ErrDivisionByZero   = errors.New("money: division by zero")
)

// Money represents an exact monetary amount in integer minor units (e.g. cents)
// paired with a Currency value object.
type Money struct {
	Amount   int64
	Currency Currency
}

// New creates a Money value after validating and normalizing the Currency.
func New(amount int64, cur Currency) (Money, error) {
	norm, err := NewCurrency(cur.Code, cur.Decimals)
	if err != nil {
		return Money{}, err
	}
	return Money{Amount: amount, Currency: norm}, nil
}

// Zero returns a zero Money value in the given currency.
func Zero(cur Currency) (Money, error) {
	return New(0, cur)
}

// Parse parses a decimal string (e.g. "12.50", "-0.05", "100") into Money
// for the given Currency without using floating-point arithmetic.
func Parse(s string, cur Currency) (Money, error) {
	norm, err := NewCurrency(cur.Code, cur.Decimals)
	if err != nil {
		return Money{}, err
	}
	if s == "" {
		return Money{}, fmt.Errorf("%w: empty string", ErrInvalidAmount)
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
		return Money{}, fmt.Errorf("%w: %q", ErrInvalidAmount, s)
	}

	intPart, fracPart, hasDot := strings.Cut(raw, ".")
	if hasDot && strings.Contains(fracPart, ".") {
		return Money{}, fmt.Errorf("%w: multiple decimal points in %q", ErrInvalidAmount, s)
	}
	if intPart == "" && fracPart == "" {
		return Money{}, fmt.Errorf("%w: %q", ErrInvalidAmount, s)
	}
	if hasDot && norm.Decimals == 0 {
		return Money{}, fmt.Errorf("%w: currency %s does not allow decimal places", ErrInvalidAmount, norm.Code)
	}
	if len(fracPart) > norm.Decimals {
		return Money{}, fmt.Errorf("%w: %q exceeds %d decimal places for %s", ErrInvalidAmount, s, norm.Decimals, norm.Code)
	}
	if !isAllDigits(intPart) || !isAllDigits(fracPart) {
		return Money{}, fmt.Errorf("%w: non-digit characters in %q", ErrInvalidAmount, s)
	}

	paddedFrac := fracPart + strings.Repeat("0", norm.Decimals-len(fracPart))
	digits := intPart + paddedFrac
	if digits == "" {
		digits = "0"
	}

	val, ok := new(big.Int).SetString(digits, 10)
	if !ok {
		return Money{}, fmt.Errorf("%w: %q", ErrInvalidAmount, s)
	}
	if neg {
		val.Neg(val)
	}
	if !val.IsInt64() {
		return Money{}, ErrOverflow
	}

	return Money{Amount: val.Int64(), Currency: norm}, nil
}

// Format formats the monetary amount as a fixed-decimal string (e.g. "12.50").
func (m Money) Format() string {
	if m.Currency.Decimals <= 0 {
		return strconv.FormatInt(m.Amount, 10)
	}

	neg := m.Amount < 0
	var mag uint64
	if neg {
		// Safe for math.MinInt64 without overflow.
		mag = uint64(-(m.Amount + 1)) + 1
	} else {
		mag = uint64(m.Amount)
	}

	factor := uint64(m.Currency.MinorFactor())
	major := mag / factor
	minor := mag % factor

	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	b.WriteString(strconv.FormatUint(major, 10))
	b.WriteByte('.')
	minorStr := strconv.FormatUint(minor, 10)
	for range m.Currency.Decimals - len(minorStr) {
		b.WriteByte('0')
	}
	b.WriteString(minorStr)
	return b.String()
}

// String returns a formatted representation with currency code (e.g. "12.50 USD").
func (m Money) String() string {
	return fmt.Sprintf("%s %s", m.Format(), m.Currency.Code)
}

func (m Money) IsZero() bool     { return m.Amount == 0 }
func (m Money) IsPositive() bool { return m.Amount > 0 }
func (m Money) IsNegative() bool { return m.Amount < 0 }

// Neg returns -m, guarding against math.MinInt64 overflow.
func (m Money) Neg() (Money, error) {
	if m.Amount == math.MinInt64 {
		return Money{}, ErrOverflow
	}
	return Money{Amount: -m.Amount, Currency: m.Currency}, nil
}

// Abs returns |m|, guarding against math.MinInt64 overflow.
func (m Money) Abs() (Money, error) {
	if m.Amount < 0 {
		return m.Neg()
	}
	return m, nil
}

func (m Money) checkSameCurrency(other Money) error {
	if m.Currency.Code == "" || other.Currency.Code == "" || m.Currency != other.Currency {
		return fmt.Errorf("%w: %q vs %q", ErrCurrencyMismatch, m.Currency.Code, other.Currency.Code)
	}
	return nil
}

// Equal reports whether m and other have the same currency and amount.
func (m Money) Equal(other Money) (bool, error) {
	if err := m.checkSameCurrency(other); err != nil {
		return false, err
	}
	return m.Amount == other.Amount, nil
}

// Cmp compares m and other (-1, 0, +1), returning ErrCurrencyMismatch if currencies differ.
func (m Money) Cmp(other Money) (int, error) {
	if err := m.checkSameCurrency(other); err != nil {
		return 0, err
	}
	if m.Amount < other.Amount {
		return -1, nil
	}
	if m.Amount > other.Amount {
		return 1, nil
	}
	return 0, nil
}

// Add returns m + other, checking currency match and int64 overflow.
func (m Money) Add(other Money) (Money, error) {
	if err := m.checkSameCurrency(other); err != nil {
		return Money{}, err
	}
	sum, ok := addInt64(m.Amount, other.Amount)
	if !ok {
		return Money{}, ErrOverflow
	}
	return Money{Amount: sum, Currency: m.Currency}, nil
}

// Sub returns m - other, checking currency match and int64 overflow.
func (m Money) Sub(other Money) (Money, error) {
	if err := m.checkSameCurrency(other); err != nil {
		return Money{}, err
	}
	diff, ok := subInt64(m.Amount, other.Amount)
	if !ok {
		return Money{}, ErrOverflow
	}
	return Money{Amount: diff, Currency: m.Currency}, nil
}

// MulInt multiplies m by an integer scalar with overflow checking.
func (m Money) MulInt(n int64) (Money, error) {
	prod, ok := mulInt64(m.Amount, n)
	if !ok {
		return Money{}, ErrOverflow
	}
	return Money{Amount: prod, Currency: m.Currency}, nil
}

// MulRatio computes m * (num / den) rounded with mode using arbitrary-precision
// integer intermediates so m.Amount * num never overflows int64 prematurely.
func (m Money) MulRatio(num, den int64, mode RoundingMode) (Money, error) {
	if den == 0 {
		return Money{}, ErrDivisionByZero
	}
	prod := new(big.Int).Mul(big.NewInt(m.Amount), big.NewInt(num))
	rounded, err := RoundBigRat(prod, big.NewInt(den), mode)
	if err != nil {
		return Money{}, err
	}
	return Money{Amount: rounded, Currency: m.Currency}, nil
}

// RoundCash rounds m to the nearest multiple of increment minor units
// (for example, increment=5 for 0.05 cash rounding in 2-decimal currencies).
func (m Money) RoundCash(increment int64, mode RoundingMode) (Money, error) {
	if increment <= 0 {
		return Money{}, fmt.Errorf("%w: cash rounding increment must be positive, got %d", ErrInvalidRounding, increment)
	}
	units, err := RoundRatio(m.Amount, increment, mode)
	if err != nil {
		return Money{}, err
	}
	rounded, ok := mulInt64(units, increment)
	if !ok {
		return Money{}, ErrOverflow
	}
	return Money{Amount: rounded, Currency: m.Currency}, nil
}

func addInt64(a, b int64) (int64, bool) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, false
	}
	return a + b, true
}

func subInt64(a, b int64) (int64, bool) {
	if (b < 0 && a > math.MaxInt64+b) || (b > 0 && a < math.MinInt64+b) {
		return 0, false
	}
	return a - b, true
}

func mulInt64(a, b int64) (int64, bool) {
	if a == 0 || b == 0 {
		return 0, true
	}
	if (a == -1 && b == math.MinInt64) || (b == -1 && a == math.MinInt64) {
		return 0, false
	}
	res := a * b
	if res/b != a {
		return 0, false
	}
	return res, true
}

func isAllDigits(s string) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
