package investments

import (
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
)

type TradeView struct {
	ID               string `db:"id" json:"id"`
	AccountID        string `db:"account_id" json:"accountId"`
	SecurityID       string `db:"security_id" json:"securityId"`
	SecurityName     string `db:"security_name" json:"securityName"`
	SecurityCurrency string `db:"security_currency" json:"securityCurrency"`
	Date             string `db:"date" json:"date"`
	Side             string `db:"side" json:"side"`
	// Quantity is, for a split, the ratio of new to old shares.
	Quantity int64  `db:"quantity" json:"quantity"`
	SplitNew *int64 `db:"split_new" json:"splitNew"`
	SplitOld *int64 `db:"split_old" json:"splitOld"`
	// Price per unit in the security's currency; Fees and Amount (positive: cash
	// paid or received including fees) in the account's.
	Price  int64   `db:"price" json:"price"`
	Fees   int64   `db:"fees" json:"fees"`
	Amount int64   `db:"amount" json:"amount"`
	Note   *string `db:"note" json:"note"`
}

const tradeQuery = `SELECT t.id, t.account_id, t.security_id, s.name AS security_name, s.currency AS security_currency, t.date, t.side,
	t.quantity, t.split_new, t.split_old, t.price, t.fees, t.amount, t.note FROM trades t JOIN securities s ON s.id = t.security_id`

// TradeFields is a trade in the change log.
func TradeFields(t model.Trade) audit.Snapshot {
	return audit.Snapshot{
		"accountId": t.AccountID, "securityId": t.SecurityID, "date": t.Date, "side": t.Side, "quantity": t.Quantity,
		"splitNew": t.SplitNew, "splitOld": t.SplitOld, "price": t.Price, "fees": t.Fees, "amount": t.Amount, "note": t.Note,
	}
}

// TradeRecord is a stored trade and what the change log needs to know about it.
type TradeRecord struct {
	Row              model.Trade `json:"row"`
	SecurityName     string      `json:"securityName"`
	SecurityCurrency string      `json:"securityCurrency"`
	AccountCurrency  string      `json:"accountCurrency"`
}

// DeletedTrade is a deleted trade with what restoring it needs beyond its fields.
func DeletedTrade(t TradeRecord) audit.Snapshot {
	out := TradeFields(t.Row)
	out["currency"], out["securityCurrency"] = t.AccountCurrency, t.SecurityCurrency
	out["createdAt"], out["seq"] = t.Row.CreatedAt.Ms(), t.Row.Seq
	return out
}

func assertAccount(ctx context.Context, userID, accountID string) error {
	found, err := db.First[string](ctx, "SELECT id FROM accounts WHERE user_id = ? AND id = ? LIMIT 1", userID, accountID)
	if err == nil && found == nil {
		err = errs.NotFound("Account")
	}
	return err
}

// FindTrade is nil when the user has no such trade.
func FindTrade(ctx context.Context, userID, id string) (*TradeRecord, error) {
	type found struct {
		model.Trade
		SecurityName     string `db:"security_name"`
		SecurityCurrency string `db:"security_currency"`
		AccountCurrency  string `db:"account_currency"`
	}
	row, err := db.First[found](ctx, "SELECT "+db.Cols[model.Trade]("t")+`, s.name AS security_name, s.currency AS security_currency, a.currency AS account_currency
		FROM trades t JOIN securities s ON s.id = t.security_id JOIN accounts a ON a.id = t.account_id WHERE t.user_id = ? AND t.id = ? LIMIT 1`, userID, id)
	if err != nil || row == nil {
		return nil, err
	}
	return &TradeRecord{row.Trade, row.SecurityName, row.SecurityCurrency, row.AccountCurrency}, nil
}

func existingTrade(ctx context.Context, userID, id string) (TradeRecord, error) {
	found, err := FindTrade(ctx, userID, id)
	if err == nil && found == nil {
		err = errs.NotFound("Trade")
	}
	if err != nil {
		return TradeRecord{}, err
	}
	return *found, nil
}

// ListTrades of an account, newest first.
func ListTrades(ctx context.Context, userID, accountID string) ([]TradeView, error) {
	if err := assertAccount(ctx, userID, accountID); err != nil {
		return nil, err
	}
	return db.All[TradeView](ctx, tradeQuery+" WHERE t.user_id = ? AND t.account_id = ? ORDER BY t.date DESC, t.created_at DESC, t.seq DESC, t.id DESC", userID, accountID)
}

func GetTrade(ctx context.Context, userID, id string) (TradeView, error) {
	row, err := db.First[TradeView](ctx, tradeQuery+" WHERE t.user_id = ? AND t.id = ? LIMIT 1", userID, id)
	if err != nil {
		return TradeView{}, err
	}
	if row == nil {
		return TradeView{}, errs.NotFound("Trade")
	}
	return *row, nil
}

type sequenceChange struct {
	accountID, securityID string
	// excludeID is the existing trade that is replaced or removed.
	excludeID string
	// add is the trade that is added or replaces it.
	add *TradeInput
}

// assertSequence rejects a change after which the held quantity is negative on
// any date. It runs in the transaction that writes the change, so a concurrent
// trade cannot invalidate the check.
func assertSequence(ctx context.Context, userID string, change sequenceChange) error {
	type row struct {
		ID string `db:"id"`
		HoldingTrade
	}
	rows, err := db.All[row](ctx, "SELECT id, security_id, date, side, quantity, split_new, split_old FROM trades WHERE user_id = ? AND account_id = ? AND security_id = ?",
		userID, change.accountID, change.securityID)
	if err != nil {
		return err
	}
	var sequence []HoldingTrade
	for _, t := range rows {
		if t.ID != change.excludeID {
			sequence = append(sequence, t.HoldingTrade)
		}
	}
	field := ""
	if a := change.add; a != nil {
		field = "quantity"
		sequence = append(sequence, HoldingTrade{SecurityID: a.SecurityID, Date: a.Date, Side: a.Side, Quantity: a.Quantity, SplitNew: a.SplitNew, SplitOld: a.SplitOld})
	}
	date, err := FirstOversell(sequence)
	var emptySplit *string
	if err == nil {
		emptySplit, err = FirstEmptySplit(sequence)
	}
	switch {
	case err != nil:
		return errs.ForField(errs.Invalid, "The resulting quantity is too large.", field)
	case date != nil:
		return errs.ForField(errs.Conflict, "This would leave a negative holding on "+*date+".", field)
	case emptySplit != nil:
		return errs.ForField(errs.Conflict, "There are no shares to split on "+*emptySplit+".", field)
	}
	return nil
}

// discardProviderPrices: provider prices are split-adjusted when they are
// fetched (see valuation.go), so any change to a security's splits leaves the
// stored ones in the wrong units. Dropping them makes the next market data
// refresh backfill the whole range from the first trade.
func discardProviderPrices(ctx context.Context, userID string, securityIDs ...string) error {
	_, err := db.Delete(ctx, "security_prices", "user_id = ? AND source = 'provider' AND security_id IN (?)", userID, securityIDs)
	return err
}

func (in TradeInput) values() db.Values {
	return db.Values{
		"security_id": in.SecurityID, "date": in.Date, "note": in.Note, "side": in.Side, "quantity": in.Quantity,
		"price": in.Price, "fees": in.Fees, "amount": in.Amount, "split_new": in.SplitNew, "split_old": in.SplitOld,
	}
}

// KeptTrade restores a deleted trade as it was.
type KeptTrade struct {
	ID        string      `json:"id"`
	CreatedAt *db.Instant `json:"createdAt"`
	Seq       *int64      `json:"seq"`
}

// CreateTradeInTx is the checks and the write of CreateTrade, under the ledger
// lock; it records nothing.
func CreateTradeInTx(ctx context.Context, userID, accountID string, in TradeInput, kept KeptTrade) (TradeRecord, error) {
	var none TradeRecord
	if err := assertAccount(ctx, userID, accountID); err != nil {
		return none, err
	}
	if _, err := findSecurity(ctx, userID, in.SecurityID); err != nil {
		return none, err
	}
	if err := assertSequence(ctx, userID, sequenceChange{accountID: accountID, securityID: in.SecurityID, add: &in}); err != nil {
		return none, err
	}
	v := in.values()
	v["user_id"], v["account_id"] = userID, accountID
	if kept.ID != "" {
		v["id"] = kept.ID
	}
	if kept.CreatedAt != nil {
		v["created_at"] = *kept.CreatedAt
	}
	if kept.Seq != nil {
		v["seq"] = *kept.Seq
	}
	id, err := db.Insert(ctx, "trades", v)
	if err != nil {
		return none, err
	}
	if in.Side == Split {
		if err := discardProviderPrices(ctx, userID, in.SecurityID); err != nil {
			return none, err
		}
	}
	return existingTrade(ctx, userID, id)
}

// UpdateTradeInTx is the checks and the write of UpdateTrade; it records nothing.
func UpdateTradeInTx(ctx context.Context, userID, id string, in TradeInput) (before, after TradeRecord, err error) {
	if before, err = existingTrade(ctx, userID, id); err != nil {
		return before, after, err
	}
	current := before.Row
	if _, err = findSecurity(ctx, userID, in.SecurityID); err != nil {
		return before, after, err
	}
	changes := []sequenceChange{{current.AccountID, current.SecurityID, id, &in}}
	if in.SecurityID != current.SecurityID {
		changes = []sequenceChange{
			{current.AccountID, current.SecurityID, id, nil},
			{current.AccountID, in.SecurityID, "", &in},
		}
	}
	for _, c := range changes {
		if err = assertSequence(ctx, userID, c); err != nil {
			return before, after, err
		}
	}
	if _, err = db.Update(ctx, "trades", in.values(), "user_id = ? AND id = ?", userID, id); err != nil {
		return before, after, err
	}
	var split []string
	if current.Side == Split {
		split = append(split, current.SecurityID)
	}
	if in.Side == Split && !slices.Contains(split, in.SecurityID) {
		split = append(split, in.SecurityID)
	}
	if len(split) > 0 {
		if err = discardProviderPrices(ctx, userID, split...); err != nil {
			return before, after, err
		}
	}
	after, err = existingTrade(ctx, userID, id)
	return before, after, err
}

// DeleteTradeInTx is the checks and the delete of DeleteTrade; it records nothing.
func DeleteTradeInTx(ctx context.Context, userID, id string) (TradeRecord, error) {
	found, err := existingTrade(ctx, userID, id)
	if err != nil {
		return found, err
	}
	current := found.Row
	if err := assertSequence(ctx, userID, sequenceChange{accountID: current.AccountID, securityID: current.SecurityID, excludeID: id}); err != nil {
		return found, err
	}
	if _, err := db.Delete(ctx, "trades", "user_id = ? AND id = ?", userID, id); err != nil {
		return found, err
	}
	if current.Side == Split {
		err = discardProviderPrices(ctx, userID, current.SecurityID)
	}
	return found, err
}

func CreateTrade(ctx context.Context, userID, accountID string, in TradeInput) (TradeView, error) {
	var id string
	err := db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		t, err := CreateTradeInTx(ctx, userID, accountID, in, KeptTrade{})
		if err != nil {
			return err
		}
		id = t.Row.ID
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "trade.create", EntityID: id,
			Summary: audit.DatedSummary(t.SecurityName, t.Row.Date), After: TradeFields(t.Row)})
		return err
	})
	if err != nil {
		return TradeView{}, err
	}
	return GetTrade(ctx, userID, id)
}

func UpdateTrade(ctx context.Context, userID, id string, in TradeInput) (TradeView, error) {
	err := db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		before, after, err := UpdateTradeInTx(ctx, userID, id, in)
		if err != nil {
			return err
		}
		b, a := TradeFields(before.Row), TradeFields(after.Row)
		b["securityCurrency"], a["securityCurrency"] = before.SecurityCurrency, after.SecurityCurrency
		// The account names the currency of the amounts. A trade moved back to
		// its security needs the one the price was read in.
		keep := []string{"accountId"}
		if before.Row.SecurityID != after.Row.SecurityID {
			keep = append(keep, "securityCurrency")
		}
		return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "trade.update", EntityID: id,
			Summary: audit.DatedSummary(after.SecurityName, after.Row.Date)}, b, a, keep...)
	})
	if err != nil {
		return TradeView{}, err
	}
	return GetTrade(ctx, userID, id)
}

func DeleteTrade(ctx context.Context, userID, id string) error {
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		t, err := DeleteTradeInTx(ctx, userID, id)
		if err != nil {
			return err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "trade.delete", EntityID: id,
			Summary: audit.DatedSummary(t.SecurityName, t.Row.Date), Before: DeletedTrade(t)})
		return err
	})
}
