// Package budgets keeps the monthly budgets of expense categories and reports
// what was spent against them.
package budgets

import (
	"cmp"
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/transfers"
)

type BudgetView struct {
	ID         string `db:"id" json:"id"`
	CategoryID string `db:"category_id" json:"categoryId"`
	Currency   string `db:"currency" json:"currency"`
	Amount     int64  `db:"amount" json:"amount"`
}

type BudgetInput struct {
	CategoryID string `json:"categoryId"`
	Currency   string `json:"currency"`
	Amount     int64  `json:"amount"`
}

func ParseBudget(p *form.Parser) BudgetInput {
	in := BudgetInput{CategoryID: form.ID(p, "categoryId"), Currency: p.Str("currency").Currency().Get()}
	amount := p.Str("amount").Get()
	if !p.OK() {
		return in
	}
	value, problem := form.ParseMoney(amount, in.Currency)
	if problem == "" && value <= 0 {
		problem = "The budget must be greater than zero."
	}
	if problem != "" {
		p.Fail("amount", problem)
	}
	in.Amount = value
	return in
}

func (in BudgetInput) values() db.Values {
	return db.Values{"category_id": in.CategoryID, "currency": in.Currency, "amount": in.Amount}
}

func fields(categoryID, currency string, amount int64) audit.Snapshot {
	return audit.Snapshot{"categoryId": categoryID, "currency": currency, "amount": amount}
}

var columns = db.Cols[BudgetView]("b")

func ListBudgets(ctx context.Context, userID string) ([]BudgetView, error) {
	return db.All[BudgetView](ctx, "SELECT "+columns+" FROM budgets b WHERE b.user_id = ? ORDER BY b.category_id, b.currency", userID)
}

func getBudget(ctx context.Context, userID, id string) (*BudgetView, error) {
	row, err := db.First[BudgetView](ctx, "SELECT "+columns+" FROM budgets b WHERE b.user_id = ? AND b.id = ? LIMIT 1", userID, id)
	if err == nil && row == nil {
		err = errs.NotFound("Budget")
	}
	return row, err
}

func assertBudgetable(ctx context.Context, userID, categoryID string) error {
	kind, err := db.First[string](ctx, "SELECT kind FROM categories WHERE user_id = ? AND id = ? LIMIT 1", userID, categoryID)
	switch {
	case err != nil:
		return err
	case kind == nil:
		return errs.ForField(errs.Invalid, "Choose a category.", "categoryId")
	case *kind != "expense":
		return errs.ForField(errs.Invalid, "Budgets are for expense categories.", "categoryId")
	}
	return nil
}

func budgetTaken() error {
	return errs.ForField(errs.Conflict, "This category already has a budget in this currency.", "categoryId")
}

func assertUnique(ctx context.Context, userID string, in BudgetInput, exceptID string) error {
	clash, err := db.First[string](ctx, "SELECT id FROM budgets WHERE user_id = ? AND category_id = ? AND currency = ? AND id <> ? LIMIT 1",
		userID, in.CategoryID, in.Currency, exceptID)
	if err == nil && clash != nil {
		err = budgetTaken()
	}
	return err
}

// mapBudgetViolation: the in-transaction check is the friendly path; the unique
// index on (user, category, currency) is the backstop when two writes race, and
// maps to the same error.
func mapBudgetViolation(err error) error {
	if errs.IsUniqueViolation(err) {
		return budgetTaken()
	}
	return err
}

func CreateBudget(ctx context.Context, userID string, in BudgetInput) (*BudgetView, error) {
	created, err := db.TxValue(ctx, locks.Categories(userID), func(ctx context.Context) (*BudgetView, error) {
		if err := assertBudgetable(ctx, userID, in.CategoryID); err != nil {
			return nil, err
		}
		if err := assertUnique(ctx, userID, in, ""); err != nil {
			return nil, err
		}
		v := in.values()
		v["user_id"] = userID
		row, err := db.InsertRow[BudgetView](ctx, "budgets", v)
		if err != nil {
			return nil, err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "budget.create", EntityID: row.ID, After: fields(row.CategoryID, row.Currency, row.Amount)})
		return row, err
	})
	if err != nil {
		return nil, mapBudgetViolation(err)
	}
	return created, nil
}

func UpdateBudget(ctx context.Context, userID, id string, in BudgetInput) (*BudgetView, error) {
	err := db.TxLock(ctx, locks.Categories(userID), func(ctx context.Context) error {
		found, err := getBudget(ctx, userID, id)
		if err != nil {
			return err
		}
		if err := assertBudgetable(ctx, userID, in.CategoryID); err != nil {
			return err
		}
		if err := assertUnique(ctx, userID, in, id); err != nil {
			return err
		}
		if _, err := db.Update(ctx, "budgets", in.values(), "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "budget.update", EntityID: id},
			fields(found.CategoryID, found.Currency, found.Amount), fields(in.CategoryID, in.Currency, in.Amount), "currency")
	})
	if err != nil {
		return nil, mapBudgetViolation(err)
	}
	return getBudget(ctx, userID, id)
}

func DeleteBudget(ctx context.Context, userID, id string) error {
	return db.Tx(ctx, func(ctx context.Context) error {
		found, err := getBudget(ctx, userID, id)
		if err != nil {
			return err
		}
		if _, err := db.Delete(ctx, "budgets", "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "budget.delete", EntityID: id, Before: fields(found.CategoryID, found.Currency, found.Amount)})
		return err
	})
}

type key struct{ category, currency string }

type ownSpent struct {
	categoryID string
	parentID   *string
	currency   string
	// spent is net spending: refunds in the category reduce it.
	spent int64
}

type payment struct {
	transfers.TransferRow
	parts    []ledger.CategoryPart
	shareBps int64
}

// monthPayments are the month's payments with what counts their parts,
// transfers left out.
func monthPayments(ctx context.Context, userID, month string, exclusion *transfers.TransferExclusion) ([]payment, error) {
	first, last := dates.MonthBounds(month)
	splits, err := ledger.LoadSplits(ctx, userID, "t.booking_date >= ? AND t.booking_date <= ?", first, last)
	if err != nil {
		return nil, err
	}
	type row struct {
		transfers.TransferRow
		CategoryID *string `db:"category_id"`
		ShareBps   int64   `db:"share_bps"`
	}
	rows, err := db.All[row](ctx, "SELECT "+db.Cols[transfers.TransferRow]("t")+", t.category_id, a.share_bps FROM transactions t"+
		" INNER JOIN accounts a ON a.id = t.account_id"+
		" WHERE t.user_id = ? AND a.user_id = ? AND t.booking_date >= ? AND t.booking_date <= ?",
		userID, userID, first, last)
	if err != nil {
		return nil, err
	}
	var out []payment
	for _, r := range rows {
		if !exclusion.IsTransfer(r.TransferRow) {
			out = append(out, payment{r.TransferRow, ledger.CategoryParts(r.Amount, r.CategoryID, splits[r.ID]), r.ShareBps})
		}
	}
	return out, nil
}

// ownSpend is the spending booked directly on each expense category in a
// "YYYY-MM" month. Transfers between the user's own accounts do not count,
// linked or not: the same definition as the month totals.
// With basis "share" every transaction is scaled by the ownership share of its
// account (rounded per transaction, see ledger.ShareParts); stored amounts stay
// at 100%.
func ownSpend(ctx context.Context, userID, month, basis string, exclusion *transfers.TransferExclusion) ([]ownSpent, error) {
	type parent struct {
		ID       string  `db:"id"`
		ParentID *string `db:"parent_id"`
	}
	categories, err := db.All[parent](ctx, "SELECT id, parent_id FROM categories WHERE user_id = ? AND kind = 'expense'", userID)
	if err != nil {
		return nil, err
	}
	expense := map[string]*string{}
	for _, c := range categories {
		expense[c.ID] = c.ParentID
	}
	payments, err := monthPayments(ctx, userID, month, exclusion)
	if err != nil {
		return nil, err
	}
	var out []ownSpent
	at := map[key]int{}
	for _, r := range payments {
		parts := r.parts
		if basis == "share" {
			parts = ledger.ShareParts(parts, r.Amount, r.shareBps)
		}
		for _, part := range parts {
			if part.CategoryID == nil {
				continue
			}
			id := *part.CategoryID
			parentID, ok := expense[id]
			if !ok {
				continue
			}
			k := key{id, r.Currency}
			i, ok := at[k]
			if !ok {
				i = len(out)
				at[k] = i
				out = append(out, ownSpent{categoryID: id, parentID: parentID, currency: r.Currency})
			}
			out[i].spent -= part.Amount
		}
	}
	return out, nil
}

// rolledUp is own spending plus that of the category's subcategories.
func rolledUp(own []ownSpent) map[key]int64 {
	out := map[key]int64{}
	for _, r := range own {
		out[key{r.categoryID, r.currency}] += r.spent
		if r.parentID != nil {
			out[key{*r.parentID, r.currency}] += r.spent
		}
	}
	return out
}

type category struct {
	ID       string  `db:"id"`
	Name     string  `db:"name"`
	ParentID *string `db:"parent_id"`
	Color    *string `db:"color"`
	Icon     *string `db:"icon"`
}

func categoriesByID(ctx context.Context, userID string) (map[string]category, error) {
	rows, err := db.All[category](ctx, "SELECT id, name, parent_id, color, icon FROM categories WHERE user_id = ?", userID)
	out := map[string]category{}
	for _, c := range rows {
		out[c.ID] = c
	}
	return out, err
}

type BudgetRow struct {
	BudgetID     string  `json:"budgetId"`
	CategoryID   string  `json:"categoryId"`
	CategoryName string  `json:"categoryName"`
	ParentName   *string `json:"parentName"`
	Color        *string `json:"color"`
	Icon         *string `json:"icon"`
	Budget       int64   `json:"budget"`
	// Spent includes subcategories.
	Spent int64 `json:"spent"`
	// Remaining is budget minus spent; negative when over budget.
	Remaining int64 `json:"remaining"`
	Over      bool  `json:"over"`
}

type UnbudgetedRow struct {
	CategoryID   string  `json:"categoryId"`
	CategoryName string  `json:"categoryName"`
	ParentName   *string `json:"parentName"`
	Color        *string `json:"color"`
	Icon         *string `json:"icon"`
	Spent        int64   `json:"spent"`
}

type CurrencyBudgetReport struct {
	Currency   string          `json:"currency"`
	Rows       []BudgetRow     `json:"rows"`
	Unbudgeted []UnbudgetedRow `json:"unbudgeted"`
	// The totals are sums over budgets that are not already covered by a budget on their parent.
	TotalBudget int64 `json:"totalBudget"`
	TotalSpent  int64 `json:"totalSpent"`
}

type Report struct {
	Month      string                 `json:"month"`
	Currencies []CurrencyBudgetReport `json:"currencies"`
}

// BudgetReport is spent against budget per category for a "YYYY-MM" month, per
// currency. Amounts in different currencies are never combined. basis is
// "total" (also "") or "share".
func BudgetReport(ctx context.Context, userID, month, basis string) (*Report, error) {
	cats, err := categoriesByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	exclusion, err := transfers.LoadTransferExclusion(ctx, userID)
	if err != nil {
		return nil, err
	}
	own, err := ownSpend(ctx, userID, month, basis, exclusion)
	if err != nil {
		return nil, err
	}
	rolled := rolledUp(own)
	all, err := ListBudgets(ctx, userID)
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(b BudgetView) bool { _, ok := cats[b.CategoryID]; return !ok })
	budgeted := map[key]bool{}
	currencies := jsonx.Set{}
	for _, b := range all {
		budgeted[key{b.CategoryID, b.Currency}] = true
		currencies.Add(b.Currency)
	}
	for _, r := range own {
		if r.spent > 0 {
			currencies.Add(r.currency)
		}
	}
	covered := func(parentID *string, currency string) bool {
		return parentID != nil && budgeted[key{*parentID, currency}]
	}
	parentName := func(id string) *string {
		if parentID := cats[id].ParentID; parentID != nil {
			if parent, ok := cats[*parentID]; ok {
				return &parent.Name
			}
		}
		return nil
	}

	out := &Report{Month: month, Currencies: []CurrencyBudgetReport{}}
	for _, currency := range currencies.Sorted() {
		report := CurrencyBudgetReport{Currency: currency, Rows: []BudgetRow{}, Unbudgeted: []UnbudgetedRow{}}
		for _, b := range all {
			if b.Currency != currency {
				continue
			}
			c := cats[b.CategoryID]
			spent := rolled[key{b.CategoryID, currency}]
			report.Rows = append(report.Rows, BudgetRow{BudgetID: b.ID, CategoryID: b.CategoryID, CategoryName: c.Name,
				ParentName: parentName(b.CategoryID), Color: c.Color, Icon: c.Icon, Budget: b.Amount, Spent: spent,
				Remaining: b.Amount - spent, Over: spent > b.Amount})
		}
		group := func(r BudgetRow) string {
			if r.ParentName != nil {
				return *r.ParentName
			}
			return r.CategoryName
		}
		child := func(r BudgetRow) int {
			if r.ParentName != nil {
				return 1
			}
			return 0
		}
		slices.SortStableFunc(report.Rows, func(a, b BudgetRow) int {
			return cmp.Or(js.Compare(group(a), group(b)), cmp.Compare(child(a), child(b)), js.Compare(a.CategoryName, b.CategoryName))
		})

		for _, r := range own {
			if r.currency != currency || r.spent <= 0 || budgeted[key{r.categoryID, currency}] || covered(r.parentID, currency) {
				continue
			}
			c := cats[r.categoryID]
			report.Unbudgeted = append(report.Unbudgeted, UnbudgetedRow{CategoryID: r.categoryID, CategoryName: c.Name,
				ParentName: parentName(r.categoryID), Color: c.Color, Icon: c.Icon, Spent: r.spent})
		}
		slices.SortStableFunc(report.Unbudgeted, func(a, b UnbudgetedRow) int {
			return cmp.Or(cmp.Compare(b.Spent, a.Spent), js.Compare(a.CategoryName, b.CategoryName), js.Compare(a.CategoryID, b.CategoryID))
		})

		for _, r := range report.Rows {
			if !covered(cats[r.CategoryID].ParentID, currency) {
				report.TotalBudget += r.Budget
				report.TotalSpent += r.Spent
			}
		}
		out.Currencies = append(out.Currencies, report)
	}
	return out, nil
}

type SpendingItem struct {
	CategoryID string  `json:"categoryId"`
	Name       string  `json:"name"`
	Color      *string `json:"color"`
	Icon       *string `json:"icon"`
	// Spent includes subcategories.
	Spent int64 `json:"spent"`
}

type CurrencySpending struct {
	Currency string         `json:"currency"`
	Total    int64          `json:"total"`
	Items    []SpendingItem `json:"items"`
}

type SpendingSummary struct {
	Month      string             `json:"month"`
	Currencies []CurrencySpending `json:"currencies"`
	// UncategorizedCount is the number of expense transactions in the month without a category, for all or a part of them.
	UncategorizedCount int `json:"uncategorizedCount"`
}

// SpendingByCategory is spending per top-level expense category for a
// "YYYY-MM" month, per currency. basis is "total" (also "") or "share".
func SpendingByCategory(ctx context.Context, userID, month, basis string) (*SpendingSummary, error) {
	cats, err := categoriesByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	exclusion, err := transfers.LoadTransferExclusion(ctx, userID)
	if err != nil {
		return nil, err
	}
	own, err := ownSpend(ctx, userID, month, basis, exclusion)
	if err != nil {
		return nil, err
	}
	totals := map[string]*jsonx.Map[int64]{}
	for _, r := range own {
		topID := r.categoryID
		if r.parentID != nil {
			if _, ok := cats[*r.parentID]; ok {
				topID = *r.parentID
			}
		}
		per := totals[r.currency]
		if per == nil {
			per = &jsonx.Map[int64]{}
			totals[r.currency] = per
		}
		sum, _ := per.Get(topID)
		per.Set(topID, sum+r.spent)
	}
	out := &SpendingSummary{Month: month, Currencies: []CurrencySpending{}}
	for _, currency := range jsonx.SortedKeys(totals) {
		spending := CurrencySpending{Currency: currency}
		for _, id := range totals[currency].Keys() {
			spent, _ := totals[currency].Get(id)
			if spent <= 0 {
				continue
			}
			c := cats[id]
			spending.Items = append(spending.Items, SpendingItem{CategoryID: id, Name: c.Name, Color: c.Color, Icon: c.Icon, Spent: spent})
			spending.Total += spent
		}
		slices.SortStableFunc(spending.Items, func(a, b SpendingItem) int {
			return cmp.Or(cmp.Compare(b.Spent, a.Spent), js.Compare(a.Name, b.Name))
		})
		if len(spending.Items) > 0 {
			out.Currencies = append(out.Currencies, spending)
		}
	}

	payments, err := monthPayments(ctx, userID, month, exclusion)
	if err != nil {
		return nil, err
	}
	for _, t := range payments {
		if t.Amount < 0 && slices.ContainsFunc(t.parts, func(p ledger.CategoryPart) bool { return p.CategoryID == nil }) {
			out.UncategorizedCount++
		}
	}
	return out, nil
}
