package home

import (
	"slices"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/reminders"
	"github.com/OrellBuehler/kept/server/internal/review"
	"github.com/OrellBuehler/kept/server/internal/search"
	"github.com/OrellBuehler/kept/server/internal/web"
)

func loadReview(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	today := clock.Today()
	years, err := review.ReviewYears(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	year, ok := review.ParseYear(e.Query("year"), today)
	if !ok {
		year = review.DefaultReviewYear(today, years)
	}
	current, _ := strconv.Atoi(today[:4])
	first := year
	if len(years) > 0 {
		first = min(slices.Min(years), year)
	}
	report, err := review.YearReview(e.Ctx, user.ID, review.Options{Year: year, Today: today})
	if err != nil {
		return nil, err
	}
	return web.M{"year": year, "currentYear": current, "firstYear": first, "review": report}, nil
}

type searchData struct {
	search.Results
	Categories []ledger.CategoryView `json:"categories"`
}

func loadSearch(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	results, err := search.Everything(e.Ctx, user.ID, e.Query("q"))
	if err != nil {
		return nil, err
	}
	out := searchData{*results, []ledger.CategoryView{}}
	if results.Payments.Total > 0 {
		if out.Categories, err = ledger.ListCategories(e.Ctx, user.ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// getReminders is what the device should notify about: polled in the background, shown as local notifications.
func getReminders(e *web.Event) (*web.Response, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	p := form.ParseQuery(e.URL.Query())
	q := reminders.ParseQuery(p)
	if !p.OK() {
		issue := p.Issues()[0]
		return web.Message(400, "Invalid "+issue.Path+": "+issue.Message), nil
	}
	out, err := reminders.Get(e.Ctx, user.ID, q, clock.Now())
	if err != nil {
		return nil, err
	}
	return web.JSON(200, out), nil
}

// getSearchIndex is the names a phone puts into its own search index.
func getSearchIndex(e *web.Event) (*web.Response, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	index, err := search.DeviceIndex(e.Ctx, user.ID, clock.Today())
	if err != nil {
		return nil, err
	}
	return web.JSON(200, index), nil
}

func init() {
	web.RegisterLayout(layout)
	web.RegisterPage(web.Page{Route: "(app)", App: "dashboard", Load: loadDashboard,
		Actions: map[string]web.Action{"markChecked": markChecked}})
	web.RegisterPage(web.Page{Route: "(app)/forecast", App: "forecast", Load: loadForecast, Actions: forecastActions})
	web.RegisterPage(web.Page{Route: "(app)/review", App: "review", Load: loadReview})
	web.RegisterPage(web.Page{Route: "(app)/search", Load: loadSearch})
	web.RegisterPage(web.Page{Route: "(app)/settings", Load: func(e *web.Event) (any, error) {
		if _, err := e.RequireUser(); err != nil {
			return nil, err
		}
		return web.Redirect(303, "/settings/account")
	}})
	web.RegisterEndpoint(web.Endpoint{Route: "api/app/v1/reminders", Methods: map[string]web.Handler{"GET": getReminders}})
	web.RegisterEndpoint(web.Endpoint{Route: "api/search-index", App: "search-index", Methods: map[string]web.Handler{"GET": getSearchIndex}})
}
