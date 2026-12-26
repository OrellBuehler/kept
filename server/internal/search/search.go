// Package search finds accounts, bills and payments by one query.
package search

import (
	"context"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/money"
)

const (
	AccountLimit = 5
	BillLimit    = 8
	PaymentLimit = 12

	minQueryLength = 2
	maxQueryLength = 200
	// The decimals an amount bound of the payments list may have.
	boundPrecision = 4
)

type Institution struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Color       *string `json:"color"`
	LogoVersion *string `json:"logoVersion"`
}

type AccountMatch struct {
	ID          string       `db:"id" json:"id"`
	Name        string       `db:"name" json:"name"`
	Type        string       `db:"type" json:"type"`
	Currency    string       `db:"currency" json:"currency"`
	IBAN        *string      `db:"iban" json:"iban"`
	Archived    bool         `db:"archived" json:"archived"`
	Institution *Institution `json:"institution"`
}

type Accounts struct {
	Items []AccountMatch `json:"items"`
	Total int            `json:"total"`
}

type Bills struct {
	Items []bills.WithStatus `json:"items"`
	Total int                `json:"total"`
	// InList is whether the bills list finds the same set for the query.
	InList bool `json:"inList"`
}

// AllPayments is how the payments page can show the same set.
type AllPayments struct {
	Q       *string `json:"q,omitempty"`
	AtLeast *string `json:"atLeast,omitempty"`
	AtMost  *string `json:"atMost,omitempty"`
}

type Payments struct {
	Items []ledger.PaymentView `json:"items"`
	Total int                  `json:"total"`
	// All is nil when the payments page cannot show the same set.
	All *AllPayments `json:"all"`
}

type Results struct {
	Q        string   `json:"q"`
	TooShort bool     `json:"tooShort"`
	Accounts Accounts `json:"accounts"`
	Bills    Bills    `json:"bills"`
	Payments Payments `json:"payments"`
}

func searchAccounts(ctx context.Context, userID, q string) (Accounts, error) {
	conditions := []string{db.LikeContains("a.name"), db.LikeContains("i.name")}
	args := []any{userID, userID, db.ContainsArg(q), db.ContainsArg(q)}
	if compact := js.StripSpace(q); js.Len(compact) >= ledger.MinIdentifierSearch {
		terms := []string{q}
		if compact != q {
			terms = append(terms, compact)
		}
		for _, term := range terms {
			conditions = append(conditions, db.LikeContains("a.iban"))
			args = append(args, db.ContainsArg(term))
		}
	}
	type row struct {
		AccountMatch
		InstitutionID          *string `db:"institution_id"`
		InstitutionName        *string `db:"institution_name"`
		InstitutionColor       *string `db:"institution_color"`
		InstitutionLogoVersion *string `db:"institution_logo_version"`
	}
	rows, err := db.All[row](ctx, `SELECT a.id, a.name, a.type, a.currency, a.iban, a.archived, i.id AS institution_id, i.name AS institution_name,
		i.color AS institution_color, i.logo_version AS institution_logo_version
		FROM accounts a LEFT JOIN institutions i ON i.id = a.institution_id AND i.user_id = ?
		WHERE a.user_id = ? AND (`+strings.Join(conditions, " OR ")+`) ORDER BY a.archived, a.sort_order, a.name, a.id`, args...)
	out := Accounts{Items: []AccountMatch{}, Total: len(rows)}
	for _, r := range rows[:min(len(rows), AccountLimit)] {
		a := r.AccountMatch
		if r.InstitutionID != nil {
			a.Institution = &Institution{*r.InstitutionID, *r.InstitutionName, r.InstitutionColor, r.InstitutionLogoVersion}
		}
		out.Items = append(out.Items, a)
	}
	return out, err
}

// amountIn reads q as an amount in the minor units of currency, without its sign.
func amountIn(q, currency string) (int64, bool) {
	v, problem := form.ParseMoney(q, currency)
	return max(v, -v), problem == ""
}

func searchBills(ctx context.Context, userID, q string) (Bills, error) {
	views, err := bills.Views(ctx, userID, clock.Today())
	if err != nil {
		return Bills{}, err
	}
	query := bills.ListFilter{Q: q, Status: "all"}
	listed := bills.Filter(views, query, bills.FilterOptions{})
	// The list reads every amount with two decimals; here each bill's currency counts.
	byText := jsonx.Set{}
	for _, v := range bills.Filter(views, query, bills.FilterOptions{Hidden: []string{"amounts"}}) {
		byText.Add(v.ID)
	}
	matches := slices.DeleteFunc(bills.Filter(views, bills.ListFilter{Status: "all"}, bills.FilterOptions{}), func(v bills.WithStatus) bool {
		if byText.Has(v.ID) {
			return false
		}
		if v.Amount == nil {
			return true
		}
		amount, ok := amountIn(q, v.Currency)
		return !ok || max(*v.Amount, -*v.Amount) != amount
	})
	ids := jsonx.Set{}
	for _, v := range matches {
		ids.Add(v.ID)
	}
	inList := len(listed) == len(ids) && !slices.ContainsFunc(listed, func(v bills.WithStatus) bool { return !ids.Has(v.ID) })
	return Bills{matches[:min(len(matches), BillLimit)], len(matches), inList}, nil
}

// condition is a part of a WHERE clause on transactions t.
type condition struct {
	sql  string
	args []any
}

func amountCondition(ctx context.Context, userID, q string) (condition, error) {
	currencies, err := db.All[string](ctx, "SELECT DISTINCT currency FROM transactions WHERE user_id = ? ORDER BY currency", userID)
	var parts []string
	var out condition
	for _, currency := range currencies {
		if amount, ok := amountIn(q, currency); ok {
			parts = append(parts, "(t.currency = ? AND t.amount IN (?, ?))")
			out.args = append(out.args, currency, amount, -amount)
		}
	}
	if len(parts) > 0 {
		out.sql = "(" + strings.Join(parts, " OR ") + ")"
	}
	return out, err
}

func countPayments(ctx context.Context, userID string, c condition) (int, error) {
	q, args := "SELECT count(*) FROM transactions t WHERE t.user_id = ?", []any{userID}
	if c.sql != "" {
		q, args = q+" AND "+c.sql, append(args, c.args...)
	}
	return db.Value[int](ctx, q, args...)
}

func allPayments(ctx context.Context, userID, q string, total int, text, amount condition) (*AllPayments, error) {
	if amount.sql == "" {
		return &AllPayments{Q: &q}, nil
	}
	bound := strings.Map(func(r rune) rune {
		if js.IsSpace(r) || r == '\'' || r == '’' {
			return -1
		}
		return r
	}, q)
	bound = strings.Replace(bound, ",", ".", 1)
	if bound != "" && (bound[0] == '+' || bound[0] == '-') {
		bound = bound[1:]
	}
	if _, err := money.Parse(bound, boundPrecision); err == nil {
		// The list compares amounts in its own way, so what it would show is counted.
		sql, args, err := ledger.PaymentAmountCondition(ctx, userID, ledger.PaymentFilters{AtLeast: &bound, AtMost: &bound})
		if err != nil {
			return nil, err
		}
		n, err := countPayments(ctx, userID, amount)
		if err != nil {
			return nil, err
		}
		if n == total {
			listed, err := countPayments(ctx, userID, condition{sql, args})
			if err != nil {
				return nil, err
			}
			if listed == total {
				return &AllPayments{AtLeast: &bound, AtMost: &bound}, nil
			}
		}
	}
	n, err := countPayments(ctx, userID, text)
	if err != nil || n != total {
		return nil, err
	}
	return &AllPayments{Q: &q}, nil
}

func searchPayments(ctx context.Context, userID, q string) (Payments, error) {
	var out Payments
	textSQL, textArgs := ledger.TextCondition("t", q)
	text := condition{textSQL, textArgs}
	amount, err := amountCondition(ctx, userID, q)
	if err != nil {
		return out, err
	}
	both := text
	if amount.sql != "" {
		both = condition{"(" + text.sql + " OR " + amount.sql + ")", slices.Concat(text.args, amount.args)}
	}
	if out.Total, err = countPayments(ctx, userID, both); err != nil {
		return out, err
	}
	type row struct {
		ledger.TransactionRow
		AccountName  string  `db:"account_name"`
		AccountType  string  `db:"account_type"`
		CategoryName *string `db:"category_name"`
	}
	rows, err := db.All[row](ctx, "SELECT "+ledger.TransactionColumns("t")+", a.name AS account_name, a.type AS account_type, c.name AS category_name"+
		" FROM transactions t INNER JOIN accounts a ON a.id = t.account_id AND a.user_id = ?"+
		" LEFT JOIN categories c ON c.id = t.category_id AND c.user_id = ?"+
		" WHERE t.user_id = ? AND "+both.sql+" ORDER BY "+ledger.PaymentOrderBy("date", "desc")+" LIMIT ?",
		slices.Concat([]any{userID, userID, userID}, both.args, []any{PaymentLimit})...)
	if err != nil {
		return out, err
	}
	plain := make([]ledger.TransactionRow, len(rows))
	for i, r := range rows {
		plain[i] = r.TransactionRow
	}
	views, err := ledger.Decorate(ctx, userID, plain)
	if err != nil {
		return out, err
	}
	out.Items = make([]ledger.PaymentView, len(rows))
	for i, r := range rows {
		out.Items[i] = ledger.PaymentView{TransactionView: views[i], AccountName: r.AccountName, AccountType: r.AccountType, CategoryName: r.CategoryName}
	}
	out.All, err = allPayments(ctx, userID, q, out.Total, text, amount)
	return out, err
}

// Everything is the accounts, bills and payments of the user matching input, the
// first few of each.
func Everything(ctx context.Context, userID, input string) (*Results, error) {
	q := js.Trim(js.Head(js.Trim(input), maxQueryLength))
	out := &Results{Q: q, Accounts: Accounts{Items: []AccountMatch{}}, Bills: Bills{Items: []bills.WithStatus{}, InList: true},
		Payments: Payments{Items: []ledger.PaymentView{}}}
	if js.Len(q) < minQueryLength {
		out.TooShort = q != ""
		return out, nil
	}
	var err error
	if out.Accounts, err = searchAccounts(ctx, userID, q); err != nil {
		return nil, err
	}
	if out.Bills, err = searchBills(ctx, userID, q); err != nil {
		return nil, err
	}
	out.Payments, err = searchPayments(ctx, userID, q)
	return out, err
}
