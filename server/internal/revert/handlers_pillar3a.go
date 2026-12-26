package revert

import (
	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/pillar3a"
)

func findPortfolio(c *revertCtx, id string) (*model.Portfolio, error) {
	return db.First[model.Portfolio](c, "SELECT "+db.Cols[model.Portfolio]("")+" FROM portfolios WHERE user_id = ? AND id = ? LIMIT 1", c.userID, id)
}

// requirePortfolio is the portfolio an entry's value or contribution belongs to.
func requirePortfolio(c *revertCtx, id string) (*model.Portfolio, error) {
	found, err := findPortfolio(c, id)
	if err == nil && found == nil {
		err = conflict("The portfolio no longer exists. Undo its deletion first.")
	}
	return found, err
}

// --- portfolios -----------------------------------------------------------

func portfolioState(c *revertCtx, id string) (*state, error) {
	p, err := findPortfolio(c, id)
	if err != nil || p == nil {
		return nil, err
	}
	row := pillar3a.PortfolioRow{ID: p.ID, AccountID: p.AccountID, Name: p.Name, Number: p.Number, Strategy: p.Strategy,
		DepositReference: p.DepositReference, OpenedOn: p.OpenedOn, ClosedOn: p.ClosedOn, CloseReason: p.CloseReason, SortOrder: p.SortOrder}
	deleted := pillar3a.PortfolioFields(row)
	deleted["createdAt"] = p.CreatedAt.Ms()
	return &state{p.ID, pillar3a.PortfolioFields(row), deleted, &p.Name}, nil
}

func portfolioValues(s *Snapshot) db.Values {
	return db.Values{
		"name": s.str("name"), "number": s.strPtr("number"), "strategy": s.strPtr("strategy"),
		"deposit_reference": s.strPtr("depositReference"), "opened_on": s.strPtr("openedOn"), "closed_on": s.strPtr("closedOn"),
		"close_reason": s.strPtr("closeReason"), "sort_order": s.num("sortOrder"),
	}
}

var portfolioEntity = entity{
	what: "The portfolio",
	find: func(c *revertCtx) (*state, error) { return portfolioState(c, c.entry.EntityID) },
	remove: func(c *revertCtx, current *state) error {
		_, err := pillar3a.DeletePortfolioInTx(c, c.userID, current.id)
		return err
	},
	update: func(c *revertCtx, current *state, values *Snapshot) (*state, error) {
		next, err := asSnapshot(values.over(current.fields))
		if err != nil {
			return nil, err
		}
		if values.has("depositReference") {
			accountID, _ := current.fields["accountId"].(string)
			depositIBAN, err := pillar3a.AssertPillar3aAccount(c, c.userID, accountID)
			if err != nil {
				return nil, err
			}
			if err := pillar3a.AssertReference(c, c.userID, depositIBAN, next.strPtr("depositReference"), current.id); err != nil {
				return nil, err
			}
		}
		if err := pillar3a.AssertDates(next.strPtr("openedOn"), next.strPtr("closedOn")); err != nil {
			return nil, err
		}
		if _, err := db.Update(c, "portfolios", portfolioValues(next), "user_id = ? AND id = ?", c.userID, current.id); err != nil {
			return nil, err
		}
		return portfolioState(c, current.id)
	},
	restore: func(c *revertCtx, saved *Snapshot) (*state, error) {
		accountID := saved.str("accountId")
		depositIBAN, err := pillar3a.AssertPillar3aAccount(c, c.userID, accountID)
		if err != nil {
			return nil, err
		}
		if err := pillar3a.AssertReference(c, c.userID, depositIBAN, saved.strPtr("depositReference"), ""); err != nil {
			return nil, err
		}
		v := portfolioValues(saved)
		v["id"], v["user_id"], v["account_id"] = c.entry.EntityID, c.userID, accountID
		keep(v, saved, "createdAt")
		if _, err := db.Insert(c, "portfolios", v); err != nil {
			return nil, err
		}
		return portfolioState(c, c.entry.EntityID)
	},
	// Closing and reopening are the two updates with a verb of their own.
	action: func(op string, fields audit.Snapshot) string {
		if op != audit.Update {
			return ""
		}
		for k := range fields {
			if k != "closedOn" && k != "closeReason" {
				return ""
			}
		}
		if v, ok := fields["closedOn"]; ok && v == nil {
			return "portfolio.reopen"
		}
		return "portfolio.close"
	},
}

// --- values ---------------------------------------------------------------

func valueState(c *revertCtx, id string) (*state, error) {
	v, err := pillar3a.FindValue(c, c.userID, id)
	if err != nil || v == nil {
		return nil, err
	}
	view := pillar3a.ValueView{ID: v.ID, PortfolioID: v.PortfolioID, Date: v.Date, Amount: v.Amount, Gain: v.Gain, GainBps: v.GainBps, Note: v.Note}
	deleted := pillar3a.ValueFields(view)
	deleted["createdAt"] = v.CreatedAt.Ms()
	return &state{v.ID, pillar3a.ValueFields(view), deleted, audit.DatedSummary(v.PortfolioName, v.Date)}, nil
}

func valueValues(s *Snapshot) db.Values {
	return db.Values{"amount": s.num("amount"), "gain": s.Get("gain"), "gain_bps": s.Get("gainBps"), "note": s.strPtr("note")}
}

var valueEntity = entity{
	what: "The portfolio value",
	find: func(c *revertCtx) (*state, error) { return valueState(c, c.entry.EntityID) },
	remove: func(c *revertCtx, current *state) error {
		_, err := db.Delete(c, "portfolio_values", "user_id = ? AND id = ?", c.userID, current.id)
		return err
	},
	update: func(c *revertCtx, current *state, values *Snapshot) (*state, error) {
		next, err := asSnapshot(values.over(current.fields))
		if err != nil {
			return nil, err
		}
		if _, err := db.Update(c, "portfolio_values", valueValues(next), "user_id = ? AND id = ?", c.userID, current.id); err != nil {
			return nil, err
		}
		return valueState(c, current.id)
	},
	restore: func(c *revertCtx, saved *Snapshot) (*state, error) {
		portfolioID, date := saved.str("portfolioId"), saved.str("date")
		portfolio, err := requirePortfolio(c, portfolioID)
		if err != nil {
			return nil, err
		}
		if portfolio.ClosedOn != nil && date >= *portfolio.ClosedOn {
			return nil, conflict("The portfolio is closed now and takes no value on this date.")
		}
		taken, err := db.First[string](c, "SELECT id FROM portfolio_values WHERE user_id = ? AND portfolio_id = ? AND date = ? LIMIT 1", c.userID, portfolioID, date)
		if err != nil {
			return nil, err
		}
		if taken != nil {
			return nil, conflict("A value was entered for this date again since.")
		}
		v := valueValues(saved)
		v["id"], v["user_id"], v["portfolio_id"], v["date"] = c.entry.EntityID, c.userID, portfolioID, date
		keep(v, saved, "createdAt")
		if _, err := db.Insert(c, "portfolio_values", v); err != nil {
			return nil, err
		}
		return valueState(c, c.entry.EntityID)
	},
}

// --- contributions --------------------------------------------------------

func contributionState(s pillar3a.Stored) *state {
	deleted := pillar3a.ContributionFields(s.Row, s.GapYears)
	deleted["createdAt"] = s.Row.CreatedAt.Ms()
	return &state{s.Row.ID, pillar3a.ContributionFields(s.Row, s.GapYears), deleted, audit.DatedSummary(s.PortfolioName, s.Row.Date)}
}

// contributionSpec is the write that gives a contribution the values of s.
func contributionSpec(c *revertCtx, s *Snapshot, existingID string) (pillar3a.Spec, error) {
	spec, err := into[pillar3a.Spec](s.values())
	if err != nil {
		return spec, err
	}
	spec.ExistingID = existingID
	if spec.TransactionID != nil {
		// The details of a payment: its portfolio and amount come from the payment.
		detected, err := pillar3a.DetectedContributions(c, c.userID)
		if err != nil {
			return spec, err
		}
		found := false
		for _, d := range detected {
			if d.TransactionID == *spec.TransactionID {
				spec.PortfolioID, spec.Amount, found = d.PortfolioID, d.Amount, true
				break
			}
		}
		if !found {
			return spec, conflict("The payment is no longer seen as a 3a payment.")
		}
	}
	_, err = requirePortfolio(c, spec.PortfolioID)
	return spec, err
}

var contributionEntity = entity{
	what: "The contribution",
	find: func(c *revertCtx) (*state, error) {
		found, err := pillar3a.FindContribution(c, c.userID, pillar3a.Target{ID: c.entry.EntityID})
		if err != nil || found == nil {
			return nil, err
		}
		return contributionState(*found), nil
	},
	remove: func(c *revertCtx, current *state) error {
		_, err := pillar3a.DeleteContributionInTx(c, c.userID, pillar3a.Target{ID: current.id}, clock.Today())
		return err
	},
	update: func(c *revertCtx, current *state, values *Snapshot) (*state, error) {
		next, err := asSnapshot(values.over(current.fields))
		if err != nil {
			return nil, err
		}
		spec, err := contributionSpec(c, next, current.id)
		if err != nil {
			return nil, err
		}
		_, after, _, err := pillar3a.SaveContributionInTx(c, c.userID, spec, clock.Today(), pillar3a.Kept{})
		if err != nil {
			return nil, err
		}
		return contributionState(after), nil
	},
	restore: func(c *revertCtx, saved *Snapshot) (*state, error) {
		if transactionID := saved.strPtr("transactionId"); transactionID != nil {
			found, err := pillar3a.FindContribution(c, c.userID, pillar3a.Target{TransactionID: *transactionID})
			if err != nil {
				return nil, err
			}
			if found != nil {
				return nil, conflict("Details were entered for this payment again since.")
			}
		}
		spec, err := contributionSpec(c, saved, "")
		if err != nil {
			return nil, err
		}
		kept := pillar3a.Kept{ID: c.entry.EntityID}
		if v, ok := saved.Get("createdAt").(int64); ok {
			kept.CreatedAt = new(db.Instant(v))
		}
		_, after, _, err := pillar3a.SaveContributionInTx(c, c.userID, spec, clock.Today(), kept)
		if err != nil {
			return nil, err
		}
		return contributionState(after), nil
	},
	action: func(op string, fields audit.Snapshot) string {
		if op == audit.Create && fields["transactionId"] != nil {
			return "pillar3a_contribution.annotate"
		}
		return ""
	},
}
