package investments

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"investments/load.loadHoldingsInputs":     LoadHoldingsInputs,
		"investments/load.latestHoldingsActivity": LatestActivity,
		"investments/valuation.holdingsValueAt":   func(in HoldingsInput, date string) HoldingsValue { return MakeHoldingsAt(in)(date) },
		"investments/valuation.firstOversell":     FirstOversell,
		"investments/valuation.firstEmptySplit":   FirstEmptySplit,
		"investments/valuation.heldQuantity":      HeldQuantity,
	}, nil)
}
