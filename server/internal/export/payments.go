package export

import (
	"context"
	"net/url"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/preferences"
	"github.com/OrellBuehler/kept/server/internal/reference"
)

// batch is large, because the uncategorized filter reads every match for each
// page. Below SQLite's limit of bound values.
const batch = 10_000

// ownFilters drops ids that are not the user's own, as the Payments page does.
func ownFilters(ctx context.Context, userID string, filters ledger.PaymentFilters) (ledger.PaymentFilters, error) {
	if filters.AccountIDs != nil {
		accounts, err := ledger.ListPaymentAccounts(ctx, userID)
		if err != nil {
			return filters, err
		}
		var own []string
		for _, id := range filters.AccountIDs {
			if slices.ContainsFunc(accounts, func(a ledger.PaymentAccount) bool { return a.ID == id }) {
				own = append(own, id)
			}
		}
		filters.AccountIDs = own
	}
	if filters.CategoryID != nil {
		categories, err := ledger.ListCategories(ctx, userID)
		if err != nil {
			return filters, err
		}
		if !slices.ContainsFunc(categories, func(c ledger.CategoryView) bool { return c.ID == *filters.CategoryID }) {
			filters.CategoryID = nil
		}
	}
	return filters, nil
}

func paymentCells(p ledger.PaymentView) []any {
	var ref any = p.Reference
	// Ungrouped, a spreadsheet reads the 27 digits as a number and rounds them.
	if p.Reference != nil && p.ReferenceType != nil && *p.ReferenceType == "QRR" {
		ref = reference.Format(*p.Reference)
	}
	var original any
	if p.OriginalAmount != nil && p.OriginalCurrency != nil {
		original = CsvAmount(*p.OriginalAmount, *p.OriginalCurrency)
	}
	var parts any
	if len(p.Splits) > 0 {
		list := make([]string, len(p.Splits))
		for i, s := range p.Splits {
			name := "Uncategorized"
			if s.CategoryName != nil {
				name = *s.CategoryName
			}
			list[i] = name + " " + money.Decimal(max(s.Amount, -s.Amount), money.Exponent(p.Currency))
		}
		parts = strings.Join(list, "; ")
	}
	return []any{p.BookingDate, p.AccountName, p.CounterpartyName, p.CounterpartyIBAN, p.Description, ref, p.CategoryName, parts,
		CsvAmount(p.Amount, p.Currency), p.Currency, original, p.OriginalCurrency}
}

// PaymentsCsv is every payment the Payments page's filters in params match, on all pages.
func PaymentsCsv(ctx context.Context, userID string, params url.Values) (string, error) {
	query := ledger.ParsePaymentsQuery(params, 0)
	filters, err := ownFilters(ctx, userID, query.Filters)
	if err != nil {
		return "", err
	}
	rows, err := db.ReadSnapshotValue(ctx, func(ctx context.Context) ([][]any, error) {
		var rows [][]any
		for page := 1; ; page++ {
			result, err := ledger.ListAllTransactions(ctx, userID, ledger.PaymentOptions{
				Filters: filters, Sort: query.Sort, Order: query.Order, Page: page, PageSize: batch})
			if err != nil {
				return nil, err
			}
			for _, p := range result.Items {
				rows = append(rows, paymentCells(p))
			}
			if page >= result.PageCount {
				return rows, nil
			}
		}
	})
	if err != nil {
		return "", err
	}
	prefs, err := preferences.Get(ctx, userID)
	if err != nil {
		return "", err
	}
	return ToCsv([]string{"Date", "Account", "Payee", "IBAN", "Description", "Reference", "Category", "Parts", "Amount", "Currency",
		"Original amount", "Original currency"}, rows, prefs.Locale), nil
}
