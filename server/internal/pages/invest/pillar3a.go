package invest

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/holdings"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/pillar3a"
	"github.com/OrellBuehler/kept/server/internal/web"
)

var (
	manualFields = []string{"date", "kind", "gapYears", "note", "portfolioId", "amount"}
	targetFields = []string{"contributionId", "transactionId"}
)

func loadPillar3a(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	today := clock.Today()
	overview, err := holdings.Pillar3aOverview(e.Ctx, user.ID, today)
	if err != nil {
		return nil, err
	}
	contributions, err := pillar3a.ListContributions(e.Ctx, user.ID, pillar3a.ListOptions{})
	if err != nil {
		return nil, err
	}
	performance, err := pillar3a.PortfolioPerformance(e.Ctx, user.ID, today)
	if err != nil {
		return nil, err
	}
	list, err := ledger.ListAccounts(e.Ctx, user.ID, today)
	if err != nil {
		return nil, err
	}
	accounts := []ledger.AccountName{}
	for _, a := range list {
		if a.Type == "pillar_3a" {
			accounts = append(accounts, ledger.AccountName{ID: a.ID, Name: a.Name, Archived: a.Archived})
		}
	}
	return web.M{"today": today, "overview": overview, "contributions": contributions, "performance": performance, "accounts": accounts}, nil
}

// target is the contribution a form names: a detected payment by its
// transaction, any other by its own id.
func target(s submitted) (pillar3a.Target, error) {
	if s.form.Has("transactionId") {
		id, err := parse(s, idField("transactionId"))
		return pillar3a.Target{TransactionID: id}, err
	}
	id, err := parse(s, idField("contributionId"))
	return pillar3a.Target{ID: id}, err
}

func updateContribution(e *web.Event) (any, error) {
	s, err := read(e, "updateContribution", append(slices.Clone(targetFields), manualFields...)...)
	if err != nil {
		return nil, err
	}
	t, err := target(s)
	if err != nil {
		return nil, err
	}
	var saved pillar3a.Saved
	if s.form.Has("transactionId") {
		in, refused := parse(s, pillar3a.ParseDetails)
		if refused != nil {
			return nil, refused
		}
		saved, err = pillar3a.UpdateDetectedContribution(e.Ctx, s.userID, t.TransactionID, in, clock.Today())
	} else {
		in, refused := parse(s, pillar3a.ParseManual)
		if refused != nil {
			return nil, refused
		}
		saved, err = pillar3a.UpdateManualContribution(e.Ctx, s.userID, t.ID, in, clock.Today())
	}
	return s.done(web.M{"warnings": saved.Warnings}, err)
}

func deleteContribution(e *web.Event) (any, error) {
	s, err := read(e, "deleteContribution", targetFields...)
	if err != nil {
		return nil, err
	}
	t, err := target(s)
	if err != nil {
		return nil, err
	}
	return s.done(nil, pillar3a.DeleteContribution(e.Ctx, s.userID, t, ""))
}

const invalidBuyInCheck = "Invalid buy-in check request."

// buyInCheck is the live preview of the buy-in rules for the contribution dialog.
func buyInCheck(e *web.Event) (*web.Response, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	query := e.URL.Query()
	key, date := query.Get("key"), js.Trim(query.Get("date"))
	var years []int
	for _, part := range strings.Split(query.Get("gapYears"), ",") {
		if js.Trim(part) == "" {
			continue
		}
		n, err := strconv.ParseFloat(js.Trim(part), 64)
		if err != nil || n != math.Trunc(n) || n < 1990 || n > 2200 {
			return nil, web.NewError(400, invalidBuyInCheck)
		}
		years = append(years, int(n))
	}
	if js.Len(key) > 100 || !form.IsDate(date) || len(years) > 20 {
		return nil, web.NewError(400, invalidBuyInCheck)
	}
	amount, problem := form.ParseMoney(query.Get("amount"), pillar3a.Currency)
	if problem != "" || amount <= 0 {
		return web.JSON(200, jsonx.Object{{Key: "errors", Value: []string{}}, {Key: "warnings", Value: []string{}}}), nil
	}
	check, err := pillar3a.CheckBuyIn(e.Ctx, user.ID, pillar3a.BuyInQuery{Key: key, Date: date, Amount: amount, GapYears: years}, clock.Today())
	if err != nil {
		return nil, err
	}
	return web.JSON(200, check), nil
}

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/pillar-3a",
		App:   "pillar-3a",
		Load:  loadPillar3a,
		Actions: map[string]web.Action{
			"setYear": web.FormAction("setYear", []string{"year", "deduction", "earnedIncome"}, pillar3a.ParseYearSetting,
				func(e *web.Event, userID string, in pillar3a.YearSetting) (web.M, error) {
					_, err := pillar3a.SetYearSetting(e.Ctx, userID, in)
					return web.M{"year": in.Year}, err
				}),
			"addContribution": web.FormAction("addContribution", manualFields, pillar3a.ParseManual,
				func(e *web.Event, userID string, in pillar3a.ManualInput) (web.M, error) {
					saved, err := pillar3a.AddManualContribution(e.Ctx, userID, in, clock.Today())
					return web.M{"warnings": saved.Warnings}, err
				}),
			"updateContribution": updateContribution,
			"deleteContribution": deleteContribution,
		},
	})
	web.RegisterEndpoint(web.Endpoint{
		Route:   "api/pillar-3a/buy-in-check",
		App:     "pillar-3a/buy-in-check",
		Methods: map[string]web.Handler{"GET": buyInCheck},
	})
}
