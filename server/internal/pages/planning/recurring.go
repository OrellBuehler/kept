// Package planning answers the pages for recurring payments, taxes and the pension.
package planning

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/notifications"
	"github.com/OrellBuehler/kept/server/internal/recurring"
	"github.com/OrellBuehler/kept/server/internal/web"
)

type seriesEdit struct {
	ID    string
	Input recurring.SeriesEditInput
}

func seriesAction(name string, run func(ctx context.Context, userID, id string) error) web.Action {
	return web.FormAction(name, []string{"id"}, func(p *form.Parser) string { return form.ID(p, "id") },
		func(e *web.Event, userID, id string) (web.M, error) { return nil, run(e.Ctx, userID, id) })
}

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/recurring",
		App:   "recurring",
		Load: func(e *web.Event) (any, error) {
			user, err := e.RequireUser()
			if err != nil {
				return nil, err
			}
			if err := recurring.SyncRecurring(e.Ctx, user.ID); err != nil {
				return nil, err
			}
			series, err := recurring.ListRecurring(e.Ctx, user.ID, clock.Today())
			if err != nil {
				return nil, err
			}
			settings, err := notifications.GetSettings(e.Ctx, user.ID)
			if err != nil {
				return nil, err
			}
			// The apps also tell by cancelByDays that this server takes a cancel-by date.
			return web.M{"series": series, "totals": recurring.RecurringTotals(series), "cancelByDays": settings.CancelByDays}, nil
		},
		Actions: map[string]web.Action{
			"confirm": seriesAction("confirm", recurring.ConfirmSeries),
			"dismiss": seriesAction("dismiss", recurring.DismissSeries),
			"restore": seriesAction("restore", recurring.RestoreSeries),
			"edit": web.FormAction("edit", []string{"id", "name", "cadence", "amount", "cancelBy"},
				func(p *form.Parser) seriesEdit {
					in := recurring.ParseSeriesEdit(p)
					return seriesEdit{form.ID(p, "id"), in}
				},
				func(e *web.Event, userID string, in seriesEdit) (web.M, error) {
					return nil, recurring.EditSeries(e.Ctx, userID, in.ID, in.Input)
				}),
		},
	})
}
