// Package invest answers the investments, pillar 3a and savings goals pages.
package invest

import (
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/goals"
	"github.com/OrellBuehler/kept/server/internal/web"
)

var goalFields = []string{"name", "accountId", "target", "targetDate"}

type goalUpdate struct {
	ID    string
	Input goals.Input
}

func parseID(p *form.Parser) string { return form.ID(p, "id") }

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/goals",
		App:   "goals",
		Load: func(e *web.Event) (any, error) {
			user, err := e.RequireUser()
			if err != nil {
				return nil, err
			}
			today := clock.Today()
			o, err := goals.GoalsOverview(e.Ctx, user.ID, today)
			return web.M{"today": today, "goals": o.Goals, "accounts": o.Accounts}, err
		},
		Actions: map[string]web.Action{
			"create": web.FormAction("create", goalFields, goals.Parse,
				func(e *web.Event, userID string, in goals.Input) (web.M, error) {
					_, err := goals.CreateGoal(e.Ctx, userID, in, "")
					return nil, err
				}),
			"update": web.FormAction("update", append([]string{"id"}, goalFields...),
				func(p *form.Parser) goalUpdate {
					in := goals.Parse(p)
					return goalUpdate{parseID(p), in}
				},
				func(e *web.Event, userID string, in goalUpdate) (web.M, error) {
					return nil, goals.UpdateGoal(e.Ctx, userID, in.ID, in.Input, "")
				}),
			"delete": web.FormAction("delete", []string{"id"}, parseID,
				func(e *web.Event, userID string, id string) (web.M, error) {
					return nil, goals.DeleteGoal(e.Ctx, userID, id)
				}),
		},
	})
}
