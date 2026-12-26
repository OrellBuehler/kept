package ledger

import (
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
)

type SnapshotView struct {
	ID        string  `db:"id" json:"id"`
	AccountID string  `db:"account_id" json:"accountId"`
	ImportID  *string `db:"import_id" json:"importId"`
	Source    string  `db:"source" json:"source"`
	// Date: the balance is the one at the end of this day.
	Date   string  `db:"date" json:"date"`
	Amount int64   `db:"amount" json:"amount"`
	Note   *string `db:"note" json:"note"`
}

var snapshotColumns = db.Cols[SnapshotView]("")

// EnteredBalance is what a balance typed by hand is stored as: for a mortgage or
// loan it is what is owed, with or without a sign. Imported statements keep the
// file's sign.
func EnteredBalance(accountType string, amount int64) int64 {
	if slices.Contains(LoanAccountTypes, accountType) && amount > 0 {
		return -amount
	}
	return amount
}

// BalanceFields is a balance in the change log.
func BalanceFields(s SnapshotView) audit.Snapshot {
	return audit.Snapshot{"accountId": s.AccountID, "date": s.Date, "amount": s.Amount, "note": s.Note}
}

func findAccountRow(ctx context.Context, userID, id string) (*model.Account, error) {
	row, err := db.First[model.Account](ctx, "SELECT * FROM accounts WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
	if err == nil && row == nil {
		err = errs.NotFound("Account")
	}
	return row, err
}

// ListSnapshots lists an account's balances, newest first.
func ListSnapshots(ctx context.Context, userID, accountID string) ([]SnapshotView, error) {
	if _, err := findAccountRow(ctx, userID, accountID); err != nil {
		return nil, err
	}
	return db.All[SnapshotView](ctx, "SELECT "+snapshotColumns+" FROM balance_snapshots WHERE user_id = ? AND account_id = ? ORDER BY date DESC, source DESC", userID, accountID)
}

func GetSnapshot(ctx context.Context, userID, id string) (*SnapshotView, error) {
	row, err := db.First[SnapshotView](ctx, "SELECT "+snapshotColumns+" FROM balance_snapshots WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
	if err == nil && row == nil {
		err = errs.NotFound("Balance")
	}
	return row, err
}

// CreateSnapshot adds a manual balance. Imported ones are written by the import.
func CreateSnapshot(ctx context.Context, userID, accountID string, in SnapshotInput) (*SnapshotView, error) {
	// A balance pins the account's currency, so it is added under the ledger
	// lock that a currency change and deleting the account also take.
	created, err := db.TxValue(ctx, locks.Ledger(userID), func(ctx context.Context) (*SnapshotView, error) {
		account, err := findAccountRow(ctx, userID, accountID)
		if err != nil {
			return nil, err
		}
		row, err := db.InsertRow[SnapshotView](ctx, "balance_snapshots", db.Values{
			"user_id": userID, "account_id": accountID, "source": "manual",
			"date": in.Date, "amount": EnteredBalance(account.Type, in.Amount), "note": in.Note,
		})
		if err != nil {
			return nil, err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "snapshot.create", EntityID: row.ID, After: BalanceFields(*row)})
		return row, err
	})
	// The unique index on (account, date, source) rejects a second manual balance for the date.
	if errs.IsUniqueViolation(err) {
		return nil, errs.ForField(errs.Conflict, "A balance is already recorded for this date.", "date")
	}
	return created, err
}

// DeleteSnapshot removes a manual balance; imported ones go away with their import.
func DeleteSnapshot(ctx context.Context, userID, id string) error {
	current, err := GetSnapshot(ctx, userID, id)
	if err != nil {
		return err
	}
	if current.Source != "manual" {
		return errs.New(errs.Conflict, "Imported balances cannot be deleted. Delete the import instead.")
	}
	return db.Tx(ctx, func(ctx context.Context) error {
		n, err := db.Delete(ctx, "balance_snapshots", "user_id = ? AND id = ?", userID, id)
		if err != nil || n == 0 {
			return err
		}
		account, err := findAccountRow(ctx, userID, current.AccountID)
		if err != nil {
			return err
		}
		// The currency, so that an undo never restores the amount into another one.
		before := BalanceFields(*current)
		before["currency"] = account.Currency
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "snapshot.delete", EntityID: id, Before: before})
		return err
	})
}
