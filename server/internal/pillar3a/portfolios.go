// Package pillar3a is the pillar 3a portfolios, their values, the contributions
// paid into them and the yearly rules that apply to those.
package pillar3a

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/reference"
)

type PortfolioRow struct {
	ID        string  `db:"id" json:"id"`
	AccountID string  `db:"account_id" json:"accountId"`
	Name      string  `db:"name" json:"name"`
	Number    *string `db:"number" json:"number"`
	Strategy  *string `db:"strategy" json:"strategy"`
	// DepositReference is the normalized QRR or SCOR that payments into the portfolio carry.
	DepositReference *string `db:"deposit_reference" json:"depositReference"`
	OpenedOn         *string `db:"opened_on" json:"openedOn"`
	ClosedOn         *string `db:"closed_on" json:"closedOn"`
	CloseReason      *string `db:"close_reason" json:"closeReason"`
	SortOrder        int64   `db:"sort_order" json:"sortOrder"`
}

type PortfolioView struct {
	PortfolioRow
	// The newest value dated on or before today, whether the portfolio is open or not.
	LatestValue     *int64  `json:"latestValue"`
	LatestValueDate *string `json:"latestValueDate"`
	LatestGain      *int64  `json:"latestGain"`
	LatestGainBps   *int64  `json:"latestGainBps"`
}

var portfolioColumns = db.Cols[PortfolioRow]("")

// PortfolioFields is a portfolio in the change log.
func PortfolioFields(p PortfolioRow) audit.Snapshot {
	return audit.Snapshot{
		"accountId": p.AccountID, "name": p.Name, "number": p.Number, "strategy": p.Strategy,
		"depositReference": p.DepositReference, "openedOn": p.OpenedOn, "closedOn": p.ClosedOn,
		"closeReason": p.CloseReason, "sortOrder": p.SortOrder,
	}
}

type accountInfo struct {
	ID          string  `db:"id"`
	Type        string  `db:"type"`
	DepositIBAN *string `db:"deposit_iban"`
}

// AssertPillar3aAccount requires the user's own pillar 3a account.
func AssertPillar3aAccount(ctx context.Context, userID, accountID string) (depositIBAN *string, err error) {
	a, err := db.First[accountInfo](ctx, "SELECT id, type, deposit_iban FROM accounts WHERE user_id = ? AND id = ? LIMIT 1", userID, accountID)
	switch {
	case err != nil:
		return nil, err
	case a == nil:
		return nil, errs.NotFound("Account")
	case a.Type != "pillar_3a":
		return nil, errs.New(errs.Invalid, "Portfolios can only be added to a pillar 3a account.")
	}
	return a.DepositIBAN, nil
}

func latestValues(ctx context.Context, userID, upTo string, ids []string) (map[string]ValueView, error) {
	q := "SELECT " + valueColumns + " FROM portfolio_values WHERE user_id = ? AND date <= ?"
	args := []any{userID, upTo}
	if ids != nil {
		q, args = q+" AND portfolio_id IN (?)", append(args, ids)
	}
	rows, err := db.All[ValueView](ctx, q, args...)
	out := map[string]ValueView{}
	for _, v := range rows {
		if current, ok := out[v.PortfolioID]; !ok || v.Date > current.Date {
			out[v.PortfolioID] = v
		}
	}
	return out, err
}

// LatestValues is, per portfolio, the newest value dated on or before upTo.
func LatestValues(ctx context.Context, userID, upTo string) (map[string]ValueView, error) {
	return latestValues(ctx, userID, upTo, nil)
}

func withLatest(ctx context.Context, userID string, rows []PortfolioRow) ([]PortfolioView, error) {
	out := make([]PortfolioView, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	latest, err := latestValues(ctx, userID, clock.Today(), ids)
	if err != nil {
		return nil, err
	}
	for i, r := range rows {
		out[i] = PortfolioView{PortfolioRow: r}
		if v, ok := latest[r.ID]; ok {
			out[i].LatestValue, out[i].LatestValueDate, out[i].LatestGain = &v.Amount, &v.Date, v.Gain
			out[i].LatestGainBps = ReturnBps(v.figures())
		}
	}
	return out, nil
}

// ListPortfolios is the user's portfolios (of one account unless accountID is
// ""), open ones first.
func ListPortfolios(ctx context.Context, userID, accountID string) ([]PortfolioView, error) {
	q := "SELECT " + portfolioColumns + " FROM portfolios WHERE user_id = ?"
	args := []any{userID}
	if accountID != "" {
		found, err := db.First[string](ctx, "SELECT id FROM accounts WHERE user_id = ? AND id = ? LIMIT 1", userID, accountID)
		if err != nil {
			return nil, err
		}
		if found == nil {
			return nil, errs.NotFound("Account")
		}
		q, args = q+" AND account_id = ?", append(args, accountID)
	}
	rows, err := db.All[PortfolioRow](ctx, q+" ORDER BY closed_on IS NOT NULL, sort_order, name, id", args...)
	if err != nil {
		return nil, err
	}
	return withLatest(ctx, userID, rows)
}

func findPortfolio(ctx context.Context, userID, id string) (PortfolioRow, error) {
	row, err := db.First[PortfolioRow](ctx, "SELECT "+portfolioColumns+" FROM portfolios WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
	if err != nil {
		return PortfolioRow{}, err
	}
	if row == nil {
		return PortfolioRow{}, errs.NotFound("Portfolio")
	}
	return *row, nil
}

func GetPortfolio(ctx context.Context, userID, id string) (PortfolioView, error) {
	row, err := findPortfolio(ctx, userID, id)
	if err != nil {
		return PortfolioView{}, err
	}
	out, err := withLatest(ctx, userID, []PortfolioRow{row})
	if err != nil {
		return PortfolioView{}, err
	}
	return out[0], nil
}

// AssertReferenceFits: a QR-IBAN takes only QR references, any other IBAN anything but.
func AssertReferenceFits(depositIBAN, ref *string) error {
	if ref == nil || depositIBAN == nil {
		return nil
	}
	qrIban, qrr := iban.IsQR(*depositIBAN), reference.ValidQRR(*ref)
	if qrIban && !qrr {
		return errs.ForField(errs.Invalid, "A QR-IBAN requires a QR reference (27 digits with a check digit).", "depositReference")
	}
	if !qrIban && qrr {
		return errs.ForField(errs.Invalid, "A QR reference requires a QR-IBAN as the account's deposit IBAN.", "depositReference")
	}
	return nil
}

func referenceTaken() error {
	return errs.ForField(errs.Conflict, "Another portfolio already uses this reference.", "depositReference")
}

// AssertReference runs inside the transaction of CreatePortfolio and UpdatePortfolio.
func AssertReference(ctx context.Context, userID string, depositIBAN, ref *string, exceptID string) error {
	if ref == nil {
		return nil
	}
	if err := AssertReferenceFits(depositIBAN, ref); err != nil {
		return err
	}
	clash, err := db.First[string](ctx, "SELECT id FROM portfolios WHERE user_id = ? AND deposit_reference = ? AND id <> ? LIMIT 1", userID, *ref, exceptID)
	if err == nil && clash != nil {
		err = referenceTaken()
	}
	return err
}

// mapReferenceViolation: the check in the transaction is the friendly path, the
// unique index on (user, reference) the backstop when two writes race.
func mapReferenceViolation(err error, ref *string) error {
	if ref != nil && errs.IsUniqueViolation(err) {
		return referenceTaken()
	}
	return err
}

func AssertDates(openedOn, closedOn *string) error {
	if openedOn != nil && closedOn != nil && *closedOn < *openedOn {
		return errs.ForField(errs.Invalid, "A portfolio cannot be closed before it was opened.", "closedOn")
	}
	return nil
}

func (in PortfolioInput) values(sortOrder int64) db.Values {
	return db.Values{
		"name": in.Name, "number": in.Number, "strategy": in.Strategy,
		"deposit_reference": in.DepositReference, "opened_on": in.OpenedOn, "sort_order": sortOrder,
	}
}

func CreatePortfolio(ctx context.Context, userID, accountID string, in PortfolioInput) (PortfolioView, error) {
	id, err := db.TxValue(ctx, locks.Ledger(userID), func(ctx context.Context) (string, error) {
		depositIBAN, err := AssertPillar3aAccount(ctx, userID, accountID)
		if err != nil {
			return "", err
		}
		if err := AssertReference(ctx, userID, depositIBAN, in.DepositReference, ""); err != nil {
			return "", err
		}
		var sortOrder int64
		if in.SortOrder != nil {
			sortOrder = *in.SortOrder
		} else {
			highest, err := db.Value[*int64](ctx, "SELECT max(sort_order) FROM portfolios WHERE user_id = ? AND account_id = ?", userID, accountID)
			if err != nil {
				return "", err
			}
			if highest != nil {
				sortOrder = *highest + 1
			}
		}
		v := in.values(sortOrder)
		v["user_id"], v["account_id"] = userID, accountID
		created, err := db.InsertRow[PortfolioRow](ctx, "portfolios", v)
		if err != nil {
			return "", err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "portfolio.create", EntityID: created.ID, Summary: &created.Name, After: PortfolioFields(*created)})
		return created.ID, err
	})
	if err != nil {
		return PortfolioView{}, mapReferenceViolation(err, in.DepositReference)
	}
	return GetPortfolio(ctx, userID, id)
}

// changePortfolio writes set(current) and logs it under action, in one transaction.
func changePortfolio(ctx context.Context, userID, id, action string, set func(ctx context.Context, current PortfolioRow) (db.Values, error)) error {
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		current, err := findPortfolio(ctx, userID, id)
		if err != nil {
			return err
		}
		values, err := set(ctx, current)
		if err != nil {
			return err
		}
		updated, err := db.UpdateRows[PortfolioRow](ctx, "portfolios", values, "user_id = ? AND id = ?", userID, id)
		if err != nil {
			return err
		}
		if len(updated) == 0 {
			return errs.ChangedMeanwhile()
		}
		return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: action, EntityID: id, Summary: &updated[0].Name},
			PortfolioFields(current), PortfolioFields(updated[0]))
	})
}

func UpdatePortfolio(ctx context.Context, userID, id string, in PortfolioInput) (PortfolioView, error) {
	err := changePortfolio(ctx, userID, id, "portfolio.update", func(ctx context.Context, current PortfolioRow) (db.Values, error) {
		depositIBAN, err := AssertPillar3aAccount(ctx, userID, current.AccountID)
		if err != nil {
			return nil, err
		}
		if err := AssertReference(ctx, userID, depositIBAN, in.DepositReference, id); err != nil {
			return nil, err
		}
		sortOrder := current.SortOrder
		if in.SortOrder != nil {
			sortOrder = *in.SortOrder
		}
		return in.values(sortOrder), AssertDates(in.OpenedOn, current.ClosedOn)
	})
	if err != nil {
		return PortfolioView{}, mapReferenceViolation(err, in.DepositReference)
	}
	return GetPortfolio(ctx, userID, id)
}

// ClosePortfolio ends the pension relationship: from closedOn on it no longer counts.
func ClosePortfolio(ctx context.Context, userID, id string, in CloseInput) (PortfolioView, error) {
	err := changePortfolio(ctx, userID, id, "portfolio.close", func(_ context.Context, current PortfolioRow) (db.Values, error) {
		return db.Values{"closed_on": in.ClosedOn, "close_reason": in.CloseReason}, AssertDates(current.OpenedOn, &in.ClosedOn)
	})
	if err != nil {
		return PortfolioView{}, err
	}
	return GetPortfolio(ctx, userID, id)
}

func ReopenPortfolio(ctx context.Context, userID, id string) (PortfolioView, error) {
	err := changePortfolio(ctx, userID, id, "portfolio.reopen", func(context.Context, PortfolioRow) (db.Values, error) {
		return db.Values{"closed_on": nil, "close_reason": nil}, nil
	})
	if err != nil {
		return PortfolioView{}, err
	}
	return GetPortfolio(ctx, userID, id)
}

// DeletePortfolioInTx is the checks and the delete of DeletePortfolio; it records nothing.
func DeletePortfolioInTx(ctx context.Context, userID, id string) (model.Portfolio, error) {
	var none model.Portfolio
	found, err := db.First[model.Portfolio](ctx, "SELECT "+db.Cols[model.Portfolio]("")+" FROM portfolios WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
	if err != nil {
		return none, err
	}
	if found == nil {
		return none, errs.NotFound("Portfolio")
	}
	for _, table := range []string{"portfolio_values", "pillar_3a_contributions"} {
		used, err := db.First[string](ctx, "SELECT id FROM "+table+" WHERE portfolio_id = ? LIMIT 1", id)
		if err != nil {
			return none, err
		}
		if used != nil {
			return none, errs.New(errs.Conflict, "This portfolio has values or contributions. Close it instead of deleting it.")
		}
	}
	_, err = db.Delete(ctx, "portfolios", "user_id = ? AND id = ?", userID, id)
	return *found, err
}

// DeletePortfolio is only possible without values and contributions; closing is the normal end.
func DeletePortfolio(ctx context.Context, userID, id string) error {
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		p, err := DeletePortfolioInTx(ctx, userID, id)
		if err != nil {
			return err
		}
		before := PortfolioFields(PortfolioRow{p.ID, p.AccountID, p.Name, p.Number, p.Strategy, p.DepositReference, p.OpenedOn, p.ClosedOn, p.CloseReason, p.SortOrder})
		before["createdAt"] = p.CreatedAt.Ms()
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "portfolio.delete", EntityID: id, Summary: &p.Name, Before: before})
		return err
	})
}
