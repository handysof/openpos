package money

import (
	"errors"
	"math"
	"testing"
)

func TestNewAndCurrencyValidation(t *testing.T) {
	m, err := New(1250, Currency{Code: "usd", Decimals: 2})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if m.Currency != MustCurrency("USD") || m.Amount != 1250 {
		t.Fatalf("got %+v, want {1250 {USD 2}}", m)
	}
	if got := m.String(); got != "12.50 USD" {
		t.Fatalf("String() = %q, want 12.50 USD", got)
	}

	for _, bad := range []string{"", "US", "USDD", "12$", "U5D"} {
		if _, err := New(100, Currency{Code: bad, Decimals: 2}); !errors.Is(err, ErrInvalidCurrency) {
			t.Errorf("New(100, %q) error = %v, want ErrInvalidCurrency", bad, err)
		}
	}

	if _, err := NewCurrency("USD", -1); !errors.Is(err, ErrInvalidCurrency) {
		t.Errorf("expected ErrInvalidCurrency for negative decimals, got %v", err)
	}
	if _, err := NewCurrency("USD", 4); !errors.Is(err, ErrInvalidCurrency) {
		t.Errorf("expected ErrInvalidCurrency for decimals > 3, got %v", err)
	}
}

func TestParseAndFormat(t *testing.T) {
	usd := MustCurrency("USD")
	jpy := MustCurrency("JPY")
	kwd := MustCurrency("KWD")

	tests := []struct {
		name      string
		input     string
		cur       Currency
		wantAmt   int64
		wantFmt   string
		wantError error
	}{
		{"usd whole", "12", usd, 1200, "12.00", nil},
		{"usd one decimal", "12.5", usd, 1250, "12.50", nil},
		{"usd two decimals", "12.50", usd, 1250, "12.50", nil},
		{"usd negative small", "-0.05", usd, -5, "-0.05", nil},
		{"usd leading dot", ".25", usd, 25, "0.25", nil},
		{"usd plus sign", "+3.40", usd, 340, "3.40", nil},
		{"usd zero", "0.00", usd, 0, "0.00", nil},
		{"jpy zero decimals", "1500", jpy, 1500, "1500", nil},
		{"jpy negative", "-42", jpy, -42, "-42", nil},
		{"kwd three decimals", "1.250", kwd, 1250, "1.250", nil},
		{"kwd one decimal", "1.2", kwd, 1200, "1.200", nil},
		{"jpy rejects decimal", "10.5", jpy, 0, "", ErrInvalidAmount},
		{"usd rejects 3 decimals", "1.234", usd, 0, "", ErrInvalidAmount},
		{"empty string", "", usd, 0, "", ErrInvalidAmount},
		{"only sign", "-", usd, 0, "", ErrInvalidAmount},
		{"only dot", ".", usd, 0, "", ErrInvalidAmount},
		{"two dots", "1.2.3", usd, 0, "", ErrInvalidAmount},
		{"whitespace", " 1.00", usd, 0, "", ErrInvalidAmount},
		{"letters", "12.ab", usd, 0, "", ErrInvalidAmount},
		{"overflow", "99999999999999999999.00", usd, 0, "", ErrOverflow},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(tc.input, tc.cur)
			if tc.wantError != nil {
				if !errors.Is(err, tc.wantError) {
					t.Fatalf("Parse(%q) error = %v, want %v", tc.input, err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse(%q) unexpected error: %v", tc.input, err)
			}
			if got.Amount != tc.wantAmt || got.Currency != tc.cur {
				t.Fatalf("Parse(%q) = %+v, want {%d %+v}", tc.input, got, tc.wantAmt, tc.cur)
			}
			if fmtStr := got.Format(); fmtStr != tc.wantFmt {
				t.Errorf("Format() = %q, want %q", fmtStr, tc.wantFmt)
			}
		})
	}
}

func TestFormatMinInt64(t *testing.T) {
	usd := MustCurrency("USD")
	m := Money{Amount: math.MinInt64, Currency: usd}
	if got := m.Format(); got != "-92233720368547758.08" {
		t.Fatalf("Format(MinInt64) = %q, want -92233720368547758.08", got)
	}
}

func TestArithmeticAndGuards(t *testing.T) {
	usd := MustCurrency("USD")
	eurCur := MustCurrency("EUR")

	a, _ := New(500, usd)
	b, _ := New(250, usd)
	eur, _ := New(250, eurCur)

	sum, err := a.Add(b)
	if err != nil || sum.Amount != 750 {
		t.Fatalf("Add = %+v, %v; want 750", sum, err)
	}
	diff, err := a.Sub(b)
	if err != nil || diff.Amount != 250 {
		t.Fatalf("Sub = %+v, %v; want 250", diff, err)
	}
	prod, err := a.MulInt(3)
	if err != nil || prod.Amount != 1500 {
		t.Fatalf("MulInt = %+v, %v; want 1500", prod, err)
	}

	if _, err := a.Add(eur); !errors.Is(err, ErrCurrencyMismatch) {
		t.Errorf("Add mismatch error = %v, want ErrCurrencyMismatch", err)
	}
	if _, err := a.Sub(eur); !errors.Is(err, ErrCurrencyMismatch) {
		t.Errorf("Sub mismatch error = %v, want ErrCurrencyMismatch", err)
	}
	if _, err := a.Cmp(eur); !errors.Is(err, ErrCurrencyMismatch) {
		t.Errorf("Cmp mismatch error = %v, want ErrCurrencyMismatch", err)
	}

	// Overflow guards
	maxM := Money{Amount: math.MaxInt64, Currency: usd}
	minM := Money{Amount: math.MinInt64, Currency: usd}
	one := Money{Amount: 1, Currency: usd}
	negOne := Money{Amount: -1, Currency: usd}

	if _, err := maxM.Add(one); !errors.Is(err, ErrOverflow) {
		t.Errorf("MaxInt64+1 error = %v, want ErrOverflow", err)
	}
	if _, err := minM.Sub(one); !errors.Is(err, ErrOverflow) {
		t.Errorf("MinInt64-1 error = %v, want ErrOverflow", err)
	}
	if _, err := maxM.Sub(negOne); !errors.Is(err, ErrOverflow) {
		t.Errorf("MaxInt64-(-1) error = %v, want ErrOverflow", err)
	}
	if _, err := minM.Neg(); !errors.Is(err, ErrOverflow) {
		t.Errorf("MinInt64.Neg() error = %v, want ErrOverflow", err)
	}
	if _, err := minM.Abs(); !errors.Is(err, ErrOverflow) {
		t.Errorf("MinInt64.Abs() error = %v, want ErrOverflow", err)
	}
	if _, err := minM.MulInt(-1); !errors.Is(err, ErrOverflow) {
		t.Errorf("MinInt64*-1 error = %v, want ErrOverflow", err)
	}
	if _, err := maxM.MulInt(2); !errors.Is(err, ErrOverflow) {
		t.Errorf("MaxInt64*2 error = %v, want ErrOverflow", err)
	}
}

func TestRoundRatio(t *testing.T) {
	tests := []struct {
		name     string
		num, den int64
		mode     RoundingMode
		want     int64
	}{
		// Positive ties
		{"half_up +2.5", 5, 2, RoundHalfUp, 3},
		{"half_up +3.5", 7, 2, RoundHalfUp, 4},
		{"half_even +2.5", 5, 2, RoundHalfEven, 2},
		{"half_even +3.5", 7, 2, RoundHalfEven, 4},
		{"down +2.9", 29, 10, RoundDown, 2},
		{"up +2.1", 21, 10, RoundUp, 3},

		// Negative ties
		{"half_up -2.5", -5, 2, RoundHalfUp, -3},
		{"half_up -3.5", -7, 2, RoundHalfUp, -4},
		{"half_even -2.5", -5, 2, RoundHalfEven, -2},
		{"half_even -3.5", -7, 2, RoundHalfEven, -4},
		{"down -2.9", -29, 10, RoundDown, -2},
		{"up -2.1", -21, 10, RoundUp, -3},

		// Negative denominator
		{"neg den half_up", 5, -2, RoundHalfUp, -3},
		{"both neg half_up", -5, -2, RoundHalfUp, 3},

		// Exact division
		{"exact +4", 8, 2, RoundUp, 4},
		{"exact -4", -8, 2, RoundUp, -4},
		{"zero", 0, 5, RoundHalfUp, 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := RoundRatio(tc.num, tc.den, tc.mode)
			if err != nil {
				t.Fatalf("RoundRatio(%d, %d, %v) error: %v", tc.num, tc.den, tc.mode, err)
			}
			if got != tc.want {
				t.Errorf("RoundRatio(%d, %d, %v) = %d, want %d", tc.num, tc.den, tc.mode, got, tc.want)
			}
		})
	}

	if _, err := RoundRatio(5, 0, RoundHalfUp); !errors.Is(err, ErrDivisionByZero) {
		t.Errorf("expected ErrDivisionByZero, got %v", err)
	}
	if _, err := RoundRatio(5, 2, RoundingMode(99)); !errors.Is(err, ErrInvalidRounding) {
		t.Errorf("expected ErrInvalidRounding, got %v", err)
	}
}

func TestMulRatioAndCashRounding(t *testing.T) {
	usd := MustCurrency("USD")
	chf := MustCurrency("CHF")

	// Intermediate overflow safety: (MaxInt64/2) * 4 / 8 should not overflow!
	bigMoney := Money{Amount: math.MaxInt64 / 2, Currency: usd}
	got, err := bigMoney.MulRatio(4, 8, RoundDown)
	if err != nil {
		t.Fatalf("MulRatio unexpected error: %v", err)
	}
	if want := int64(math.MaxInt64/2) / 2; got.Amount != want {
		t.Errorf("MulRatio = %d, want %d", got.Amount, want)
	}

	// Cash rounding to 0.05 and 0.10 minor-unit increments.
	cashTests := []struct {
		amount int64
		inc    int64
		mode   RoundingMode
		want   int64
	}{
		{100, 5, RoundHalfUp, 100},
		{101, 5, RoundHalfUp, 100},
		{102, 5, RoundHalfUp, 100},
		{103, 5, RoundHalfUp, 105},
		{104, 5, RoundHalfUp, 105},
		{105, 5, RoundHalfUp, 105},
		{107, 5, RoundHalfUp, 105},
		{108, 5, RoundHalfUp, 110},
		{-103, 5, RoundHalfUp, -105},
		{-102, 5, RoundHalfUp, -100},
		// 0.10 rounding (increment=10): ties at 105 and 115
		{105, 10, RoundHalfUp, 110},
		{105, 10, RoundHalfEven, 100}, // 10.5 -> 10 (even) -> 100
		{115, 10, RoundHalfEven, 120}, // 11.5 -> 12 (even) -> 120
	}

	for _, tc := range cashTests {
		m := Money{Amount: tc.amount, Currency: chf}
		rounded, err := m.RoundCash(tc.inc, tc.mode)
		if err != nil {
			t.Fatalf("RoundCash(%d, %d, %v) error: %v", tc.amount, tc.inc, tc.mode, err)
		}
		if rounded.Amount != tc.want {
			t.Errorf("RoundCash(%d, %d, %v) = %d, want %d", tc.amount, tc.inc, tc.mode, rounded.Amount, tc.want)
		}
	}

	m := Money{Amount: 100, Currency: chf}
	if _, err := m.RoundCash(0, RoundHalfUp); !errors.Is(err, ErrInvalidRounding) {
		t.Errorf("RoundCash(0) error = %v, want ErrInvalidRounding", err)
	}
}
