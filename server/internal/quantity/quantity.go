// Package quantity handles quantities, unit prices and exchange rates: integers
// scaled by 1e8, so 1.5 is 150_000_000. Never use floats.
package quantity

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/money"
)

const (
	Decimals = 8
	Scale    = 100_000_000
)

var (
	ErrSyntax = errors.New("not a valid number")
	ErrRange  = errors.New("number out of range")
)

var pattern = regexp.MustCompile(`^([+-])?(\d+)(?:[.,](\d+))?$`)

// Parse reads a decimal string with at most 8 decimals; the same separators as amounts.
func Parse(input string) (int64, error) {
	m := pattern.FindStringSubmatch(money.Clean(input))
	if m == nil {
		return 0, fmt.Errorf("%w: %q", ErrSyntax, input)
	}
	if len(m[3]) > Decimals {
		return 0, fmt.Errorf("%w: too many decimal places in %q", ErrRange, input)
	}
	digits := strings.TrimLeft(m[2]+m[3]+strings.Repeat("0", Decimals-len(m[3])), "0")
	if digits == "" {
		return 0, nil
	}
	v, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || v > money.MaxSafe {
		return 0, fmt.Errorf("%w: number is too large: %q", ErrRange, input)
	}
	if m[1] == "-" {
		v = -v
	}
	return v, nil
}

// FromProvider rounds a number from a provider's JSON to 8 decimals. The only entry point for floats.
func FromProvider(n float64) (int64, error) {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, fmt.Errorf("%w: provider number is not finite", ErrRange)
	}
	if math.Abs(n) >= 1e21 {
		return 0, fmt.Errorf("%w: number is too large", ErrSyntax)
	}
	// toFixed rounds the exact binary value half up; %.8f rounds it half to even,
	// which differs only for exact ties.
	exact := new(big.Rat).SetFloat64(math.Abs(n))
	exact.Mul(exact, new(big.Rat).SetInt64(Scale)).Add(exact, big.NewRat(1, 2))
	v := new(big.Int).Quo(exact.Num(), exact.Denom())
	if !v.IsInt64() || v.Int64() > money.MaxSafe {
		return 0, fmt.Errorf("%w: number is too large", ErrRange)
	}
	if n < 0 {
		return -v.Int64(), nil
	}
	return v.Int64(), nil
}

func split(v int64) (negative bool, whole, fraction string) {
	negative = v < 0
	if negative {
		v = -v
	}
	f := strconv.FormatInt(v%Scale, 10)
	return negative, strconv.FormatInt(v/Scale, 10), strings.Repeat("0", Decimals-len(f)) + f
}

func sign(negative bool, s string) string {
	if negative {
		return "-" + s
	}
	return s
}

// ToInput is the plain decimal for a form, e.g. 150_000_000 -> "1.5".
func ToInput(v int64) string {
	neg, whole, fraction := split(v)
	if f := strings.TrimRight(fraction, "0"); f != "" {
		whole += "." + f
	}
	return sign(neg, whole)
}

// Format is the display text with grouping, at least minFraction and at most 8 decimals.
func Format(v int64, minFraction int) string {
	return FormatWith(v, minFraction, ",", ".")
}

func FormatWith(v int64, minFraction int, group, decimal string) string {
	neg, whole, fraction := split(v)
	f := strings.TrimRight(fraction, "0")
	for len(f) < minFraction {
		f += "0"
	}
	out := money.Group(whole, group)
	if f != "" {
		out += decimal + f
	}
	return sign(neg, out)
}

func abs(v int64) *big.Int { return new(big.Int).Abs(big.NewInt(v)) }

func divRound(num, den *big.Int) *big.Int {
	n := new(big.Int).Add(num, new(big.Int).Rsh(den, 1))
	return n.Quo(n, den)
}

func signed(v *big.Int, negative bool) (int64, error) {
	if !v.IsInt64() || v.Int64() > money.MaxSafe {
		return 0, fmt.Errorf("%w: quantity is too large", ErrRange)
	}
	if negative {
		return -v.Int64(), nil
	}
	return v.Int64(), nil
}

var scale = big.NewInt(Scale)

// Invert is 1/rate, rounded half away from zero.
func Invert(rate int64) (int64, error) {
	if rate == 0 {
		return 0, fmt.Errorf("%w: cannot invert a zero rate", ErrRange)
	}
	return signed(divRound(new(big.Int).Mul(scale, scale), abs(rate)), rate < 0)
}

// ValueOf is quantity * price * fx in the currency's minor units, rounded half
// away from zero. With invertFx the rate is divided instead of multiplied.
func ValueOf(quantity, price, fx int64, currency string, invertFx bool) (int64, error) {
	unit := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(money.Exponent(currency))), nil)
	n := new(big.Int).Mul(abs(quantity), abs(price))
	var d *big.Int
	if invertFx {
		if fx == 0 {
			return 0, fmt.Errorf("%w: cannot divide by a zero rate", ErrRange)
		}
		n.Mul(n, unit)
		d = new(big.Int).Mul(abs(fx), scale)
	} else {
		n.Mul(n, abs(fx)).Mul(n, unit)
		d = new(big.Int).Mul(scale, scale)
		d.Mul(d, scale)
	}
	negative := ((quantity < 0) != (price < 0)) != (fx < 0)
	return signed(divRound(n, d), negative)
}

// ProportionOf is amount * part / whole, rounded half away from zero.
func ProportionOf(amount, part, whole int64) (int64, error) {
	if whole == 0 {
		return 0, fmt.Errorf("%w: whole must not be zero", ErrRange)
	}
	negative := ((amount < 0) != (part < 0)) != (whole < 0)
	return signed(divRound(new(big.Int).Mul(abs(amount), abs(part)), abs(whole)), negative)
}

// ScaleBy is value * numerator / denominator for a ratio such as a split of 1:3.
func ScaleBy(value int64, numerator, denominator *big.Int) (int64, error) {
	if denominator.Sign() <= 0 {
		return 0, fmt.Errorf("%w: denominator must be positive", ErrRange)
	}
	if numerator.Sign() < 0 {
		return 0, fmt.Errorf("%w: numerator must not be negative", ErrRange)
	}
	return signed(divRound(new(big.Int).Mul(abs(value), numerator), denominator), value < 0)
}

func Multiply(a, b int64) (int64, error) {
	return signed(divRound(new(big.Int).Mul(abs(a), abs(b)), scale), (a < 0) != (b < 0))
}

func Divide(a, b int64) (int64, error) {
	if b == 0 {
		return 0, fmt.Errorf("%w: cannot divide by zero", ErrRange)
	}
	return signed(divRound(new(big.Int).Mul(abs(a), scale), abs(b)), (a < 0) != (b < 0))
}
