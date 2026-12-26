package forecast

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/locks"
)

type AccountSettings struct {
	AccountID      string `db:"account_id" json:"accountId"`
	Threshold      *int64 `db:"threshold" json:"threshold"`
	DefaultPayment bool   `db:"is_default_payment" json:"defaultPayment"`
}

func ListAccountSettings(ctx context.Context, userID string) ([]AccountSettings, error) {
	return db.All[AccountSettings](ctx, "SELECT account_id, threshold, is_default_payment FROM forecast_account_settings WHERE user_id = ?", userID)
}

func SaveAccountSettings(ctx context.Context, userID string, in AccountSettingsInput) error {
	defaultPayment := in.DefaultPayment != nil && (*in.DefaultPayment == "on" || *in.DefaultPayment == "true")
	// The account is read in the same transaction as the writes, under the ledger
	// lock that every currency change and account removal also takes, so its
	// currency cannot change or the account vanish between the check and them.
	// The lock also keeps it to one default payment account per currency: each
	// save unsets the others, and a currency change must not slip another account
	// into the group.
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		currency, err := db.First[string](ctx, "SELECT currency FROM accounts WHERE user_id = ? AND id = ? LIMIT 1", userID, in.AccountID)
		if err != nil {
			return err
		}
		if currency == nil {
			return errs.NotFound("Account")
		}
		var threshold *int64
		if in.Threshold != nil && *in.Threshold != "" {
			v, problem := form.ParseMoney(*in.Threshold, *currency)
			if problem != "" {
				return errs.ForField(errs.Invalid, problem, "threshold")
			}
			threshold = &v
		}
		previous, err := db.First[AccountSettings](ctx, "SELECT account_id, threshold, is_default_payment FROM forecast_account_settings WHERE account_id = ? LIMIT 1", in.AccountID)
		if err != nil {
			return err
		}
		if previous == nil {
			previous = &AccountSettings{}
		}
		if err := audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "forecast_setting.update", EntityID: in.AccountID},
			audit.Snapshot{"threshold": previous.Threshold, "defaultPayment": previous.DefaultPayment, "currency": *currency},
			audit.Snapshot{"threshold": threshold, "defaultPayment": defaultPayment, "currency": *currency},
			"currency"); err != nil {
			return err
		}
		if _, err := db.InsertOn(ctx, "forecast_account_settings",
			db.Values{"user_id": userID, "account_id": in.AccountID, "threshold": threshold, "is_default_payment": defaultPayment},
			"ON CONFLICT (account_id) DO UPDATE SET threshold = excluded.threshold, is_default_payment = excluded.is_default_payment, updated_at = excluded.updated_at"); err != nil {
			return err
		}
		if !defaultPayment {
			return nil
		}
		_, err = db.Update(ctx, "forecast_account_settings", db.Values{"is_default_payment": false},
			"user_id = ? AND account_id IN (SELECT id FROM accounts WHERE user_id = ? AND currency = ? AND id <> ?)",
			userID, userID, *currency, in.AccountID)
		return err
	})
}
