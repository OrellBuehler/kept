// Package money handles amounts: integers in minor units (cents). Never use floats for money.
package money

import (
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/js"
)

// MaxSafe is the largest amount either server accepts (JavaScript's safe integers).
const MaxSafe = 1<<53 - 1

// ErrSyntax: not a number at all. ErrRange: too many decimals or too large.
var (
	ErrSyntax = errors.New("not a valid amount")
	ErrRange  = errors.New("amount out of range")
)

type currency struct {
	digits int
	prefix string
}

var amountPattern = regexp.MustCompile(`^([+-])?(\d+)(?:[.,](\d+))?$`)

// CommonCurrencies are the ones offered first.
var CommonCurrencies = []string{"CHF", "EUR", "USD", "GBP"}

// Clean removes the grouping characters an amount may be typed with.
func Clean(input string) string {
	return strings.NewReplacer("'", "", "’", "").Replace(js.StripSpace(input))
}

// Parse reads a decimal string such as "1'234.50", "1 234,50" or "-12.3" into minor units.
func Parse(input string, decimals int) (int64, error) {
	m := amountPattern.FindStringSubmatch(Clean(input))
	if m == nil {
		return 0, fmt.Errorf("%w: %q", ErrSyntax, input)
	}
	fraction := m[3]
	if len(fraction) > decimals {
		return 0, fmt.Errorf("%w: too many decimal places in %q", ErrRange, input)
	}
	digits := strings.TrimLeft(m[2]+fraction+strings.Repeat("0", decimals-len(fraction)), "0")
	if digits == "" {
		return 0, nil
	}
	v, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || v > MaxSafe {
		return 0, fmt.Errorf("%w: %q is too large", ErrRange, input)
	}
	if m[1] == "-" {
		v = -v
	}
	return v, nil
}

// Exponent is the number of minor-unit digits of an ISO 4217 currency (CHF 2, JPY 0, KWD 3).
func Exponent(code string) int {
	if c, ok := currencies[strings.ToUpper(code)]; ok {
		return c.digits
	}
	return 2
}

func symbol(code string) string {
	if c, ok := currencies[code]; ok {
		return c.prefix
	}
	return code + "\u00a0"
}

func Group(digits, separator string) string {
	n := len(digits)
	if n <= 3 {
		return digits
	}
	var b strings.Builder
	head := n % 3
	b.WriteString(digits[:head])
	for i := head; i < n; i += 3 {
		if i > 0 {
			b.WriteString(separator)
		}
		b.WriteString(digits[i : i+3])
	}
	return b.String()
}

// Format writes an amount for people, in English: "CHF 1,234.50" with a no-break space.
func Format(value int64, code string) string {
	return FormatDigits(value, code, Exponent(code))
}

// FormatWhole rounds to whole units.
func FormatWhole(value int64, code string) string { return FormatDigits(value, code, 0) }

func FormatDigits(value int64, code string, digits int) string {
	code = strings.ToUpper(code)
	exp := Exponent(code)
	negative := value < 0
	abs := new(big.Int).Abs(big.NewInt(value))
	if digits < exp {
		div := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(exp-digits)), nil)
		abs.Add(abs, new(big.Int).Rsh(div, 1)).Quo(abs, div)
	}
	text := abs.String()
	for len(text) <= digits {
		text = "0" + text
	}
	out := symbol(code) + Group(text[:len(text)-digits], ",")
	if digits > 0 {
		out += "." + text[len(text)-digits:]
	}
	if negative {
		return "-" + out
	}
	return out
}

// Decimal is the plain decimal string of an amount, e.g. 194975 -> "1949.75".
func Decimal(value int64, decimals int) string {
	digits := strconv.FormatInt(value, 10)
	sign := ""
	if value < 0 {
		sign, digits = "-", digits[1:]
	}
	for len(digits) <= decimals {
		digits = "0" + digits
	}
	if decimals == 0 {
		return sign + digits
	}
	at := len(digits) - decimals
	return sign + digits[:at] + "." + digits[at:]
}

// FullShare is an ownership share of 100% in basis points.
const FullShare = 10_000

// Basis says whether totals count every account at 100% or at the user's share.
const (
	BasisTotal = "total"
	BasisShare = "share"
)

func ParseBasis(value, fallback string) string {
	if value == BasisTotal || value == BasisShare {
		return value
	}
	return fallback
}

// ShareOf is basisPoints/10000 of an amount, rounded half away from zero.
func ShareOf(amount, basisPoints int64) int64 {
	if basisPoints < 0 {
		panic("share must not be negative")
	}
	if basisPoints == FullShare {
		return amount
	}
	abs := amount
	if abs < 0 {
		abs = -abs
	}
	p := new(big.Int).Mul(big.NewInt(abs), big.NewInt(basisPoints))
	p.Add(p, big.NewInt(FullShare/2)).Quo(p, big.NewInt(FullShare))
	if amount < 0 {
		return -p.Int64()
	}
	return p.Int64()
}

var percentSuffix = regexp.MustCompile(`\s*%$`)
var percentPattern = regexp.MustCompile(`^(\d{1,3})(?:[.,](\d{1,2}))?$`)

// ParseSharePercent reads "50", "33.33" or "70 %" as basis points: more than 0, at most 100.
func ParseSharePercent(input string) (int64, error) {
	m := percentPattern.FindStringSubmatch(percentSuffix.ReplaceAllString(js.Trim(input), ""))
	if m == nil {
		return 0, fmt.Errorf("%w: not a valid percentage", ErrSyntax)
	}
	fraction := (m[2] + "00")[:2]
	bps, _ := strconv.ParseInt(m[1]+fraction, 10, 64)
	if bps <= 0 || bps > FullShare {
		return 0, fmt.Errorf("%w: share must be more than 0%% and at most 100%%", ErrRange)
	}
	return bps, nil
}

// ShareToInput is the plain percentage for a form: 5000 -> "50", 3333 -> "33.33".
func ShareToInput(basisPoints int64) string { return js.Num(float64(basisPoints) / 100) }

// FormatShare is the percentage for people: 5000 -> "50%".
func FormatShare(basisPoints int64) string { return ShareToInput(basisPoints) + "%" }

// Safe reports whether a sum stays a number both servers can hold.
func Safe(v int64) bool { return v >= -MaxSafe && v <= MaxSafe }
