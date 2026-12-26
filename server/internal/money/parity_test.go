package money_test

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/parity"
)

func or[T any](p *T, d T) T {
	if p == nil {
		return d
	}
	return *p
}

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"lib/money.currencyExponent": money.Exponent,
		"lib/money.formatAmount": func(v int64, code, locale string, whole bool) string {
			if whole {
				return money.FormatWhole(v, code)
			}
			return money.Format(v, code)
		},
		"lib/money.parseAmount":       func(s string, d *int) (int64, error) { return money.Parse(s, or(d, 2)) },
		"lib/money.parseShareBasis":   money.ParseBasis,
		"lib/money.parseSharePercent": money.ParseSharePercent,
		"lib/money.shareOf":           money.ShareOf,
		"lib/money.shareToInput":      money.ShareToInput,
		"lib/money.formatShare":       money.FormatShare,
		"lib/money.toDecimalString":   func(v int64, d *int) string { return money.Decimal(v, or(d, 2)) },
	}, parity.Skip{
		"lib/money.currencyExponent @ currencyExponent > rejects malformed codes": "a malformed code cannot be stored; the callers validate it",
		"lib/money.formatAmount @ formatAmount > formats minor units as currency": "the server formats in English only",
		"lib/money.minor":               "the brand constructor has no counterpart",
		"lib/money.formatCompactAmount": "only the web interface uses it",
	})
}
