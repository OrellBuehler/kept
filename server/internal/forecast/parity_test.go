package forecast

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"forecast.forecast":                     Load,
		"forecast.forecastAccounts":             Accounts,
		"forecast.negativeBalanceAlerts":        NegativeBalanceAlerts,
		"forecast/bills.billsToItems":           BillsToItems,
		"forecast/bills.unprojectedBills":       UnprojectedBills,
		"forecast/planned.createPlannedItem":    CreatePlannedItem,
		"forecast/planned.deletePlannedItem":    DeletePlannedItem,
		"forecast/planned.listPlannedItems":     ListPlannedItems,
		"forecast/planned.updatePlannedItem":    UpdatePlannedItem,
		"forecast/projection.projectForecast":   ProjectForecast,
		"forecast/settings.listAccountSettings": ListAccountSettings,
		"forecast/settings.saveAccountSettings": SaveAccountSettings,
		"forecast/upcoming.upcomingPayments":    Upcoming,
	}, nil)
}
