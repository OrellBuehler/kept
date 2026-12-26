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
		"ME0TLiEaxFk84vcpxnHbfyW1",
		"DE5ZdedYN-VvfdKxJ6FXlAq0",
		"vvQvGfQsPpm85lK0_Z7OBKxk",
		"gvT3Boko8mgCS0uVX6K7Jqjy",
		"poWD7SECnpH_CwswjxbLsBxd",
		"B4dq0IOxXxF8Pyr4T-FLAOSS",
		"Dt9yzfu2wurpUKP6Tjxnk1Xj",
		"jCDMyN14oP3DFUygJQDDDa8l",
		"cA9Qw9neF4UIskh2WxI61cka",
		"ZUp2tbjsHxSIoLbjHt9Lwvw8",
		"dPM8owjd-ZD00ogaRzsWDYYu",
		"Cep6m9ZwtUholNMYAtx2GKoV",
		"nOEg6Ykq2Wxh1RK71YGo0QpN",
		"7yB7DQezYoBK9__dozf8qsfs",
		"WwlVJSVQXdo2qm7IQZ10FJGK",
		"UTZE4jwkwuol1rP3akLvwbBq",
		"554lu2G_lIwa6lFcJDLsQ2mB",
		"w7JC87kfrIZ_Oe2mF5dzg4L-",
		"DYfYDsyBSFUH115eqLsDoZr0",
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
