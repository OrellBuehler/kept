package transfers

import (
	"context"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
)

// AssertNotMirror: mirrors only carry a note and a category; anything else is
// the source row's business.
func AssertNotMirror(ctx context.Context, userID, transactionID, action string) error {
	source, err := db.First[string](ctx, "SELECT source FROM transactions WHERE user_id = ? AND id = ? LIMIT 1", userID, transactionID)
	switch {
	case err != nil:
		return err
	case source == nil:
		return errs.NotFound("Transaction")
	case *source == "mirror":
		return errs.Newf(errs.Conflict, "A payment Kept added from a transfer cannot be %s.", action)
	}
	return nil
}

func camel(column string) string {
	words := strings.Split(column, "_")
	for i := 1; i < len(words); i++ {
		words[i] = strings.ToUpper(words[i][:1]) + words[i][1:]
	}
	return strings.Join(words, "")
}

// UpdateUnlessMirror updates a transaction that is not a mirror: the mirror
// guard is part of the WHERE clause, so the row cannot change into a mirror
// between a check and the write. A miss is explained by AssertNotMirror. values
// may name tax_year, deduction_year, deduction_excluded, counterparty_name and
// booking_date.
func UpdateUnlessMirror(ctx context.Context, userID, transactionID string, values db.Values, action string) error {
	done := false
	err := db.Tx(ctx, func(ctx context.Context) error {
		// The database may ask for another attempt.
		done = false
		const where = "user_id = ? AND id = ? AND source <> 'mirror'"
		// The row's write lock first, so the values recorded as "before" are the committed ones.
		if _, err := db.Exec(ctx, "UPDATE transactions SET updated_at = updated_at WHERE "+where, userID, transactionID); err != nil {
			return err
		}
		type row struct {
			TaxYear           *int64  `db:"tax_year" json:"taxYear"`
			DeductionYear     *int64  `db:"deduction_year" json:"deductionYear"`
			DeductionExcluded bool    `db:"deduction_excluded" json:"deductionExcluded"`
			CounterpartyName  *string `db:"counterparty_name" json:"counterpartyName"`
			BookingDate       string  `db:"booking_date" json:"bookingDate"`
		}
		before, err := db.First[row](ctx, "SELECT "+db.Cols[row]("")+" FROM transactions WHERE "+where+" LIMIT 1", userID, transactionID)
		if err != nil {
			return err
		}
		updated, err := db.Update(ctx, "transactions", values, where, userID, transactionID)
		if err != nil || updated == 0 || before == nil {
			return err
		}
		done = true
		old, next := audit.Snapshot{}, audit.Snapshot{}
		all := audit.Object(*before)
		for column, v := range values {
			key := camel(column)
			old[key], next[key] = all[key], v
		}
		return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "transaction.update", EntityID: transactionID,
			Summary: audit.TransactionSummary(before.CounterpartyName, before.BookingDate)}, old, next)
	})
	if err != nil || done {
		return err
	}
	if err := AssertNotMirror(ctx, userID, transactionID, action); err != nil {
		return err
	}
	return errs.NotFound("Transaction")
}
