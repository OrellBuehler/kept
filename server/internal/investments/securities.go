package investments

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
)

type SecurityView struct {
	ID       string  `db:"id" json:"id"`
	Name     string  `db:"name" json:"name"`
	Kind     string  `db:"kind" json:"kind"`
	Isin     *string `db:"isin" json:"isin"`
	Symbol   *string `db:"symbol" json:"symbol"`
	Currency string  `db:"currency" json:"currency"`
}

var securityColumns = db.Cols[SecurityView]("")

// SecurityFields is a security in the change log.
func SecurityFields(s SecurityView) audit.Snapshot {
	return audit.Snapshot{"name": s.Name, "kind": s.Kind, "isin": s.Isin, "symbol": s.Symbol, "currency": s.Currency}
}

func (in SecurityInput) values() db.Values {
	return db.Values{"name": in.Name, "kind": in.Kind, "isin": in.Isin, "symbol": in.Symbol, "currency": in.Currency}
}

func ListSecurities(ctx context.Context, userID string) ([]SecurityView, error) {
	return db.All[SecurityView](ctx, "SELECT "+securityColumns+" FROM securities WHERE user_id = ? ORDER BY name, id", userID)
}

func findSecurity(ctx context.Context, userID, id string) (SecurityView, error) {
	row, err := db.First[SecurityView](ctx, "SELECT "+securityColumns+" FROM securities WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
	if err != nil {
		return SecurityView{}, err
	}
	if row == nil {
		return SecurityView{}, errs.NotFound("Security")
	}
	return *row, nil
}

func GetSecurity(ctx context.Context, userID, id string) (SecurityView, error) {
	return findSecurity(ctx, userID, id)
}

func CreateSecurity(ctx context.Context, userID string, in SecurityInput) (SecurityView, error) {
	var id string
	err := db.Tx(ctx, func(ctx context.Context) error {
		v := in.values()
		v["user_id"] = userID
		created, err := db.InsertRow[SecurityView](ctx, "securities", v)
		if err != nil {
			return err
		}
		id = created.ID
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "security.create", EntityID: id, Summary: &created.Name, After: SecurityFields(*created)})
		return err
	})
	if err != nil {
		return SecurityView{}, err
	}
	return GetSecurity(ctx, userID, id)
}

func hasTrades(ctx context.Context, userID, securityID string) (bool, error) {
	id, err := db.First[string](ctx, "SELECT id FROM trades WHERE user_id = ? AND security_id = ? LIMIT 1", userID, securityID)
	return id != nil, err
}

// UpdateSecurityInTx shares one transaction (and the ledger lock) between the
// checks and the writes, so a trade or a manual price added in between cannot
// slip past the currency guard.
func UpdateSecurityInTx(ctx context.Context, userID, id string, in SecurityInput) (before, after SecurityView, err error) {
	if before, err = findSecurity(ctx, userID, id); err != nil {
		return before, after, err
	}
	currencyChanged := in.Currency != before.Currency
	symbolChanged := !audit.Equal(in.Symbol, before.Symbol)
	if currencyChanged {
		used, err := hasTrades(ctx, userID, id)
		if err != nil {
			return before, after, err
		}
		if used {
			return before, after, errs.ForField(errs.Conflict, "The currency cannot change while the security has trades.", "currency")
		}
		manual, err := db.First[string](ctx, "SELECT id FROM security_prices WHERE security_id = ? AND source = 'manual' LIMIT 1", id)
		if err != nil {
			return before, after, err
		}
		if manual != nil {
			return before, after, errs.ForField(errs.Conflict, "The currency cannot change while the security has manual prices. Delete them first.", "currency")
		}
	}
	updated, err := db.UpdateRows[SecurityView](ctx, "securities", in.values(), "user_id = ? AND id = ?", userID, id)
	if err != nil {
		return before, after, err
	}
	if len(updated) == 0 {
		return before, after, errs.ChangedMeanwhile()
	}
	if currencyChanged || symbolChanged {
		if _, err := db.Delete(ctx, "security_prices", "security_id = ? AND source = 'provider'", id); err != nil {
			return before, after, err
		}
	}
	return before, updated[0], nil
}

func UpdateSecurity(ctx context.Context, userID, id string, in SecurityInput) (SecurityView, error) {
	err := db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		before, after, err := UpdateSecurityInTx(ctx, userID, id, in)
		if err != nil {
			return err
		}
		return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "security.update", EntityID: id, Summary: &after.Name},
			SecurityFields(before), SecurityFields(after))
	})
	if err != nil {
		return SecurityView{}, err
	}
	return GetSecurity(ctx, userID, id)
}

// ManualPrice is a price entered by hand, as it goes with a deleted security.
type ManualPrice struct {
	ID    string `db:"id" json:"id"`
	Date  string `db:"date" json:"date"`
	Price int64  `db:"price" json:"price"`
}

// ManualPrices of a security, oldest first.
func ManualPrices(ctx context.Context, userID, securityID string) ([]ManualPrice, error) {
	return db.All[ManualPrice](ctx, "SELECT id, date, price FROM security_prices WHERE user_id = ? AND security_id = ? AND source = 'manual' ORDER BY date, id", userID, securityID)
}

// DeletedSecurity is the change log's snapshot of a deleted security with the
// manual prices that went with it.
func DeletedSecurity(s model.Security, prices []ManualPrice) audit.Snapshot {
	out := SecurityFields(SecurityView{s.ID, s.Name, s.Kind, s.Isin, s.Symbol, s.Currency})
	out["createdAt"] = s.CreatedAt.Ms()
	out["prices"] = prices
	return out
}

// DeleteSecurityInTx is the checks and the delete of DeleteSecurity; it records nothing.
func DeleteSecurityInTx(ctx context.Context, userID, id string) (model.Security, []ManualPrice, error) {
	var none model.Security
	security, err := db.First[model.Security](ctx, "SELECT "+db.Cols[model.Security]("")+" FROM securities WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
	if err != nil {
		return none, nil, err
	}
	if security == nil {
		return none, nil, errs.NotFound("Security")
	}
	used, err := hasTrades(ctx, userID, id)
	if err != nil {
		return none, nil, err
	}
	if used {
		return none, nil, errs.New(errs.Conflict, "The security cannot be deleted while it has trades.")
	}
	prices, err := ManualPrices(ctx, userID, id)
	if err != nil {
		return none, nil, err
	}
	_, err = db.Delete(ctx, "securities", "user_id = ? AND id = ?", userID, id)
	return *security, prices, err
}

// DeleteSecurity is blocked while trades reference the security; its prices go with it.
func DeleteSecurity(ctx context.Context, userID, id string) error {
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		security, prices, err := DeleteSecurityInTx(ctx, userID, id)
		if err != nil {
			return err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "security.delete", EntityID: id, Summary: &security.Name, Before: DeletedSecurity(security, prices)})
		return err
	})
}
