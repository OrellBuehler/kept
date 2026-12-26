package home

import (
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/forecast"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/recurring"
	"github.com/OrellBuehler/kept/server/internal/web"
)

type plannedRow struct {
	forecast.PlannedItemView
	// Over: its date has passed and it no longer counts.
	Over bool `json:"over"`
}

func loadForecast(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	today := clock.Today()
	days := forecast.ParseHorizon(e.Query("days"))
	view, err := forecast.Load(e.Ctx, user.ID, today, days)
	if err != nil {
		return nil, err
	}
	expected := jsonx.Set{}
	for _, i := range view.Items {
		if i.Source == forecast.PlannedSource {
			expected.Add(*i.Ref)
		}
	}
	series, err := recurring.ListRecurring(e.Ctx, user.ID, today)
	if err != nil {
		return nil, err
	}
	// Detected recurring payments that wait for a decision, so they do not count.
	suggested := 0
	for _, s := range series {
		if s.Status == recurring.Suggested && !s.AccountClosed {
			suggested++
		}
	}
	items, err := forecast.ListPlannedItems(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	planned := make([]plannedRow, len(items))
	for i, p := range items {
		planned[i] = plannedRow{p, p.Date < today && !expected.Has(p.ID)}
	}
	settings, err := forecast.ListAccountSettings(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	return web.M{"today": today, "days": days, "horizons": forecast.Horizons, "forecast": view,
		"suggestedRecurring": suggested, "planned": planned, "settings": settings}, nil
}

var (
	plannedFields  = []string{"label", "date", "direction", "amount", "accountId", "currency"}
	settingsFields = []string{"accountId", "threshold", "defaultPayment"}
)

type plannedUpdate struct {
	forecast.PlannedItemInput
	ID string
}

var forecastActions = map[string]web.Action{
	"createPlanned": web.FormAction("createPlanned", plannedFields, forecast.ParsePlannedItem,
		func(e *web.Event, userID string, in forecast.PlannedItemInput) (web.M, error) {
			_, err := forecast.CreatePlannedItem(e.Ctx, userID, in)
			return nil, err
		}),
	"updatePlanned": web.FormAction("updatePlanned", append([]string{"id"}, plannedFields...),
		func(p *form.Parser) plannedUpdate {
			return plannedUpdate{forecast.ParsePlannedItem(p), form.ID(p, "id")}
		},
		func(e *web.Event, userID string, in plannedUpdate) (web.M, error) {
			_, err := forecast.UpdatePlannedItem(e.Ctx, userID, in.ID, in.PlannedItemInput)
			return nil, err
		}),
	"deletePlanned": web.FormAction("deletePlanned", []string{"id"},
		func(p *form.Parser) string { return form.ID(p, "id") },
		func(e *web.Event, userID, id string) (web.M, error) {
			return nil, forecast.DeletePlannedItem(e.Ctx, userID, id)
		}),
	"saveSettings": web.FormAction("saveSettings", settingsFields, forecast.ParseAccountSettings,
		func(e *web.Event, userID string, in forecast.AccountSettingsInput) (web.M, error) {
			return nil, forecast.SaveAccountSettings(e.Ctx, userID, in)
		}),
}
