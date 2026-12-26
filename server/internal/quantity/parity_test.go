package quantity_test

import (
	"math/big"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
	"github.com/OrellBuehler/kept/server/internal/quantity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"lib/quantity.parseFixed":              quantity.Parse,
		"lib/quantity.fixedFromProviderNumber": quantity.FromProvider,
		"lib/quantity.fixedToInput":            quantity.ToInput,
		"lib/quantity.formatFixed": func(v int64, locale *string, min int) string {
			return quantity.Format(v, min)
		},
		"lib/quantity.invertFixed": quantity.Invert,
		"lib/quantity.valueOf": func(q, p, fx int64, currency string, invert bool) (int64, error) {
			return quantity.ValueOf(q, p, fx, currency, invert)
		},
		"lib/quantity.proportionOf":  quantity.ProportionOf,
		"lib/quantity.scaleFixed":    func(v int64, n, d *big.Int) (int64, error) { return quantity.ScaleBy(v, n, d) },
		"lib/quantity.multiplyFixed": quantity.Multiply,
		"lib/quantity.divideFixed":   quantity.Divide,
	}, parity.Skip{
		"lib/quantity.fixed": "the brand constructor has no counterpart",
		"lib/quantity.formatFixed @ fixedToInput and formatFixed > uses the locale's decimal separator #2":                "the server formats in English only",
		"lib/quantity.fixedFromProviderNumber @ fixedFromProviderNumber > rejects non-finite and out-of-range numbers #1": "JSON cannot carry NaN to the replay",
		"lib/quantity.fixedFromProviderNumber @ fixedFromProviderNumber > rejects non-finite and out-of-range numbers #2": "JSON cannot carry Infinity to the replay",
	})
}
