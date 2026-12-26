package ledger

import (
	"context"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/transfers"
)

// PaymentView is a payment as the all-accounts list shows it: the transaction
// plus the names a row needs.
type PaymentView struct {
	TransactionView
	AccountName  string  `json:"accountName"`
	AccountType  string  `json:"accountType"`
	CategoryName *string `json:"categoryName"`
}

type PaymentPage struct {
	Items     []PaymentView `json:"items"`
	Total     int           `json:"total"`
	Page      int           `json:"page"`
	PageSize  int           `json:"pageSize"`
	PageCount int           `json:"pageCount"`
}

type PaymentOptions struct {
	Filters PaymentFilters `json:"filters"`
	Sort    string         `json:"sort"`
	Order   string         `json:"order"`
	Page    int            `json:"page"`
	// PageSize 0 is DefaultPageSize.
	PageSize int `json:"pageSize"`
}

type TransferTotals struct {
	Count   int   `json:"count"`
	Inflow  int64 `json:"inflow"`
	Outflow int64 `json:"outflow"`
}

// CurrencyTotal is money in and out of the filtered payments in one currency;
// currencies are never added up. Inflow sums the payments above zero, Outflow
// those below (zero or negative).
type CurrencyTotal struct {
	Currency string `json:"currency"`
	Count    int    `json:"count"`
	Inflow   int64  `json:"inflow"`
	Outflow  int64  `json:"outflow"`
	// Transfers is the part of the above that moves money between the user's own accounts.
	Transfers TransferTotals `json:"transfers"`
}

const nothing = "t.id = ''"

// PaymentOrderBy is the ORDER BY of a payment list (transactions t, accounts a):
// always total, newest first unless the sort is by date. Names sort without
// regard to case; a payment without counterparty sorts last in both orders.
func PaymentOrderBy(sort, order string) string {
	if sort == "" {
		sort = DefaultPaymentSort
	}
	if order == "" {
		order = defaultOrder(sort)
	}
	dir := " DESC"
	if order == "asc" {
		dir = " ASC"
	}
	const newestFirst = "t.booking_date DESC, t.seq DESC, t.id DESC"
	switch sort {
	case "amount":
		return "t.amount" + dir + ", " + newestFirst
	case "counterparty":
		return "t.counterparty_name IS NULL, lower(t.counterparty_name)" + dir + ", " + newestFirst
	case "account":
		return "lower(a.name)" + dir + ", a.id, " + newestFirst
	}
	return "t.booking_date" + dir + ", t.seq" + dir + ", t.id" + dir
}

// PaymentAmountCondition reads the amount bounds of the filters in the currency
// of each account; "" when there are none.
func PaymentAmountCondition(ctx context.Context, userID string, f PaymentFilters) (string, []any, error) {
	if f.MinAmount == nil && f.MaxAmount == nil && f.AtLeast == nil && f.AtMost == nil {
		return "", nil, nil
	}
	currencies, err := db.All[string](ctx, "SELECT DISTINCT currency FROM accounts WHERE user_id = ? ORDER BY currency", userID)
	if err != nil {
		return "", nil, err
	}
	if len(currencies) == 0 {
		return nothing, nil, nil
	}
	var parts []string
	var args []any
	for _, currency := range currencies {
		var bad error
		bound := func(raw *string, isMin bool) *int64 {
			if raw == nil {
				return nil
			}
			v, err := BoundIn(*raw, currency, isMin)
			if err != nil {
				bad = err
			}
			return &v
		}
		var c conditions
		c.add("t.currency = ?", currency)
		if v := bound(f.MinAmount, true); v != nil {
			c.add("t.amount >= ?", *v)
		}
		if v := bound(f.MaxAmount, false); v != nil {
			c.add("t.amount <= ?", *v)
		}
		c.absolute("t", bound(f.AtLeast, true), bound(f.AtMost, false))
		if bad != nil {
			return "", nil, bad
		}
		parts = append(parts, "("+c.sql()+")")
		args = append(args, c.args...)
	}
	return "(" + strings.Join(parts, " OR ") + ")", args, nil
}

// categoryIDsOf is the chosen category, with its subcategories unless Direct.
func categoryIDsOf(ctx context.Context, userID string, f PaymentFilters) ([]string, error) {
	q, args := "SELECT id FROM categories WHERE user_id = ? AND (id = ?", []any{userID, *f.CategoryID}
	if f.Direct == nil || !*f.Direct {
		q, args = q+" OR parent_id = ?", append(args, *f.CategoryID)
	}
	return db.All[string](ctx, q+") ORDER BY id", args...)
}

// matchedAmounts is, of every split payment the filters match, the sum of the
// parts the category filters are about; nothing without one.
func matchedAmounts(ctx context.Context, userID string, f PaymentFilters, where *conditions) (func([]transfers.TransferRow) []transfers.TransferRow, error) {
	keep := func(rows []transfers.TransferRow) []transfers.TransferRow { return rows }
	if f.CategoryID == nil && f.Uncategorized == nil {
		return keep, nil
	}
	var ids []string
	if f.CategoryID != nil {
		var err error
		if ids, err = categoryIDsOf(ctx, userID, f); err != nil {
			return nil, err
		}
	}
	splits, err := LoadSplits(ctx, userID, where.sql(), where.args...)
	if err != nil || len(splits) == 0 {
		return keep, err
	}
	type own struct {
		ID         string  `db:"id"`
		CategoryID *string `db:"category_id"`
	}
	filed, err := db.All[own](ctx, "SELECT t.id, t.category_id FROM transactions t WHERE "+where.sql(), where.args...)
	if err != nil {
		return nil, err
	}
	categoryOf := map[string]*string{}
	for _, r := range filed {
		categoryOf[r.ID] = r.CategoryID
	}
	matches := func(p CategoryPart) bool {
		return (f.CategoryID == nil || p.CategoryID != nil && slices.Contains(ids, *p.CategoryID)) &&
			(f.Uncategorized == nil || *f.Uncategorized == (p.CategoryID == nil))
	}
	return func(rows []transfers.TransferRow) []transfers.TransferRow {
		for i, r := range rows {
			parts, ok := splits[r.ID]
			if !ok {
				continue
			}
			rows[i].Amount = 0
			for _, p := range CategoryParts(r.Amount, categoryOf[r.ID], parts) {
				if matches(p) {
					rows[i].Amount += p.Amount
				}
			}
		}
		return rows
	}, nil
}

func paymentWhere(ctx context.Context, userID string, f PaymentFilters) (*conditions, error) {
	c := &conditions{}
	c.add("t.user_id = ?", userID)
	c.filters("t", TransactionFilters{From: f.From, To: f.To, Q: f.Q})
	amount, args, err := PaymentAmountCondition(ctx, userID, f)
	if err != nil {
		return nil, err
	}
	if amount != "" {
		c.add(amount, args...)
	}
	in := func(column string, ids []string) {
		if len(ids) == 0 {
			c.add(nothing)
		} else {
			c.add(column+" IN (?)", ids)
		}
	}
	if f.AccountIDs != nil {
		in("t.account_id", f.AccountIDs)
	}
	// A payment matches by its own category or by one of its parts.
	orPart := func(own string, ownArgs []any, part string, partArgs ...any) {
		exists, args := HasSplit(userID, part, partArgs...)
		c.add("("+own+" OR "+exists+")", append(ownArgs, args...)...)
	}
	if f.CategoryID != nil {
		ids, err := categoryIDsOf(ctx, userID, f)
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			c.add(nothing)
		} else {
			orPart("t.category_id IN (?)", []any{ids}, "s.category_id IN (?)", ids)
		}
	}
	if f.Currency != nil {
		c.add("t.currency = ?", *f.Currency)
	}
	if f.Uncategorized != nil {
		null := "IS NOT NULL"
		if *f.Uncategorized {
			null = "IS NULL"
		}
		orPart("t.category_id "+null, nil, "s.category_id "+null)
	}
	switch str(f.Direction) {
	case "in":
		c.add("t.amount > 0")
	case "out":
		c.add("t.amount < 0")
	}
	return c, nil
}

const ownAccount = " FROM transactions t INNER JOIN accounts a ON a.id = t.account_id AND a.user_id = ?"

// leavesOutTransfers: uncategorized means "needs a category", which a transfer
// between own accounts does not.
func (f PaymentFilters) leavesOutTransfers() bool {
	return f.Uncategorized != nil && *f.Uncategorized || f.Transfers != nil && !*f.Transfers
}

// matchingRows are the matching payments with just the columns that deciding on
// transfers and adding up take.
func matchingRows(ctx context.Context, userID string, where *conditions, orderBy string) ([]transfers.TransferRow, error) {
	q := "SELECT t.id, t.account_id, t.amount, t.currency, t.reference, t.counterparty_iban, t.source" + ownAccount + " WHERE " + where.sql()
	if orderBy != "" {
		q += " ORDER BY " + orderBy
	}
	return db.All[transfers.TransferRow](ctx, q, append([]any{userID}, where.args...)...)
}

// ListAllTransactions is every transaction of every account of the user, paged.
// With `uncategorized` or `transfers: false`, transfers between own accounts are
// left out; which rows are transfers is decided in code, so every matching row
// is read then.
func ListAllTransactions(ctx context.Context, userID string, opts PaymentOptions) (*PaymentPage, error) {
	where, err := paymentWhere(ctx, userID, opts.Filters)
	if err != nil {
		return nil, err
	}
	orderBy := PaymentOrderBy(opts.Sort, opts.Order)
	pageSize := opts.PageSize
	if pageSize == 0 {
		pageSize = DefaultPageSize
	}
	pageSize = max(1, pageSize)

	var listed []transfers.TransferRow
	var total int
	leaveOut := opts.Filters.leavesOutTransfers()
	if leaveOut {
		exclusion, err := transfers.LoadTransferExclusion(ctx, userID)
		if err != nil {
			return nil, err
		}
		rows, err := matchingRows(ctx, userID, where, orderBy)
		if err != nil {
			return nil, err
		}
		listed = slices.DeleteFunc(rows, exclusion.IsTransfer)
		total = len(listed)
	} else if total, err = db.Value[int](ctx, "SELECT count(*) FROM transactions t WHERE "+where.sql(), where.args...); err != nil {
		return nil, err
	}
	page, pageCount := pageOf(total, opts.Page, pageSize)
	offset := (page - 1) * pageSize
	if leaveOut {
		ids := []string{}
		for _, r := range listed[min(offset, len(listed)):min(offset+pageSize, len(listed))] {
			ids = append(ids, r.ID)
		}
		where = &conditions{}
		where.add("t.user_id = ?", userID)
		where.add("t.id IN (?)", ids)
		offset = 0
	}
	type row struct {
		TransactionRow
		AccountName  string  `db:"account_name"`
		AccountType  string  `db:"account_type"`
		CategoryName *string `db:"category_name"`
	}
	args := append([]any{userID, userID}, where.args...)
	rows, err := db.All[row](ctx, "SELECT "+TransactionColumns("t")+", a.name AS account_name, a.type AS account_type, c.name AS category_name"+
		ownAccount+" LEFT JOIN categories c ON c.id = t.category_id AND c.user_id = ? WHERE "+where.sql()+
		" ORDER BY "+orderBy+" LIMIT ? OFFSET ?", append(args, pageSize, offset)...)
	if err != nil {
		return nil, err
	}
	plain := make([]TransactionRow, len(rows))
	for i, r := range rows {
		plain[i] = r.TransactionRow
	}
	views, err := Decorate(ctx, userID, plain)
	if err != nil {
		return nil, err
	}
	items := make([]PaymentView, len(rows))
	for i, r := range rows {
		items[i] = PaymentView{views[i], r.AccountName, r.AccountType, r.CategoryName}
	}
	return &PaymentPage{items, total, page, pageSize, pageCount}, nil
}

// PaymentTotals is money in and out of everything the filters match (not just a
// page), per currency, by currency code. With a category filter, a split payment
// counts with the matching parts only.
func PaymentTotals(ctx context.Context, userID string, filters PaymentFilters) ([]CurrencyTotal, error) {
	where, err := paymentWhere(ctx, userID, filters)
	if err != nil {
		return nil, err
	}
	matchedOnly, err := matchedAmounts(ctx, userID, filters, where)
	if err != nil {
		return nil, err
	}
	exclusion, err := transfers.LoadTransferExclusion(ctx, userID)
	if err != nil {
		return nil, err
	}
	rows, err := matchingRows(ctx, userID, where, "")
	if err != nil {
		return nil, err
	}
	if filters.leavesOutTransfers() {
		rows = slices.DeleteFunc(rows, exclusion.IsTransfer)
	}
	rows = matchedOnly(rows)
	sums := map[string]*CurrencyTotal{}
	for _, r := range rows {
		s := sums[r.Currency]
		if s == nil {
			s = &CurrencyTotal{Currency: r.Currency}
			sums[r.Currency] = s
		}
		add := func(count *int, inflow, outflow *int64) {
			*count++
			if r.Amount > 0 {
				*inflow += r.Amount
			} else {
				*outflow += r.Amount
			}
		}
		add(&s.Count, &s.Inflow, &s.Outflow)
		if !filters.leavesOutTransfers() && exclusion.IsTransfer(r) {
			add(&s.Transfers.Count, &s.Transfers.Inflow, &s.Transfers.Outflow)
		}
	}
	codes := jsonx.SortedKeys(sums)
	slices.SortFunc(codes, js.Compare)
	out := make([]CurrencyTotal, len(codes))
	for i, c := range codes {
		out[i] = *sums[c]
	}
	return out, nil
}

type PaymentAccount struct {
	ID       string `db:"id" json:"id"`
	Name     string `db:"name" json:"name"`
	Type     string `db:"type" json:"type"`
	Currency string `db:"currency" json:"currency"`
	Archived bool   `db:"archived" json:"archived"`
}

// ListPaymentAccounts is every account of the user for the account filter,
// archived ones too: their payments are still listed.
func ListPaymentAccounts(ctx context.Context, userID string) ([]PaymentAccount, error) {
	return db.All[PaymentAccount](ctx, "SELECT id, name, type, currency, archived FROM accounts WHERE user_id = ? ORDER BY sort_order, name, id", userID)
}
