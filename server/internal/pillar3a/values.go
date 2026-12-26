package pillar3a

import (
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
)

type ValueView struct {
	ID          string `db:"id" json:"id"`
	PortfolioID string `db:"portfolio_id" json:"portfolioId"`
	Date        string `db:"date" json:"date"`
	Amount      int64  `db:"amount" json:"amount"`
	// Gain and GainBps are the total gain and return as the provider reported them.
	Gain    *int64  `db:"gain" json:"gain"`
	GainBps *int64  `db:"gain_bps" json:"gainBps"`
	Note    *string `db:"note" json:"note"`
}

func (v ValueView) figures() ValueFigures { return ValueFigures{v.Amount, v.Gain, v.GainBps} }

var valueColumns = db.Cols[ValueView]("")

// ValueFields is a portfolio value in the change log.
func ValueFields(v ValueView) audit.Snapshot {
	return audit.Snapshot{"portfolioId": v.PortfolioID, "date": v.Date, "amount": v.Amount, "gain": v.Gain, "gainBps": v.GainBps, "note": v.Note}
}

// SetValues writes the value of several portfolios of one account on a date,
// one row per portfolio and date. Every portfolio must belong to the account,
// and a closed one takes no value on or after its closing date.
func SetValues(ctx context.Context, userID, accountID, date string, entries []ValueEntry, note *string) ([]ValueView, error) {
	ids := make([]string, len(entries))
	for i, e := range entries {
		ids[i] = e.PortfolioID
	}
	// The checks and the writes are one unit under the ledger lock, which
	// closing, reopening and deleting a portfolio take too.
	err := db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		account, err := db.First[string](ctx, "SELECT id FROM accounts WHERE user_id = ? AND id = ? LIMIT 1", userID, accountID)
		if err != nil {
			return err
		}
		if account == nil {
			return errs.NotFound("Account")
		}
		if len(entries) == 0 {
			return errs.New(errs.Invalid, "Enter at least one value.")
		}
		if len(slices.Compact(slices.Sorted(slices.Values(ids)))) != len(ids) {
			return errs.New(errs.Invalid, "Each portfolio can only be listed once.")
		}
		rows, err := db.All[PortfolioRow](ctx, "SELECT "+portfolioColumns+" FROM portfolios WHERE user_id = ? AND account_id = ? AND id IN (?)", userID, accountID, ids)
		if err != nil {
			return err
		}
		owned := map[string]PortfolioRow{}
		for _, p := range rows {
			owned[p.ID] = p
		}
		for _, e := range entries {
			p, ok := owned[e.PortfolioID]
			if !ok {
				return errs.NotFound("Portfolio")
			}
			if e.Amount < 0 {
				return errs.New(errs.Invalid, "The value must not be negative.")
			}
			if p.ClosedOn != nil && date >= *p.ClosedOn {
				return errs.ForField(errs.Invalid, "A closed portfolio takes no value on or after its closing date.", "date")
			}
		}
		for _, e := range entries {
			previous, err := db.First[ValueView](ctx, "SELECT "+valueColumns+" FROM portfolio_values WHERE user_id = ? AND portfolio_id = ? AND date = ? LIMIT 1", userID, e.PortfolioID, date)
			if err != nil {
				return err
			}
			values := db.Values{"amount": e.Amount, "note": note}
			if e.Gain.Set {
				values["gain"] = e.Gain.Value
			}
			if e.GainBps.Set {
				values["gain_bps"] = e.GainBps.Value
			}
			var saved *ValueView
			if previous != nil {
				updated, err := db.UpdateRows[ValueView](ctx, "portfolio_values", values, "id = ?", previous.ID)
				if err != nil {
					return err
				}
				if len(updated) == 0 {
					return errs.ChangedMeanwhile()
				}
				saved = &updated[0]
			} else {
				values["user_id"], values["portfolio_id"], values["date"] = userID, e.PortfolioID, date
				if saved, err = db.InsertRow[ValueView](ctx, "portfolio_values", values); err != nil {
					return err
				}
			}
			entry := audit.Entry{UserID: userID, EntityID: saved.ID, Summary: audit.DatedSummary(owned[e.PortfolioID].Name, date)}
			if previous != nil {
				entry.Action = "portfolio_value.update"
				err = audit.RecordUpdate(ctx, entry, ValueFields(*previous), ValueFields(*saved))
			} else {
				entry.Action, entry.After = "portfolio_value.create", ValueFields(*saved)
				_, err = audit.Record(ctx, entry)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return db.All[ValueView](ctx, "SELECT "+valueColumns+" FROM portfolio_values WHERE user_id = ? AND date = ? AND portfolio_id IN (?) ORDER BY portfolio_id", userID, date, ids)
}

// ListValues is the history of one portfolio, newest first.
func ListValues(ctx context.Context, userID, portfolioID string) ([]ValueView, error) {
	if _, err := findPortfolio(ctx, userID, portfolioID); err != nil {
		return nil, err
	}
	return db.All[ValueView](ctx, "SELECT "+valueColumns+" FROM portfolio_values WHERE user_id = ? AND portfolio_id = ? ORDER BY date DESC", userID, portfolioID)
}

// StoredValue is a value and the name of its portfolio.
type StoredValue struct {
	model.PortfolioValue
	PortfolioName string `db:"portfolio_name"`
}

// FindValue is nil when the user has no such value.
func FindValue(ctx context.Context, userID, id string) (*StoredValue, error) {
	return db.First[StoredValue](ctx, "SELECT "+db.Cols[model.PortfolioValue]("v")+`, p.name AS portfolio_name
		FROM portfolio_values v JOIN portfolios p ON p.id = v.portfolio_id WHERE v.user_id = ? AND v.id = ? LIMIT 1`, userID, id)
}

func DeleteValue(ctx context.Context, userID, id string) error {
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		found, err := FindValue(ctx, userID, id)
		if err != nil {
			return err
		}
		if found == nil {
			return errs.NotFound("Value")
		}
		if _, err := db.Delete(ctx, "portfolio_values", "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		before := ValueFields(ValueView{found.ID, found.PortfolioID, found.Date, found.Amount, found.Gain, found.GainBps, found.Note})
		before["createdAt"] = found.CreatedAt.Ms()
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "portfolio_value.delete", EntityID: id, Summary: audit.DatedSummary(found.PortfolioName, found.Date), Before: before})
		return err
	})
}

type PerformancePoint struct {
	Date    string `json:"date"`
	Amount  int64  `json:"amount"`
	Gain    *int64 `json:"gain"`
	GainBps int64  `json:"gainBps"`
}

type Performance struct {
	PortfolioID string             `json:"portfolioId"`
	Points      []PerformancePoint `json:"points"`
}

// PortfolioPerformance is the reported performance of the user's portfolios up
// to today, oldest first. Portfolios without a reported gain are left out.
func PortfolioPerformance(ctx context.Context, userID, today string) ([]Performance, error) {
	rows, err := db.All[ValueView](ctx, "SELECT "+valueColumns+" FROM portfolio_values WHERE user_id = ? AND date <= ? ORDER BY date, id", userID, today)
	if err != nil {
		return nil, err
	}
	out := []Performance{}
	at := map[string]int{}
	for _, v := range rows {
		bps := ReturnBps(v.figures())
		if bps == nil {
			continue
		}
		i, ok := at[v.PortfolioID]
		if !ok {
			i = len(out)
			at[v.PortfolioID] = i
			out = append(out, Performance{PortfolioID: v.PortfolioID})
		}
		out[i].Points = append(out[i].Points, PerformancePoint{v.Date, v.Amount, v.Gain, *bps})
	}
	slices.SortStableFunc(out, func(a, b Performance) int { return js.Compare(a.PortfolioID, b.PortfolioID) })
	return out, nil
}
