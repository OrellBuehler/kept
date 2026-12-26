package dashboard

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestMonthParity(t *testing.T) {
	parity.Run(t, parity.Funcs{"dashboard/month.monthSummary": MonthSummary}, nil)
}
