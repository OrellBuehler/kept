package pension

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
)

func findProfile(ctx context.Context, userID string) (*model.PensionProfile, error) {
	return db.First[model.PensionProfile](ctx, "SELECT "+db.Cols[model.PensionProfile]("")+
		" FROM pension_profiles WHERE user_id = ? LIMIT 1", userID)
}

// GetProfile is the empty profile while "You" is unanswered.
func GetProfile(ctx context.Context, userID string) (Profile, error) {
	row, err := findProfile(ctx, userID)
	if err != nil || row == nil {
		return Profile{}, err
	}
	return Profile{row.BirthMonth, row.AhvSource, row.AhvMonthly, row.AhvIncome, int(row.AhvMissingYears), row.MonthlySpending}, nil
}

// BirthMonth is nil while the user has not said it.
func BirthMonth(ctx context.Context, userID string) (*string, error) {
	row, err := findProfile(ctx, userID)
	if err != nil || row == nil {
		return nil, err
	}
	return row.BirthMonth, nil
}

// ProfileFields is the profile in the change log.
func ProfileFields(p Profile) audit.Snapshot {
	return audit.Snapshot{"birthMonth": p.BirthMonth, "ahvSource": p.AhvSource, "ahvMonthly": p.AhvMonthly,
		"ahvIncome": p.AhvIncome, "ahvMissingYears": p.AhvMissingYears, "monthlySpending": p.MonthlySpending}
}

func SaveProfile(ctx context.Context, userID string, in Profile) error {
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		current, err := findProfile(ctx, userID)
		if err != nil {
			return err
		}
		before, err := GetProfile(ctx, userID)
		if err != nil {
			return err
		}
		old, next := ProfileFields(before), ProfileFields(in)
		if _, _, changed := audit.Diff(old, next); !changed {
			return nil
		}
		values := db.Values{"birth_month": in.BirthMonth, "ahv_source": in.AhvSource, "ahv_monthly": in.AhvMonthly,
			"ahv_income": in.AhvIncome, "ahv_missing_years": in.AhvMissingYears, "monthly_spending": in.MonthlySpending}
		var id string
		if current != nil {
			id = current.ID
			_, err = db.Update(ctx, "pension_profiles", values, "user_id = ?", userID)
		} else {
			values["user_id"] = userID
			id, err = db.Insert(ctx, "pension_profiles", values)
		}
		if err != nil {
			return err
		}
		return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "pension_profile.update", EntityID: id}, old, next)
	})
}
