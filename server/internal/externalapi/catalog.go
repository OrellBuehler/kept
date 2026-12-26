package externalapi

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/recurring"
	"github.com/OrellBuehler/kept/server/internal/visibility"
)

type Category struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// ParentID is nil for a top-level category, and for a subcategory whose parent the token may not see.
	ParentID  *string `json:"parentId"`
	Kind      string  `json:"kind"`
	Color     *string `json:"color"`
	UpdatedAt string  `json:"updatedAt"`
}

type Account struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Currency  string `json:"currency"`
	Type      string `json:"type"`
	Archived  bool   `json:"archived"`
	UpdatedAt string `json:"updatedAt"`
	sortOrder int64
}

type RecurringSeries struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Name     string `json:"name"`
	Cadence  string `json:"cadence"`
	Currency string `json:"currency"`
	// Amount is the typical amount per occurrence, negative for payments.
	Amount        int64  `json:"amount"`
	MonthlyCost   int64  `json:"monthlyCost"`
	AnnualCost    int64  `json:"annualCost"`
	FirstDate     string `json:"firstDate"`
	LastDate      string `json:"lastDate"`
	LastAmount    int64  `json:"lastAmount"`
	Occurrences   int64  `json:"occurrences"`
	NextExpected  string `json:"nextExpected"`
	Overdue       bool   `json:"overdue"`
	AccountClosed bool   `json:"accountClosed"`
	UpdatedAt     string `json:"updatedAt"`
}

type RecurringQuery struct {
	Paging
	Status *string `json:"status"`
}

func ParseListQuery(p *form.Parser) Paging { return parsePaging(p) }

func ParseRecurringQuery(p *form.Parser) RecurringQuery {
	q := RecurringQuery{Paging: parsePaging(p)}
	q.Status = p.Maybe("status").OneOf([]string{"suggested", "confirmed", "dismissed"}).Ptr()
	return q
}

func ListCategories(ctx context.Context, userID string, v *visibility.Visibility, q Paging) (Page[Category], error) {
	empty := Page[Category]{Items: []Category{}}
	cond, args := "", []any{userID}
	if v.CategoryIDs != nil {
		if len(v.CategoryIDs) == 0 {
			return empty, nil
		}
		cond = " AND id IN (?)"
		args = append(args, v.CategoryIDs)
	}
	rows, err := db.All[model.Category](ctx, "SELECT "+db.Cols[model.Category]("")+" FROM categories WHERE user_id = ?"+cond, args...)
	if err != nil {
		return empty, err
	}
	visible := map[string]bool{}
	for _, r := range rows {
		visible[r.ID] = true
	}
	items := []Category{}
	for _, r := range rows {
		if !q.since(r.UpdatedAt) {
			continue
		}
		c := Category{ID: r.ID, Name: r.Name, Kind: r.Kind, Color: r.Color, UpdatedAt: r.UpdatedAt.ISO()}
		if r.ParentID != nil && visible[*r.ParentID] {
			c.ParentID = r.ParentID
		}
		items = append(items, c)
	}
	return PageInMemory(items, func(c Category) Key { return Key{c.Name, c.ID} }, 2, deref(q.Limit), q.Cursor)
}

func ListAccounts(ctx context.Context, userID string, v *visibility.Visibility, q Paging) (Page[Account], error) {
	cond, extra := v.Accounts("a")
	rows, err := db.All[model.Account](ctx, "SELECT "+db.Cols[model.Account]("a")+" FROM accounts a WHERE a.user_id = ?"+cond, append([]any{userID}, extra...)...)
	if err != nil {
		return Page[Account]{}, err
	}
	items := []Account{}
	for _, r := range rows {
		if q.since(r.UpdatedAt) {
			items = append(items, Account{r.ID, r.Name, r.Currency, r.Type, r.Archived, r.UpdatedAt.ISO(), r.SortOrder})
		}
	}
	return PageInMemory(items, func(a Account) Key { return Key{a.sortOrder, a.Name, a.ID} }, 3, deref(q.Limit), q.Cursor)
}

func ListRecurring(ctx context.Context, userID string, v *visibility.Visibility, q RecurringQuery) (Page[RecurringSeries], error) {
	var none Page[RecurringSeries]
	// Series are detected across every category and account, so a restricted token may not read them.
	if v.Restricted() {
		return none, apiError(403, "Recurring series are not available to tokens limited to categories or accounts.")
	}
	views, err := recurring.ListRecurring(ctx, userID, clock.Today())
	if err != nil {
		return none, err
	}
	type changed struct {
		ID        string     `db:"id"`
		UpdatedAt db.Instant `db:"updated_at"`
	}
	times, err := db.All[changed](ctx, "SELECT id, updated_at FROM recurring_series WHERE user_id = ?", userID)
	if err != nil {
		return none, err
	}
	updated := map[string]db.Instant{}
	for _, t := range times {
		updated[t.ID] = t.UpdatedAt
	}
	items := []RecurringSeries{}
	for _, s := range views {
		at, ok := updated[s.ID]
		if q.Status != nil && s.Status != *q.Status || !ok || !q.since(at) {
			continue
		}
		items = append(items, RecurringSeries{
			ID: s.ID, Status: s.Status, Name: s.Name, Cadence: s.Cadence, Currency: s.Currency, Amount: s.Amount,
			MonthlyCost: s.MonthlyCost, AnnualCost: s.AnnualCost, FirstDate: s.FirstDate, LastDate: s.LastDate,
			LastAmount: s.LastAmount, Occurrences: s.Occurrences, NextExpected: s.NextExpected, Overdue: s.Overdue,
			AccountClosed: s.AccountClosed, UpdatedAt: at.ISO(),
		})
	}
	return PageInMemory(items, func(s RecurringSeries) Key { return Key{s.NextExpected, s.Name, s.ID} }, 3, deref(q.Limit), q.Cursor)
}
