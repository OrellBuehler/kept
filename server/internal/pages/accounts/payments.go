package accounts

import (
	"fmt"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/export"
	"github.com/OrellBuehler/kept/server/internal/forecast"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/preferences"
	"github.com/OrellBuehler/kept/server/internal/web"
)

// paymentsLoad is every transaction of every account in one list, plus what is
// still expected. All state of the list is in the URL.
func paymentsLoad(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	ctx := e.Ctx
	today := clock.Today()
	prefs, err := preferences.Get(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	query := ledger.ParsePaymentsQuery(e.URL.Query(), int(prefs.PageSize))
	accounts, err := ledger.ListPaymentAccounts(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	categories, err := ledger.ListCategories(ctx, user.ID)
	if err != nil {
		return nil, err
	}

	// Ids that are not the user's own are dropped, not searched for.
	filters, raw, problems := query.Filters, query.Raw, query.Errors
	if filters.AccountIDs != nil {
		own := []string{}
		for _, id := range filters.AccountIDs {
			if slices.ContainsFunc(accounts, func(a ledger.PaymentAccount) bool { return a.ID == id }) {
				own = append(own, id)
			}
		}
		if len(own) != len(filters.AccountIDs) {
			problems = slices.DeleteFunc(problems, func(f form.FieldErrors) bool { return f.Field == "account" })
			problems.Add("account", "Choose an account from the list.")
		}
		raw.Account = own
		filters.AccountIDs = nil
		if len(own) > 0 {
			filters.AccountIDs = own
		}
	}
	if filters.CategoryID != nil && !slices.ContainsFunc(categories, func(c ledger.CategoryView) bool { return c.ID == *filters.CategoryID }) {
		problems.Add("category", "Choose a category from the list.")
		raw.Category, raw.Direct = "", false
		filters.CategoryID, filters.Direct = nil, nil
	}

	transactions, err := ledger.ListAllTransactions(ctx, user.ID, ledger.PaymentOptions{
		Filters: filters, Sort: query.Sort, Order: query.Order, Page: query.Page, PageSize: query.PageSize})
	if err != nil {
		return nil, err
	}
	totals, err := ledger.PaymentTotals(ctx, user.ID, filters)
	if err != nil {
		return nil, err
	}
	// Not yet booked, from today on: only the account filter and `days` narrow it.
	upcoming, err := forecast.Upcoming(ctx, user.ID, forecast.UpcomingOptions{Today: today, Days: &query.Days, AccountIDs: filters.AccountIDs})
	if err != nil {
		return nil, err
	}
	return web.M{
		"today":        today,
		"transactions": transactions,
		// Money in and out of everything the filters match, per currency.
		"totals":       totals,
		"upcoming":     upcoming,
		"upcomingDays": query.Days,
		"accounts":     accounts,
		"categories":   categories,
		"filters":      raw,
		"filterErrors": problems,
		"sort":         web.M{"key": query.Sort, "order": query.Order},
		"options": web.M{
			"sorts":       ledger.PaymentSorts,
			"orders":      ledger.SortOrders,
			"directions":  ledger.PaymentDirections,
			"defaultSort": web.M{"key": ledger.DefaultPaymentSort, "order": ledger.DefaultSortOrder},
		},
	}, nil
}

type selection struct {
	TransactionIDs []string
	CategoryID     *string
}

// parseSelection reads the payments to file (`transactionId` repeats) and their category.
func parseSelection(f *form.Form) (selection, form.Errors) {
	p := form.Parse(f)
	var in selection
	for i, id := range f.All("transactionId") {
		in.TransactionIDs = append(in.TransactionIDs, p.Text(fmt.Sprintf("transactionId.%d", i), id).Trim().Min(1, "Required.").Get())
	}
	switch n := len(in.TransactionIDs); {
	case n < 1:
		p.Fail("transactionId", "Select at least one payment.")
	case n > ledger.MaxPageSize:
		p.Fail("transactionId", fmt.Sprintf("Select at most %d payments.", ledger.MaxPageSize))
	}
	in.CategoryID = form.OptionalID(p, "categoryId")
	if !p.OK() {
		return in, p.Errors()
	}
	return in, nil
}

// categorize sets or clears the category of the selected payments.
func categorize(e *web.Event) (any, error) {
	userID, f, err := submitted(e)
	if err != nil {
		return nil, err
	}
	const action = "categorize"
	in, problems := parseSelection(f)
	if problems != nil {
		return web.Fail(400, web.M{"action": action, "errors": problems})
	}
	n, err := ledger.AssignCategories(e.Ctx, userID, in.TransactionIDs, in.CategoryID)
	if err != nil {
		return web.LedgerFailure(action, err, web.M{})
	}
	return done(action, web.M{"categorized": n})
}

func exportPayments(e *web.Event) (*web.Response, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	csv, err := export.PaymentsCsv(e.Ctx, user.ID, e.URL.Query())
	if err != nil {
		return nil, err
	}
	return web.NewResponse(200, "text/csv; charset=utf-8", []byte(csv)).
		Set("Content-Disposition", `attachment; filename="kept-payments-`+clock.Today()+`.csv"`).
		Set("X-Content-Type-Options", "nosniff").
		Set("Cache-Control", "private, no-store"), nil
}

func init() {
	web.RegisterPage(web.Page{Route: "(app)/payments", App: "payments", Load: paymentsLoad, Actions: map[string]web.Action{"categorize": categorize}})
	web.RegisterEndpoint(web.Endpoint{Route: "(app)/payments/export", App: "payments/export", Methods: map[string]web.Handler{"GET": exportPayments}})
}
