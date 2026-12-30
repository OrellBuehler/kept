package home

import (
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/dashboard"
	"github.com/OrellBuehler/kept/server/internal/forecast"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/notifications"
	"github.com/OrellBuehler/kept/server/internal/recurring"
	"github.com/OrellBuehler/kept/server/internal/transfers"
	"github.com/OrellBuehler/kept/server/internal/web"
)

func loadDashboard(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	today := clock.Today()
	alerts, err := forecast.NegativeBalanceAlerts(e.Ctx, user.ID, today, 0)
	if err != nil {
		return nil, err
	}
	// FX transfers waiting for the received amount, for a hint.
	needsAmount, err := transfers.ListNeedsAmount(e.Ctx, user.ID, "")
	if err != nil {
		return nil, err
	}
	d, err := dashboard.Load(e.Ctx, user.ID, today, dashboard.Options{Range: e.Query("range")})
	if err != nil {
		return nil, err
	}
	// The same lead time as the notifications, whether or not they are switched on.
	settings, err := notifications.GetSettings(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	deadlines, err := recurring.CancelDeadlines(e.Ctx, user.ID, today, settings.CancelByDays)
	if err != nil {
		return nil, err
	}
	return web.M{"today": today, "forecastAlerts": alerts, "needsAmount": needsAmount, "cancelDeadlines": deadlines, "dashboard": d}, nil
}

// markChecked is "No new transactions": the account is up to date although nothing was imported.
func markChecked(e *web.Event) (any, error) {
	const action = "markChecked"
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	p := form.Parse(f)
	accountID := form.ID(p, "accountId")
	if !p.OK() {
		return web.Fail(400, jsonx.Object{{Key: "action", Value: action}, {Key: "errors", Value: p.Errors()}})
	}
	if _, err := ledger.MarkAccountChecked(e.Ctx, user.ID, accountID, clock.Now()); err != nil {
		return web.LedgerFailure(action, err, nil)
	}
	return web.Done(action, nil), nil
}
