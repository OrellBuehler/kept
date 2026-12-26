// Package home answers the signed-in layout, the dashboard, the forecast, the
// year in review, the search and the reminders of the apps.
package home

import (
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/dashboard"
	"github.com/OrellBuehler/kept/server/internal/preferences"
	"github.com/OrellBuehler/kept/server/internal/web"
)

const (
	navCookie     = "kept-nav-open"
	sidebarCookie = "sidebar:state"
)

var navGroups = []string{"planning", "wealth", "year-end"}

func layout(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	overdue, err := dashboard.OverdueBillCount(e.Ctx, user.ID, clock.Today())
	if err != nil {
		return nil, err
	}
	prefs, err := preferences.Get(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	cookie, _ := e.Cookies.Get(navCookie)
	open := strings.Split(cookie, ".")
	navOpen := []string{}
	for _, group := range navGroups {
		if slices.Contains(open, group) {
			navOpen = append(navOpen, group)
		}
	}
	sidebar, _ := e.Cookies.Get(sidebarCookie)
	return web.M{"user": user, "overdueBills": overdue, "preferences": prefs, "navOpen": navOpen, "sidebarOpen": sidebar != "false"}, nil
}
