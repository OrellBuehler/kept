package investments

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
)

type PriceView struct {
	ID         string `db:"id" json:"id"`
	SecurityID string `db:"security_id" json:"securityId"`
	Date       string `db:"date" json:"date"`
	Price      int64  `db:"price" json:"price"`
	Source     string `db:"source" json:"source"`
}

type PriceRow struct {
	Date  string `json:"date"`
	Price int64  `json:"price"`
}

type FxRateRow struct {
	Base  string `json:"base"`
	Quote string `json:"quote"`
	Date  string `json:"date"`
	Rate  int64  `json:"rate"`
}

var priceColumns = db.Cols[PriceView]("")

// PriceFields is a manual price in the change log.
func PriceFields(p PriceView) audit.Snapshot {
	return audit.Snapshot{"securityId": p.SecurityID, "date": p.Date, "price": p.Price}
}

// StoredPrice is a price entered by hand with its security's name and currency.
type StoredPrice struct {
	model.SecurityPrice
	SecurityName string `db:"security_name"`
	Currency     string `db:"currency"`
}

// FindManualPrice is nil when the user has no such manual price.
func FindManualPrice(ctx context.Context, userID, id string) (*StoredPrice, error) {
	return db.First[StoredPrice](ctx, "SELECT "+db.Cols[model.SecurityPrice]("p")+`, s.name AS security_name, s.currency AS currency
		FROM security_prices p JOIN securities s ON s.id = p.security_id WHERE p.user_id = ? AND p.id = ? AND p.source = 'manual' LIMIT 1`, userID, id)
}

// PriceListLimit is what ListPrices returns unless asked for more.
const PriceListLimit = 365

func CountPrices(ctx context.Context, userID, securityID string) (int64, error) {
	if _, err := findSecurity(ctx, userID, securityID); err != nil {
		return 0, err
	}
	return db.Value[int64](ctx, "SELECT count(*) FROM security_prices WHERE user_id = ? AND security_id = ?", userID, securityID)
}

// ListPrices is newest first, at most limit rows (0 for PriceListLimit); a
// manual and a fetched price may share a date.
func ListPrices(ctx context.Context, userID, securityID string, limit int) ([]PriceView, error) {
	if _, err := findSecurity(ctx, userID, securityID); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = PriceListLimit
	}
	return db.All[PriceView](ctx, "SELECT "+priceColumns+" FROM security_prices WHERE user_id = ? AND security_id = ? ORDER BY date DESC, source DESC LIMIT ?",
		userID, securityID, limit)
}

func getPrice(ctx context.Context, userID, id string) (PriceView, error) {
	row, err := db.First[PriceView](ctx, "SELECT "+priceColumns+" FROM security_prices WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
	if err != nil {
		return PriceView{}, err
	}
	if row == nil {
		return PriceView{}, errs.NotFound("Price")
	}
	return *row, nil
}

// SetManualPrice sets or replaces the manual price of a date; it wins over a fetched one.
func SetManualPrice(ctx context.Context, userID, securityID string, in PriceInput) (PriceView, error) {
	var id string
	// Changing the security's currency checks for manual prices under this lock.
	err := db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		security, err := findSecurity(ctx, userID, securityID)
		if err != nil {
			return err
		}
		previous, err := db.First[PriceView](ctx, "SELECT "+priceColumns+" FROM security_prices WHERE user_id = ? AND security_id = ? AND date = ? AND source = 'manual' LIMIT 1",
			userID, securityID, in.Date)
		if err != nil {
			return err
		}
		var saved PriceView
		if previous != nil {
			saved = *previous
			saved.Price = in.Price
			_, err = db.Update(ctx, "security_prices", db.Values{"price": in.Price}, "id = ?", previous.ID)
		} else {
			saved = PriceView{SecurityID: securityID, Date: in.Date, Price: in.Price, Source: Manual}
			saved.ID, err = db.Insert(ctx, "security_prices", db.Values{"user_id": userID, "security_id": securityID, "date": in.Date, "price": in.Price, "source": Manual})
		}
		if err != nil {
			return err
		}
		id = saved.ID
		entry := audit.Entry{UserID: userID, EntityID: saved.ID, Summary: audit.DatedSummary(security.Name, saved.Date)}
		if previous != nil {
			entry.Action = "security_price.update"
			return audit.RecordUpdate(ctx, entry, PriceFields(*previous), PriceFields(saved))
		}
		entry.Action, entry.After = "security_price.create", PriceFields(saved)
		entry.After["currency"] = security.Currency
		_, err = audit.Record(ctx, entry)
		return err
	})
	if err != nil {
		return PriceView{}, err
	}
	return getPrice(ctx, userID, id)
}

// DeletePrice deletes a manual price; fetched ones are managed by the market data refresh.
func DeletePrice(ctx context.Context, userID, id string) error {
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		found, err := FindManualPrice(ctx, userID, id)
		if err != nil {
			return err
		}
		if found == nil {
			// Tells a fetched price from one that is not there at all.
			if _, err := getPrice(ctx, userID, id); err != nil {
				return err
			}
			return errs.New(errs.Conflict, "Fetched prices cannot be deleted.")
		}
		if _, err := db.Delete(ctx, "security_prices", "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		before := PriceFields(PriceView{SecurityID: found.SecurityID, Date: found.Date, Price: found.Price})
		before["currency"], before["createdAt"] = found.Currency, found.CreatedAt.Ms()
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "security_price.delete", EntityID: id,
			Summary: audit.DatedSummary(found.SecurityName, found.Date), Before: before})
		return err
	})
}

// lastPerKey keeps one row per conflict key, the last one winning, in the order
// of those last ones: one INSERT … ON CONFLICT may not touch a row twice on
// PostgreSQL.
func lastPerKey[T any](rows []T, key func(T) string) []T {
	last := map[string]int{}
	for i, r := range rows {
		last[key(r)] = i
	}
	out := make([]T, 0, len(last))
	for i, r := range rows {
		if last[key(r)] == i {
			out = append(out, r)
		}
	}
	return out
}

// UpsertProviderPrices skips rows with a price of zero or less, which are provider noise.
func UpsertProviderPrices(ctx context.Context, userID, securityID string, all []PriceRow) (int, error) {
	var positive []PriceRow
	for _, r := range all {
		if r.Price > 0 {
			positive = append(positive, r)
		}
	}
	rows := lastPerKey(positive, func(r PriceRow) string { return r.Date })
	// The security must still exist when the rows go in: deleting it takes the same lock.
	err := db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		if _, err := findSecurity(ctx, userID, securityID); err != nil {
			return err
		}
		values := make([]db.Values, len(rows))
		for i, r := range rows {
			values[i] = db.Values{"user_id": userID, "security_id": securityID, "date": r.Date, "price": r.Price, "source": Provider}
		}
		return db.InsertAll(ctx, "security_prices", values,
			"ON CONFLICT (security_id, date, source) DO UPDATE SET price = excluded.price, updated_at = excluded.updated_at")
	})
	return len(rows), err
}

func UpsertFxRates(ctx context.Context, userID string, all []FxRateRow) (int, error) {
	rows := lastPerKey(all, func(r FxRateRow) string { return r.Base + "|" + r.Quote + "|" + r.Date })
	err := db.Tx(ctx, func(ctx context.Context) error {
		values := make([]db.Values, len(rows))
		for i, r := range rows {
			values[i] = db.Values{"user_id": userID, "base": r.Base, "quote": r.Quote, "date": r.Date, "rate": r.Rate, "source": Provider}
		}
		return db.InsertAll(ctx, "fx_rates", values,
			"ON CONFLICT (user_id, base, quote, date, source) DO UPDATE SET rate = excluded.rate, updated_at = excluded.updated_at")
	})
	return len(rows), err
}
