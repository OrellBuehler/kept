package forecast

import (
	"cmp"
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/visibility"
)

// UpcomingPayment is an expected payment that has not been booked yet. Negative amount: money out.
type UpcomingPayment struct {
	Date     string `json:"date"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	// AccountID is the account the payment is expected on (see AssignAccounts); nil when none can be named.
	AccountID   *string `json:"accountId"`
	AccountName *string `json:"accountName"`
	// Source is where the item comes from: "bill", "planned" or "recurring".
	Source string `json:"source"`
	Label  string `json:"label"`
	// Ref is the id of the bill, planned item or recurring series, by Source.
	Ref *string `json:"ref"`
}

type UpcomingOptions struct {
	// Today is YYYY-MM-DD.
	Today string `json:"today"`
	// Days is the horizon from today; default 90.
	Days *int `json:"days"`
	// AccountIDs keeps only payments expected on these accounts; payments without an account are left out.
	AccountIDs []string `json:"accountIds"`
	// Visibility is what a restricted credential may see. A payment is only listed when its account is visible.
	Visibility *visibility.Visibility `json:"visibility"`
	// Sources keeps only items of these sources: a credential sees what it has a scope for.
	Sources []string `json:"sources"`
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func compareUpcoming(a, b ProjectedItem) int {
	return cmp.Or(compareItems(a, b), cmp.Compare(a.Source, b.Source), cmp.Compare(deref(a.Ref), deref(b.Ref)), cmp.Compare(deref(a.AccountID), deref(b.AccountID)))
}

// Upcoming is the payments expected from today to today + days, soonest first,
// built from the same sources and account assignment as the forecast. Overdue
// bills and past planned and recurring items that are still expected count as
// today (as in the forecast). Items are not tied to a category, so a credential
// restricted to categories sees none.
func Upcoming(ctx context.Context, userID string, opts UpcomingOptions) ([]UpcomingPayment, error) {
	v := opts.Visibility
	out := []UpcomingPayment{}
	if v != nil && v.CategoryIDs != nil {
		return out, nil
	}
	days := ledger.DefaultUpcomingDays
	if opts.Days != nil {
		days = *opts.Days
	}
	to := dates.AddDays(opts.Today, days)
	accounts, err := Accounts(ctx, userID, opts.Today)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, a := range accounts {
		names[a.ID] = a.Name
	}
	all, _, err := expected(ctx, userID, opts.Today, to, accounts)
	if err != nil {
		return nil, err
	}
	items := []ProjectedItem{}
	for _, i := range AssignAccounts(all, accounts) {
		if i.Date > to || opts.Sources != nil && !slices.Contains(opts.Sources, i.Source) ||
			opts.AccountIDs != nil && (i.AccountID == nil || !slices.Contains(opts.AccountIDs, *i.AccountID)) ||
			v.Restricted() && (i.AccountID == nil || !v.AccountAllowed(*i.AccountID)) {
			continue
		}
		i.Date = max(i.Date, opts.Today)
		items = append(items, i)
	}
	slices.SortStableFunc(items, compareUpcoming)
	for _, i := range items {
		p := UpcomingPayment{Date: i.Date, Amount: i.Amount, Currency: i.Currency, AccountID: i.AccountID, Source: i.Source, Label: i.Label, Ref: i.Ref}
		if i.AccountID != nil {
			if name, ok := names[*i.AccountID]; ok {
				p.AccountName = &name
			}
		}
		out = append(out, p)
	}
	return out, nil
}
