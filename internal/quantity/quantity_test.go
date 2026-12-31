package quantity

import (
	"encoding/json"
	"errors"
	"math"
	"testing"

	"github.com/handysof/openpos/internal/money"
)

func TestParseAndString(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		want      Quantity
		wantStr   string
		wantError error
	}{
		{"whole", "1", One, "1.000", nil},
		{"zero", "0", Zero, "0.000", nil},
		{"one decimal", "0.5", FromMilli(500), "0.500", nil},
		{"two decimals", "0.25", FromMilli(250), "0.250", nil},
		{"three decimals", "12.450", FromMilli(12450), "12.450", nil},
		{"leading dot", ".125", FromMilli(125), "0.125", nil},
		{"plus sign", "+2.5", FromMilli(2500), "2.500", nil},
		{"negative", "-0.5", FromMilli(-500), "-0.500", nil},
		{"negative fractional", "-12.005", FromMilli(-12005), "-12.005", nil},
		{"too many decimals", "1.2345", 0, "", ErrInvalidQuantity},
		{"empty", "", 0, "", ErrInvalidQuantity},
		{"only sign", "-", 0, "", ErrInvalidQuantity},
		{"only dot", ".", 0, "", ErrInvalidQuantity},
		{"two dots", "1.2.3", 0, "", ErrInvalidQuantity},
		{"whitespace", " 1.000", 0, "", ErrInvalidQuantity},
		{"letters", "1.2a", 0, "", ErrInvalidQuantity},
		{"overflow", "99999999999999999.000", 0, "", ErrOverflow},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(tc.input)
			if tc.wantError != nil {
				if !errors.Is(err, tc.wantError) {
					t.Fatalf("Parse(%q) error = %v, want %v", tc.input, err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse(%q) unexpected error: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("Parse(%q) = %d, want %d", tc.input, got, tc.want)
			}
			if s := got.String(); s != tc.wantStr {
				t.Errorf("String() = %q, want %q", s, tc.wantStr)
			}
		})
	}
}

func TestStringMinInt64(t *testing.T) {
	q := Quantity(math.MinInt64)
	if got := q.String(); got != "-9223372036854775.808" {
		t.Fatalf("String(MinInt64) = %q, want -9223372036854775.808", got)
	}
}

func TestJSONRoundTrip(t *testing.T) {
	type line struct {
		Qty Quantity `json:"qty"`
	}
	in := line{Qty: FromMilli(12450)}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("json.Marshal error: %v", err)
	}
	if string(b) != `{"qty":"12.450"}` {
		t.Fatalf("json.Marshal = %s, want {\"qty\":\"12.450\"}", b)
	}

	var out line
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("json.Unmarshal error: %v", err)
	}
	if out.Qty != in.Qty {
		t.Fatalf("json.Unmarshal got %v, want %v", out.Qty, in.Qty)
	}
}

func TestArithmeticAndOverflow(t *testing.T) {
	q, err := FromInt(5)
	if err != nil || q != 5000 {
		t.Fatalf("FromInt(5) = %d, %v; want 5000", q, err)
	}
	if _, err := FromInt(math.MaxInt64); !errors.Is(err, ErrOverflow) {
		t.Errorf("FromInt(MaxInt64) error = %v, want ErrOverflow", err)
	}

	sum, err := FromMilli(750).Add(FromMilli(250))
	if err != nil || sum != One {
		t.Fatalf("Add = %v, %v; want One", sum, err)
	}
	diff, err := One.Sub(FromMilli(250))
	if err != nil || diff != FromMilli(750) {
		t.Fatalf("Sub = %v, %v; want 750", diff, err)
	}

	if _, err := Quantity(math.MaxInt64).Add(1); !errors.Is(err, ErrOverflow) {
		t.Errorf("MaxInt64+1 error = %v, want ErrOverflow", err)
	}
	if _, err := Quantity(math.MinInt64).Sub(1); !errors.Is(err, ErrOverflow) {
		t.Errorf("MinInt64-1 error = %v, want ErrOverflow", err)
	}
	if _, err := Quantity(math.MinInt64).Neg(); !errors.Is(err, ErrOverflow) {
		t.Errorf("MinInt64.Neg error = %v, want ErrOverflow", err)
	}
	if _, err := Quantity(math.MinInt64).Abs(); !errors.Is(err, ErrOverflow) {
		t.Errorf("MinInt64.Abs error = %v, want ErrOverflow", err)
	}
}

func TestMultiplyMoney(t *testing.T) {
	usd := money.MustCurrency("USD")
	jpy := money.MustCurrency("JPY")

	tests := []struct {
		name      string
		qty       string
		unitPrice int64
		currency  money.Currency
		mode      money.RoundingMode
		wantAmt   int64
	}{
		// 0.250 kg of cheese @ $12.00/kg = $3.00
		{"exact weighed produce", "0.250", 1200, usd, money.RoundHalfUp, 300},
		// 12.450 g of gold @ $85.00/g = $1058.25
		{"jewelry weight", "12.450", 8500, usd, money.RoundHalfUp, 105825},
		// 0.333 m @ $10.00/m = 333.0 cents
		{"metre exact", "0.333", 1000, usd, money.RoundHalfUp, 333},
		// 0.125 kg @ $1.00/kg = 12.5 cents -> HalfUp = 13, HalfEven = 12
		{"tie half_up", "0.125", 100, usd, money.RoundHalfUp, 13},
		{"tie half_even", "0.125", 100, usd, money.RoundHalfEven, 12},
		// 0.375 kg @ $1.00/kg = 37.5 cents -> HalfEven = 38
		{"tie half_even odd", "0.375", 100, usd, money.RoundHalfEven, 38},
		// Return / negative qty: -0.125 @ $1.00 = -12.5 cents -> HalfUp = -13
		{"negative tie half_up", "-0.125", 100, usd, money.RoundHalfUp, -13},
		{"negative tie half_even", "-0.125", 100, usd, money.RoundHalfEven, -12},
		// 0-decimal currency (JPY): 0.500 * 101 JPY = 50.5 -> 51
		{"jpy tie half_up", "0.500", 101, jpy, money.RoundHalfUp, 51},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			q, err := Parse(tc.qty)
			if err != nil {
				t.Fatalf("Parse(%q) error: %v", tc.qty, err)
			}
			price, err := money.New(tc.unitPrice, tc.currency)
			if err != nil {
				t.Fatalf("money.New error: %v", err)
			}
			got, err := q.MultiplyMoney(price, tc.mode)
			if err != nil {
				t.Fatalf("MultiplyMoney error: %v", err)
			}
			if got.Amount != tc.wantAmt || got.Currency != tc.currency {
				t.Errorf("MultiplyMoney = %+v, want {%d %+v}", got, tc.wantAmt, tc.currency)
			}
		})
	}
}
