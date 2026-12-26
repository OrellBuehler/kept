package planning

import (
	"context"
	"slices"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/holdings"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/pillar3a"
	"github.com/OrellBuehler/kept/server/internal/preferences"
	"github.com/OrellBuehler/kept/server/internal/tax"
	"github.com/OrellBuehler/kept/server/internal/web"
)

func defaultCurrency(ctx context.Context, userID, today string) (string, error) {
	accounts, err := ledger.ListAccounts(ctx, userID, today)
	if err != nil {
		return "", err
	}
	if i := slices.IndexFunc(accounts, func(a ledger.AccountView) bool { return !a.Archived }); i >= 0 {
		return accounts[i].Currency, nil
	}
	p, err := preferences.Get(ctx, userID)
	return p.DefaultCurrency, err
}

func loadTaxes(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	today := clock.Today()
	years, err := tax.ListTaxYears(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	currency, err := defaultCurrency(e.Ctx, user.ID, today)
	if err != nil {
		return nil, err
	}
	thisYear, _ := strconv.Atoi(today[:4])
	return web.M{"years": years, "defaultYear": thisYear - 1, "defaultCurrency": currency}, nil
}

func createTaxYear(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	values := f.Values(tax.YearFormFields...)
	p := form.Parse(f)
	in := tax.ParseTaxYear(p)
	if !p.OK() {
		return web.Refuse("create", p.Errors(), values)
	}
	if _, err := tax.UpsertTaxYear(e.Ctx, user.ID, in); err != nil {
		return web.LedgerFailure("create", err, values)
	}
	return web.Redirect(303, "/taxes/"+strconv.FormatInt(in.Year, 10))
}

// yearOf is the signed-in user and the year of the route.
func yearOf(e *web.Event) (userID string, year int64, err error) {
	user, err := e.RequireUser()
	if err != nil {
		return "", 0, err
	}
	year, ok := tax.ParseYearParam(e.Params["year"])
	if !ok {
		return "", 0, web.NewError(404, "Tax year not found.")
	}
	return user.ID, year, nil
}

func reconciliation(ctx context.Context, userID string, year int64) (*tax.Reconciliation, error) {
	r, err := tax.ReconcileYear(ctx, userID, year, tax.MatchOptions{})
	if err == nil && r == nil {
		err = web.NewError(404, "Tax year not found.")
	}
	return r, err
}

type pillar3aCard struct {
	Limit            *int64 `json:"limit"`
	LimitUnconfirmed bool   `json:"limitUnconfirmed"`
	Ordinary         int64  `json:"ordinary"`
	BuyIn            int64  `json:"buyIn"`
	Deductible       int64  `json:"deductible"`
	Excluded         int64  `json:"excluded"`
}

// cardOf is nil when the user does not track pillar 3a at all.
func cardOf(ctx context.Context, userID string, year int, deductions *tax.DeductionSummary) (*pillar3aCard, error) {
	overview, err := holdings.Pillar3aOverview(ctx, userID, clock.Today())
	if err != nil {
		return nil, err
	}
	card := &pillar3aCard{}
	for _, t := range deductions.Totals {
		if t.Type == "pillar_3a" && t.Currency == pillar3a.Currency {
			card.Deductible = t.Total
			break
		}
	}
	for _, l := range deductions.Excluded {
		if l.Type == "pillar_3a" && l.Currency == pillar3a.Currency {
			card.Excluded += l.Amount
		}
	}
	if len(overview.Portfolios) == 0 && card.Deductible == 0 {
		return nil, nil
	}
	for _, y := range overview.Years {
		if y.Year == year {
			card.Limit, card.LimitUnconfirmed, card.Ordinary, card.BuyIn = &y.Limit, y.LimitUnconfirmed, y.Ordinary, y.BuyIn
			break
		}
	}
	return card, nil
}

func loadTaxYear(e *web.Event) (any, error) {
	userID, year, err := yearOf(e)
	if err != nil {
		return nil, err
	}
	r, err := reconciliation(e.Ctx, userID, year)
	if err != nil {
		return nil, err
	}
	taxYear := r.Year.Year
	deductions, err := tax.Deductions(e.Ctx, userID, int(taxYear))
	if err != nil {
		return nil, err
	}
	card, err := cardOf(e.Ctx, userID, int(taxYear), deductions)
	if err != nil {
		return nil, err
	}
	moves, err := tax.CountDeductionYearMoves(e.Ctx, userID, taxYear)
	if err != nil {
		return nil, err
	}
	mappings, err := tax.ListDeductionMappings(e.Ctx, userID)
	if err != nil {
		return nil, err
	}
	return web.M{"reconciliation": r, "deductionMoves": moves, "deductions": deductions, "deductionMappings": mappings, "pillar3a": card}, nil
}

func saveDetails(e *web.Event) (any, error) {
	userID, year, err := yearOf(e)
	if err != nil {
		return nil, err
	}
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	values := f.Values(tax.YearFormFields...)
	p := form.Parse(f)
	in := tax.ParseTaxYear(p)
	if !p.OK() {
		return web.Refuse("saveDetails", p.Errors(), values)
	}
	in.Year = year
	if _, err := tax.UpsertTaxYear(e.Ctx, userID, in); err != nil {
		return web.LedgerFailure("saveDetails", err, values)
	}
	return web.Done("saveDetails", nil), nil
}

func deleteYear(e *web.Event) (any, error) {
	userID, year, err := yearOf(e)
	if err != nil {
		return nil, err
	}
	if err := tax.DeleteTaxYear(e.Ctx, userID, year); err != nil {
		return web.LedgerFailure("deleteYear", err, nil)
	}
	return web.Redirect(303, "/taxes")
}

// creditAction adds or changes a statement line, read in the year's currency.
func creditAction(name string, withID bool) web.Action {
	return func(e *web.Event) (any, error) {
		userID, year, err := yearOf(e)
		if err != nil {
			return nil, err
		}
		current, err := reconciliation(e.Ctx, userID, year)
		if err != nil {
			return nil, err
		}
		f, err := e.Form()
		if err != nil {
			return nil, err
		}
		fields := tax.CreditFormFields
		if withID {
			fields = append([]string{"creditId"}, fields...)
		}
		values := f.Values(fields...)
		var errors form.Errors
		creditID := ""
		if withID {
			p := form.Parse(f)
			creditID = form.ID(p, "creditId")
			errors = p.Errors()
		}
		p := form.Parse(f)
		in := tax.ParseTaxCredit(current.Year.Currency)(p)
		for _, issue := range p.Issues() {
			errors.Add(issue.Path, issue.Message)
		}
		if len(errors) > 0 {
			return web.Refuse(name, errors, values)
		}
		if withID {
			_, err = tax.UpdateTaxCredit(e.Ctx, userID, year, creditID, in)
		} else {
			_, err = tax.AddTaxCredit(e.Ctx, userID, year, in)
		}
		if err != nil {
			return web.LedgerFailure(name, err, values)
		}
		return web.Done(name, nil), nil
	}
}

func idAction(name, field string, run func(e *web.Event, userID, id string) error) web.Action {
	return web.FormAction(name, []string{field}, func(p *form.Parser) string { return form.ID(p, field) },
		func(e *web.Event, userID, id string) (web.M, error) { return nil, run(e, userID, id) })
}

// tagAction marks a transaction as a payment for the year of the route, or takes the mark off.
func tagAction(name string, tag bool) web.Action {
	run := idAction(name, "transactionId", func(e *web.Event, userID, id string) error {
		var year *int64
		if tag {
			_, y, err := yearOf(e)
			if err != nil {
				return err
			}
			year = &y
		}
		return tax.SetTransactionTaxYear(e.Ctx, userID, id, year)
	})
	if !tag {
		return run
	}
	return func(e *web.Event) (any, error) {
		if _, _, err := yearOf(e); err != nil {
			return nil, err
		}
		return run(e)
	}
}

func excludeAction(name string, excluded bool) web.Action {
	return idAction(name, "transactionId", func(e *web.Event, userID, id string) error {
		return tax.SetTransactionDeductionExcluded(e.Ctx, userID, id, excluded)
	})
}

// movesAction settles the payments the deduction-year update moved out of the year.
func movesAction(name string, run func(ctx context.Context, userID string, year int64) (int64, error)) web.Action {
	return func(e *web.Event) (any, error) {
		userID, year, err := yearOf(e)
		if err != nil {
			return nil, err
		}
		if _, err := run(e.Ctx, userID, year); err != nil {
			return nil, err
		}
		return web.Done(name, nil), nil
	}
}

func init() {
	web.RegisterPage(web.Page{
		Route:   "(app)/taxes",
		App:     "taxes",
		Load:    loadTaxes,
		Actions: map[string]web.Action{"create": createTaxYear},
	})
	web.RegisterPage(web.Page{
		Route: "(app)/taxes/[year]",
		App:   "taxes/[year]",
		Load:  loadTaxYear,
		Actions: map[string]web.Action{
			"saveDetails":  saveDetails,
			"deleteYear":   deleteYear,
			"addCredit":    creditAction("addCredit", false),
			"updateCredit": creditAction("updateCredit", true),
			"deleteCredit": idAction("deleteCredit", "creditId", func(e *web.Event, userID, id string) error {
				_, err := tax.DeleteTaxCredit(e.Ctx, userID, id)
				return err
			}),
			"tag":   tagAction("tag", true),
			"untag": tagAction("untag", false),
			"setDeduction": web.FormAction("setDeduction", []string{"categoryId", "deductionType"}, tax.ParseDeductionMapping,
				func(e *web.Event, userID string, in tax.MappingInput) (web.M, error) {
					var deductionType *string
					if in.DeductionType != "" {
						deductionType = &in.DeductionType
					}
					return nil, tax.SetCategoryDeduction(e.Ctx, userID, in.CategoryID, deductionType)
				}),
			"excludeDeduction":      excludeAction("excludeDeduction", true),
			"includeDeduction":      excludeAction("includeDeduction", false),
			"undoDeductionMoves":    movesAction("undoDeductionMoves", tax.UndoDeductionYearMoves),
			"dismissDeductionMoves": movesAction("dismissDeductionMoves", tax.DismissDeductionYearMoves),
		},
	})
}
