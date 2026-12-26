package investments

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/db"
)

// LoadHoldingsInputs loads the holdings of several accounts with three queries.
// Accounts without trades dated <= to are absent from the result.
func LoadHoldingsInputs(ctx context.Context, userID string, accountIDs []string, to string) (map[string]*HoldingsInput, error) {
	out := map[string]*HoldingsInput{}
	if len(accountIDs) == 0 {
		return out, nil
	}
	type row struct {
		AccountID        string `db:"account_id"`
		AccountCurrency  string `db:"account_currency"`
		SecurityName     string `db:"security_name"`
		SecurityCurrency string `db:"security_currency"`
		HoldingTrade
	}
	rows, err := db.All[row](ctx, `SELECT t.account_id, a.currency AS account_currency, s.name AS security_name, s.currency AS security_currency, `+
		db.Cols[HoldingTrade]("t")+` FROM trades t JOIN accounts a ON a.id = t.account_id JOIN securities s ON s.id = t.security_id
		WHERE t.user_id = ? AND t.account_id IN (?) AND t.date <= ?`, userID, accountIDs, to)
	if err != nil || len(rows) == 0 {
		return out, err
	}
	var securityIDs, currencies []string
	seen := map[string]bool{}
	note := func(list *[]string, kind, v string) {
		if !seen[kind+v] {
			seen[kind+v] = true
			*list = append(*list, v)
		}
	}
	for _, r := range rows {
		note(&securityIDs, "security ", r.SecurityID)
		note(&currencies, "currency ", r.AccountCurrency)
		note(&currencies, "currency ", r.SecurityCurrency)
	}
	prices := map[string][]HoldingPrice{}
	priceRows, err := db.All[HoldingPrice](ctx, "SELECT security_id, date, price, source FROM security_prices WHERE user_id = ? AND security_id IN (?) AND date <= ?",
		userID, securityIDs, to)
	if err != nil {
		return nil, err
	}
	for _, p := range priceRows {
		prices[p.SecurityID] = append(prices[p.SecurityID], p)
	}
	fx, err := db.All[HoldingFxRate](ctx, "SELECT base, quote, date, rate, source FROM fx_rates WHERE user_id = ? AND base IN (?) AND quote IN (?) AND date <= ?",
		userID, currencies, currencies, to)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		in := out[r.AccountID]
		if in == nil {
			in = &HoldingsInput{AccountCurrency: r.AccountCurrency}
			out[r.AccountID] = in
		}
		in.Trades = append(in.Trades, r.HoldingTrade)
		if !holds(in.Securities, r.SecurityID) {
			in.Securities = append(in.Securities, HoldingSecurity{r.SecurityID, r.SecurityName, r.SecurityCurrency})
			in.Prices = append(in.Prices, prices[r.SecurityID]...)
		}
	}
	for _, in := range out {
		relevant := map[string]bool{in.AccountCurrency: true}
		for _, s := range in.Securities {
			relevant[s.Currency] = true
		}
		for _, r := range fx {
			if relevant[r.Base] && relevant[r.Quote] {
				in.Fx = append(in.Fx, r)
			}
		}
	}
	return out, nil
}

func holds(list []HoldingSecurity, id string) bool {
	for _, s := range list {
		if s.ID == id {
			return true
		}
	}
	return false
}

// LatestActivity is, per account with trades, the newest date up to today of a
// trade or of a manual price of a security the account still holds. Fetched
// prices arrive without the user looking at the account, so they never count.
func LatestActivity(ctx context.Context, userID string, accountIDs []string, today string) (map[string]string, error) {
	out := map[string]string{}
	if len(accountIDs) == 0 {
		return out, nil
	}
	type row struct {
		AccountID string `db:"account_id"`
		HoldingTrade
	}
	rows, err := db.All[row](ctx, "SELECT t.account_id, "+db.Cols[HoldingTrade]("t")+" FROM trades t WHERE t.user_id = ? AND t.account_id IN (?) AND t.date <= ?",
		userID, accountIDs, today)
	if err != nil {
		return nil, err
	}
	type key struct{ account, security string }
	grouped := map[key][]HoldingTrade{}
	for _, r := range rows {
		k := key{r.AccountID, r.SecurityID}
		grouped[k] = append(grouped[k], r.HoldingTrade)
		out[r.AccountID] = max(out[r.AccountID], r.Date)
	}
	held := map[key]bool{}
	var ids []string
	for k, list := range grouped {
		n, err := HeldQuantity(list)
		if err != nil {
			return nil, err
		}
		if n > 0 {
			held[k] = true
			ids = append(ids, k.security)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	type last struct {
		SecurityID string `db:"security_id"`
		Date       string `db:"date"`
	}
	manual, err := db.All[last](ctx, `SELECT security_id, max(date) AS date FROM security_prices
		WHERE user_id = ? AND source = 'manual' AND security_id IN (?) AND date <= ? GROUP BY security_id`, userID, ids, today)
	if err != nil {
		return nil, err
	}
	for _, m := range manual {
		for k := range held {
			if k.security == m.SecurityID {
				out[k.account] = max(out[k.account], m.Date)
			}
		}
	}
	return out, nil
}
