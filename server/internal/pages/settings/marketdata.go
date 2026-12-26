package settings

import (
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/investments"
	"github.com/OrellBuehler/kept/server/internal/web"
)

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/settings/market-data",
		App:   "settings/market-data",
		Load: func(e *web.Event) (any, error) {
			user, err := e.RequireUser()
			if err != nil {
				return nil, err
			}
			settings, err := investments.GetMarketDataSettings(e.Ctx, user.ID)
			return web.M{"settings": settings, "providerAvailable": investments.GetQuoteProvider() != nil}, err
		},
		Actions: map[string]web.Action{
			"save": web.FormAction("save", []string{"enabled"}, investments.ParseMarketDataEnabled,
				func(e *web.Event, userID string, enabled bool) (web.M, error) {
					_, err := investments.SetMarketDataEnabled(e.Ctx, userID, enabled)
					return web.M{"enabled": enabled}, err
				}),
			"refresh": web.FormAction("refresh", nil, web.NoInput,
				func(e *web.Event, userID string, _ struct{}) (web.M, error) {
					result, err := investments.RefreshPrices(e.Ctx, userID, clock.Today(), 0)
					return web.M{"result": result}, err
				}),
		},
	})
}
