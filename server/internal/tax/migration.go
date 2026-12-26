package tax

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/model"
)

const movesWhere = "user_id = ? AND old_tax_year = ?"

// CountDeductionYearMoves counts the rows the deduction-year update moved out of
// the tax payments of year that still await review.
func CountDeductionYearMoves(ctx context.Context, userID string, year int64) (int64, error) {
	return db.Value[int64](ctx, "SELECT count(*) FROM deduction_year_migration WHERE "+movesWhere, userID, year)
}

// UndoDeductionYearMoves moves the recorded transactions of year back to tax
// payments and forgets the records. A transaction whose deduction year was
// changed since is left as the user set it. Returns how many were restored.
func UndoDeductionYearMoves(ctx context.Context, userID string, year int64) (int64, error) {
	return db.TxValue(ctx, "", func(ctx context.Context) (int64, error) {
		restored := int64(0)
		records, err := db.All[model.DeductionYearMigration](ctx,
			"SELECT "+db.Cols[model.DeductionYearMigration]("")+" FROM deduction_year_migration WHERE "+movesWhere, userID, year)
		if err != nil {
			return 0, err
		}
		for _, r := range records {
			n, err := db.Update(ctx, "transactions", db.Values{"tax_year": r.OldTaxYear, "deduction_year": nil},
				"user_id = ? AND id = ? AND deduction_year = ?", userID, r.TransactionID, r.OldTaxYear)
			if err != nil {
				return 0, err
			}
			restored += n
		}
		_, err = db.Delete(ctx, "deduction_year_migration", movesWhere, userID, year)
		return restored, err
	})
}

// DismissDeductionYearMoves keeps the move and forgets the records. Returns how
// many records were removed.
func DismissDeductionYearMoves(ctx context.Context, userID string, year int64) (int64, error) {
	return db.Delete(ctx, "deduction_year_migration", movesWhere, userID, year)
}
