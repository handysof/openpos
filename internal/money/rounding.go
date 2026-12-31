package money

import (
	"fmt"
	"math/big"
)

// RoundingMode controls how fractional minor units are rounded to int64.
type RoundingMode uint8

const (
	// RoundHalfUp rounds ties away from zero (e.g. 2.5 -> 3, -2.5 -> -3).
	RoundHalfUp RoundingMode = iota + 1
	// RoundHalfEven rounds ties to the nearest even integer (banker's rounding).
	RoundHalfEven
	// RoundDown truncates toward zero.
	RoundDown
	// RoundUp rounds away from zero whenever there is any remainder.
	RoundUp
)

// String returns the canonical name of the rounding mode.
func (m RoundingMode) String() string {
	switch m {
	case RoundHalfUp:
		return "half_up"
	case RoundHalfEven:
		return "half_even"
	case RoundDown:
		return "down"
	case RoundUp:
		return "up"
	default:
		return fmt.Sprintf("RoundingMode(%d)", m)
	}
}

// RoundRatio computes num/den rounded to an int64 using mode without using floats.
func RoundRatio(num, den int64, mode RoundingMode) (int64, error) {
	return RoundBigRat(big.NewInt(num), big.NewInt(den), mode)
}

// RoundBigRat computes num/den rounded to an int64 using mode without using floats.
func RoundBigRat(num, den *big.Int, mode RoundingMode) (int64, error) {
	if num == nil || den == nil || den.Sign() == 0 {
		return 0, ErrDivisionByZero
	}

	n := new(big.Int).Set(num)
	d := new(big.Int).Set(den)
	if d.Sign() < 0 {
		n.Neg(n)
		d.Neg(d)
	}

	q, r := new(big.Int).QuoRem(n, d, new(big.Int))
	if r.Sign() != 0 {
		absR := new(big.Int).Abs(r)
		twiceR := new(big.Int).Lsh(absR, 1)
		cmp := twiceR.Cmp(d)

		var step int64 = 1
		if n.Sign() < 0 {
			step = -1
		}

		switch mode {
		case RoundDown:
			// QuoRem already truncated toward zero.
		case RoundUp:
			q.Add(q, big.NewInt(step))
		case RoundHalfUp:
			if cmp >= 0 {
				q.Add(q, big.NewInt(step))
			}
		case RoundHalfEven:
			if cmp > 0 || (cmp == 0 && q.Bit(0) == 1) {
				q.Add(q, big.NewInt(step))
			}
		default:
			return 0, fmt.Errorf("%w: %v", ErrInvalidRounding, mode)
		}
	} else if mode != RoundHalfUp && mode != RoundHalfEven && mode != RoundDown && mode != RoundUp {
		return 0, fmt.Errorf("%w: %v", ErrInvalidRounding, mode)
	}

	if !q.IsInt64() {
		return 0, ErrOverflow
	}
	return q.Int64(), nil
}
