package dates

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"dashboard/dates.addMonths":   AddMonths,
		"dashboard/dates.addDays":     AddDays,
		"dashboard/dates.stepDates":   Steps,
		"ledger/balances.seriesDates": Series,
	}, nil)
}
