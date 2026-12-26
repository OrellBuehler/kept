package recurring

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"recurring/detect.annualCost":       AnnualCost,
		"recurring/detect.counterpartyKey":  CounterpartyKey,
		"recurring/detect.detectSeries":     DetectSeries,
		"recurring/detect.expectedDates":    ExpectedDates,
		"recurring/detect.monthlyCost":      MonthlyCost,
		"recurring/detect.priceChange":      PriceChangeOf,
		"recurring/series.editSeries":       EditSeries,
		"recurring/series.listRecurring":    ListRecurring,
		"recurring/series.projectRecurring": ProjectRecurring,
		"recurring/series.recurringTotals":  RecurringTotals,
		"recurring/series.syncRecurring":    SyncRecurring,
	}, nil)
}
