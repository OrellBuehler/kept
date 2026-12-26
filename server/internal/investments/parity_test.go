package investments

import (
	"context"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	// The provider of these cases is a fake inside the recording process: its
	// answers are not recorded. refresh_test.go covers the refresh.
	faked := parity.Skip{
		"investments/provider.setQuoteProvider": "registers a fake provider object of the test; nothing to compare",
		"investments/provider.getQuoteProvider": "returns the registered object of the test process",
	}
	for _, id := range []string{
		"investments/provider.refreshPrices @ refreshPrices > fetches from the first trade to today and records the run",
		"investments/provider.refreshPrices @ refreshPrices > continues from the last fetched day, inclusive",
		"investments/provider.refreshPrices @ refreshPrices > refetches the whole range after a split is recorded",
		"investments/provider.refreshPrices @ refreshPrices > refetches from the first trade when the history starts much later",
		"investments/provider.refreshPrices @ refreshPrices > starts at the earliest trade across accounts",
		"investments/provider.refreshPrices @ refreshPrices > skips zero and negative prices from the provider",
		"investments/provider.refreshPrices @ refreshPrices > skips securities without a symbol or trades and trades dated after today",
		"investments/provider.refreshPrices @ refreshPrices > fetches FX for each foreign security currency and account currency pair",
		"investments/provider.refreshPrices @ refreshPrices > fetches FX for a manual-price security too, and continues from the last rate",
		"investments/provider.refreshPrices @ refreshPrices > does not request FX for a security in the account currency",
		"investments/provider.refreshPrices @ refreshPrices > records provider failures, keeps going and stores the last error",
		"investments/provider.refreshPrices @ refreshPrices > never stores the message of an unexpected error",
		"investments/provider.refreshPrices @ refreshPrices > clears the last error after a clean run",
		"investments/provider.refreshPrices @ refreshPrices > rejects prices quoted in another currency than the security's",
		"investments/provider.refreshPrices @ refreshPrices > rejects invalid dates and ignores points outside the range",
		"investments/provider.refreshPrices @ refreshPrices > ignores non-positive FX rates",
		"investments/provider.refreshPrices @ refreshPrices > only touches the requesting user's data",
	} {
		faked[id] = "stubbed quote provider"
	}
	parity.Run(t, parity.Funcs{
		"investments/load.loadHoldingsInputs":        LoadHoldingsInputs,
		"investments/load.latestHoldingsActivity":    LatestActivity,
		"investments/valuation.holdingsValueAt":      func(in HoldingsInput, date string) HoldingsValue { return MakeHoldingsAt(in)(date) },
		"investments/valuation.firstOversell":        FirstOversell,
		"investments/valuation.firstEmptySplit":      FirstEmptySplit,
		"investments/valuation.heldQuantity":         HeldQuantity,
		"investments/schemas.isValidIsin":            IsValidISIN,
		"investments/securities.createSecurity":      CreateSecurity,
		"investments/securities.deleteSecurity":      DeleteSecurity,
		"investments/securities.getSecurity":         GetSecurity,
		"investments/securities.listSecurities":      ListSecurities,
		"investments/securities.updateSecurity":      UpdateSecurity,
		"investments/trades.createTrade":             CreateTrade,
		"investments/trades.deleteTrade":             DeleteTrade,
		"investments/trades.getTrade":                GetTrade,
		"investments/trades.listTrades":              ListTrades,
		"investments/trades.updateTrade":             UpdateTrade,
		"investments/prices.countPrices":             CountPrices,
		"investments/prices.deletePrice":             DeletePrice,
		"investments/prices.listPrices":              ListPrices,
		"investments/prices.setManualPrice":          SetManualPrice,
		"investments/prices.upsertFxRates":           UpsertFxRates,
		"investments/prices.upsertProviderPrices":    UpsertProviderPrices,
		"investments/provider.getMarketDataSettings": GetMarketDataSettings,
		"investments/provider.listMarketDataUserIds": ListMarketDataUserIDs,
		"investments/provider.setMarketDataEnabled":  SetMarketDataEnabled,
		"investments/provider.refreshPrices": func(ctx context.Context, userID, today string) (RefreshResult, error) {
			return RefreshPrices(ctx, userID, today, db.Instant(0))
		},
	}, faked)
}
