package pillar3a

import (
	"context"
	"fmt"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/locks"
)

// ListYearSettings is the explicitly stored settings, oldest first (see SettingFor for the fallback).
func ListYearSettings(ctx context.Context, userID string) ([]YearSetting, error) {
	return db.All[YearSetting](ctx, "SELECT year, deduction, earned_income FROM pillar_3a_years WHERE user_id = ? ORDER BY year", userID)
}

// SetYearSetting sets the deduction of a year and, for the large one, the earned income.
func SetYearSetting(ctx context.Context, userID string, in YearSetting) (YearSetting, error) {
	err := db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		type stored struct {
			ID           string  `db:"id"`
			Deduction    *string `db:"deduction"`
			EarnedIncome *int64  `db:"earned_income"`
		}
		previous, err := db.First[stored](ctx, "SELECT id, deduction, earned_income FROM pillar_3a_years WHERE user_id = ? AND year = ? LIMIT 1", userID, in.Year)
		if err != nil {
			return err
		}
		values := db.Values{"deduction": in.Deduction, "earned_income": in.EarnedIncome}
		var id string
		before := audit.Snapshot{"deduction": nil, "earnedIncome": nil}
		if previous != nil {
			id = previous.ID
			before = audit.Snapshot{"deduction": previous.Deduction, "earnedIncome": previous.EarnedIncome}
			_, err = db.Update(ctx, "pillar_3a_years", values, "user_id = ? AND id = ?", userID, id)
		} else {
			values["user_id"], values["year"] = userID, in.Year
			id, err = db.Insert(ctx, "pillar_3a_years", values)
		}
		if err != nil {
			return err
		}
		summary := fmt.Sprintf("Year %d", in.Year)
		return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "pillar3a_year.update", EntityID: id, Summary: &summary},
			before, audit.Snapshot{"deduction": in.Deduction, "earnedIncome": in.EarnedIncome})
	})
	return in, err
}
