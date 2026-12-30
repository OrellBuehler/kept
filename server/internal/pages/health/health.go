// Package health answers the health costs page.
package health

import (
	"regexp"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/health"
	"github.com/OrellBuehler/kept/server/internal/web"
)

var (
	yearPattern     = regexp.MustCompile(`^(19|20|21)\d{2}$`)
	personFields    = []string{"id", "name", "birthYear", "year", "franchise"}
	costFields      = []string{"personId", "billId", "treatmentDate", "provider", "amount", "coverage", "payer", "submittedOn", "note"}
	statementFields = []string{"id", "franchisePart", "coPayment", "notCovered", "refundTransactionId", "refunded"}
)

type costUpdate struct {
	ID    string
	Input health.CostInput
}

func parseID(p *form.Parser) string { return form.ID(p, "id") }

func load(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	today := clock.Today()
	text, bill := e.Query("year"), e.Query("bill")
	if !yearPattern.MatchString(text) {
		text = today[:4]
		if bill != "" {
			date, err := health.TreatmentOfBill(e.Ctx, user.ID, bill)
			if err != nil {
				return nil, err
			}
			if date != nil {
				text = (*date)[:4]
			}
		}
	}
	year, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return nil, err
	}
	current, err := strconv.ParseInt(today[:4], 10, 64)
	if err != nil {
		return nil, err
	}
	o, err := health.Load(e.Ctx, user.ID, year, current, bill)
	return web.M{"today": today, "currentYear": current, "year": o.Year, "years": o.Years, "people": o.People, "costs": o.Costs,
		"bills": o.Bills, "payments": o.Payments, "open": o.Open}, err
}

// byID is an action on the one record its form names.
func byID(name string, run func(e *web.Event, userID, id string) error) web.Action {
	return web.FormAction(name, []string{"id"}, parseID, func(e *web.Event, userID, id string) (web.M, error) { return nil, run(e, userID, id) })
}

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/health",
		Load:  load,
		Actions: map[string]web.Action{
			"savePerson": web.FormAction("savePerson", personFields, health.ParsePerson,
				func(e *web.Event, userID string, in health.PersonInput) (web.M, error) {
					return nil, health.SavePerson(e.Ctx, userID, in)
				}),
			"deletePerson": byID("deletePerson", func(e *web.Event, userID, id string) error { return health.DeletePerson(e.Ctx, userID, id) }),
			"createCost": web.FormAction("createCost", costFields, health.ParseCost,
				func(e *web.Event, userID string, in health.CostInput) (web.M, error) {
					_, err := health.CreateCost(e.Ctx, userID, in)
					return nil, err
				}),
			"updateCost": web.FormAction("updateCost", append([]string{"id"}, costFields...),
				func(p *form.Parser) costUpdate {
					in := health.ParseCost(p)
					return costUpdate{parseID(p), in}
				},
				func(e *web.Event, userID string, in costUpdate) (web.M, error) {
					return nil, health.UpdateCost(e.Ctx, userID, in.ID, in.Input)
				}),
			"deleteCost":    byID("deleteCost", func(e *web.Event, userID, id string) error { return health.DeleteCost(e.Ctx, userID, id) }),
			"markSubmitted": byID("markSubmitted", func(e *web.Event, userID, id string) error { return health.MarkSubmitted(e.Ctx, userID, id) }),
			"setStatement": web.FormAction("setStatement", statementFields, health.ParseStatement,
				func(e *web.Event, userID string, in health.StatementInput) (web.M, error) {
					return nil, health.SetStatement(e.Ctx, userID, in)
				}),
			"removeStatement": byID("removeStatement", func(e *web.Event, userID, id string) error { return health.RemoveStatement(e.Ctx, userID, id) }),
		},
	})
}
