package forecast

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
)

const PlannedSource = "planned"

type PlannedItemView struct {
	ID        string  `db:"id" json:"id"`
	AccountID *string `db:"account_id" json:"accountId"`
	Date      string  `db:"date" json:"date"`
	// Amount is signed: positive is income, negative is an expense.
	Amount   int64  `db:"amount" json:"amount"`
	Currency string `db:"currency" json:"currency"`
	Label    string `db:"label" json:"label"`
}

var plannedColumns = db.Cols[PlannedItemView]("")

func plannedFields(p PlannedItemView) audit.Snapshot {
	return audit.Snapshot{"accountId": p.AccountID, "date": p.Date, "amount": p.Amount, "currency": p.Currency, "label": p.Label}
}

func ListPlannedItems(ctx context.Context, userID string) ([]PlannedItemView, error) {
	return db.All[PlannedItemView](ctx, "SELECT "+plannedColumns+" FROM planned_items WHERE user_id = ? ORDER BY date, id", userID)
}

func plannedValues(ctx context.Context, userID string, in PlannedItemInput) (db.Values, error) {
	currency := in.Currency
	if in.AccountID != nil {
		var err error
		currency, err = db.First[string](ctx, "SELECT currency FROM accounts WHERE user_id = ? AND id = ? LIMIT 1", userID, *in.AccountID)
		if err != nil {
			return nil, err
		}
		if currency == nil {
			return nil, errs.ForField(errs.Invalid, "Choose an account.", "accountId")
		}
	}
	if currency == nil {
		return nil, errs.ForField(errs.Invalid, "Choose an account or enter a currency.", "currency")
	}
	amount, problem := form.ParseMoney(in.Amount, *currency)
	if problem != "" {
		return nil, errs.ForField(errs.Invalid, problem, "amount")
	}
	amount = max(amount, -amount)
	if amount == 0 {
		return nil, errs.ForField(errs.Invalid, "Amount must not be zero.", "amount")
	}
	if in.Direction == "expense" {
		amount = -amount
	}
	return db.Values{"account_id": in.AccountID, "date": in.Date, "label": in.Label, "currency": *currency, "amount": amount}, nil
}

func CreatePlannedItem(ctx context.Context, userID string, in PlannedItemInput) (*PlannedItemView, error) {
	v, err := plannedValues(ctx, userID, in)
	if err != nil {
		return nil, err
	}
	v["user_id"] = userID
	return db.TxValue(ctx, "", func(ctx context.Context) (*PlannedItemView, error) {
		created, err := db.InsertRow[PlannedItemView](ctx, "planned_items", v)
		if err != nil {
			return nil, err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "planned_item.create", EntityID: created.ID,
			Summary: &created.Label, After: plannedFields(*created)})
		return created, err
	})
}

func UpdatePlannedItem(ctx context.Context, userID, id string, in PlannedItemInput) (*PlannedItemView, error) {
	previous, err := db.First[PlannedItemView](ctx, "SELECT "+plannedColumns+" FROM planned_items WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
	if err != nil {
		return nil, err
	}
	if previous == nil {
		return nil, errs.NotFound("Planned item")
	}
	v, err := plannedValues(ctx, userID, in)
	if err != nil {
		return nil, err
	}
	return db.TxValue(ctx, "", func(ctx context.Context) (*PlannedItemView, error) {
		updated, err := db.UpdateRows[PlannedItemView](ctx, "planned_items", v, "user_id = ? AND id = ?", userID, id)
		if err != nil {
			return nil, err
		}
		if len(updated) == 0 {
			return nil, errs.NotFound("Planned item")
		}
		return &updated[0], audit.RecordUpdate(ctx,
			audit.Entry{UserID: userID, Action: "planned_item.update", EntityID: id, Summary: &updated[0].Label},
			plannedFields(*previous), plannedFields(updated[0]), "currency")
	})
}

func DeletePlannedItem(ctx context.Context, userID, id string) error {
	return db.Tx(ctx, func(ctx context.Context) error {
		deleted, err := db.First[PlannedItemView](ctx, "DELETE FROM planned_items WHERE user_id = ? AND id = ? RETURNING "+plannedColumns, userID, id)
		if err != nil {
			return err
		}
		if deleted == nil {
			return errs.NotFound("Planned item")
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "planned_item.delete", EntityID: id,
			Summary: &deleted.Label, Before: plannedFields(*deleted)})
		return err
	})
}

// IsExpected says whether a planned item is still expected. Once its date has
// passed it stays so, as of today, only while the data of the account it falls
// on does not reach that date: from then on the payment is in the balance, or it
// did not happen. Without an account it is over with its date.
func IsExpected(item ProjectedItem, accounts []Account, today string) bool {
	if item.Date >= today {
		return true
	}
	id := AssignAccounts([]ProjectedItem{item}, accounts)[0].AccountID
	if id == nil {
		return false
	}
	for _, a := range accounts {
		if a.ID == *id {
			return a.DataUntil == nil || *a.DataUntil < item.Date
		}
	}
	return false
}

// expectedPlanned is the planned items still expected as of today.
func expectedPlanned(planned []PlannedItemView, accounts []Account, today string) []ProjectedItem {
	out := []ProjectedItem{}
	for _, p := range planned {
		item := ProjectedItem{Date: p.Date, Amount: p.Amount, Currency: p.Currency, AccountID: p.AccountID, Source: PlannedSource, Label: p.Label, Ref: &p.ID}
		if IsExpected(item, accounts, today) {
			out = append(out, item)
		}
	}
	return out
}
