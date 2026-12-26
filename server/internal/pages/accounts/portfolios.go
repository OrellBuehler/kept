package accounts

import (
	"slices"

	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/pillar3a"
	"github.com/OrellBuehler/kept/server/internal/web"
)

var portfolioFields = []string{"name", "number", "strategy", "depositReference", "openedOn", "sortOrder"}

func ownedPortfolio(s submission, id string) (pillar3a.PortfolioView, error) {
	return findOwned("Portfolio", s.account.ID, pillar3a.GetPortfolio, func(p pillar3a.PortfolioView) string { return p.AccountID })(s.e, s.userID, id)
}

// onPortfolio names one of the account's portfolios in its form and runs on it.
func onPortfolio(name string, fields []string, run func(s submission, existing pillar3a.PortfolioView) (refused form.Errors, err error)) web.Action {
	return onAccount(func(s submission) (any, error) {
		values := s.form.Values(fields...)
		id, problems := parsed(s.form, one("portfolioId"))
		if problems != nil {
			return web.Refuse(name, problems, values)
		}
		existing, err := ownedPortfolio(s, id)
		if err != nil {
			return nil, err
		}
		refused, err := run(s, existing)
		if refused != nil {
			return web.Refuse(name, refused, values)
		}
		return outcome(name, err, values, web.M{"id": existing.ID})
	})
}

func addPortfolio(s submission) (any, error) {
	const action = "addPortfolio"
	values := s.form.Values(portfolioFields...)
	in, problems := parsed(s.form, pillar3a.ParsePortfolio)
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	created, err := pillar3a.CreatePortfolio(s.e.Ctx, s.userID, s.account.ID, in)
	if err != nil {
		return web.LedgerFailure(action, err, values)
	}
	return done(action, web.M{"id": created.ID})
}

func setPortfolioValues(s submission) (any, error) {
	const action = "setPortfolioValues"
	values := web.M{}
	for _, entry := range s.form.Entries {
		if entry.File == nil {
			values[entry.Name] = entry.Value
		}
	}
	in, problems := pillar3a.ParseValuesForm(s.form)
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	// SetValues rejects portfolios of another account as not found.
	if _, err := pillar3a.SetValues(s.e.Ctx, s.userID, s.account.ID, in.Date, in.Entries, in.Note); err != nil {
		return web.LedgerFailure(action, err, values)
	}
	return done(action, nil)
}

func deletePortfolioValue(s submission) (any, error) {
	const action = "deletePortfolioValue"
	values := s.form.Values("portfolioId", "valueId")
	ids, problems := parsed(s.form, two("portfolioId", "valueId"))
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	portfolio, err := ownedPortfolio(s, ids[0])
	if err != nil {
		return nil, err
	}
	list, err := pillar3a.ListValues(s.e.Ctx, s.userID, portfolio.ID)
	if err != nil {
		return nil, web.OrNotFound(err)
	}
	if !slices.ContainsFunc(list, func(v pillar3a.ValueView) bool { return v.ID == ids[1] }) {
		return web.Error(404, "Value not found.")
	}
	if err := pillar3a.DeleteValue(s.e.Ctx, s.userID, ids[1]); err != nil {
		return web.LedgerFailure(action, err, values)
	}
	return done(action, nil)
}

var portfolioActions = map[string]web.Action{
	"addPortfolio": onAccount(addPortfolio),
	"updatePortfolio": onPortfolio("updatePortfolio", append([]string{"portfolioId"}, portfolioFields...),
		func(s submission, existing pillar3a.PortfolioView) (form.Errors, error) {
			in, problems := parsed(s.form, pillar3a.ParsePortfolio)
			if problems != nil {
				return problems, nil
			}
			_, err := pillar3a.UpdatePortfolio(s.e.Ctx, s.userID, existing.ID, in)
			return nil, err
		}),
	"closePortfolio": onPortfolio("closePortfolio", []string{"portfolioId", "closedOn", "closeReason"},
		func(s submission, existing pillar3a.PortfolioView) (form.Errors, error) {
			in, problems := parsed(s.form, pillar3a.ParseClose)
			if problems != nil {
				return problems, nil
			}
			_, err := pillar3a.ClosePortfolio(s.e.Ctx, s.userID, existing.ID, in)
			return nil, err
		}),
	"reopenPortfolio": onPortfolio("reopenPortfolio", []string{"portfolioId"},
		func(s submission, existing pillar3a.PortfolioView) (form.Errors, error) {
			_, err := pillar3a.ReopenPortfolio(s.e.Ctx, s.userID, existing.ID)
			return nil, err
		}),
	"deletePortfolio": onPortfolio("deletePortfolio", []string{"portfolioId"},
		func(s submission, existing pillar3a.PortfolioView) (form.Errors, error) {
			return nil, pillar3a.DeletePortfolio(s.e.Ctx, s.userID, existing.ID)
		}),
	"setPortfolioValues":   onAccount(setPortfolioValues),
	"deletePortfolioValue": onAccount(deletePortfolioValue),
}
