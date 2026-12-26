// Package forecast projects the balances of the spending accounts from the
// bills, planned items and recurring payments that are still to come.
package forecast

import (
	"cmp"
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/dashboard"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
)

type View struct {
	Forecast
	Today            string      `json:"today"`
	UnprojectedBills Unprojected `json:"unprojectedBills"`
}

func latest(days ...*string) *string {
	var out *string
	for _, d := range days {
		if d != nil && (out == nil || *d > *out) {
			out = d
		}
	}
	return out
}

// Accounts is the spending accounts as the forecast sees them.
func Accounts(ctx context.Context, userID, today string) ([]Account, error) {
	list, err := ListAccountSettings(ctx, userID)
	if err != nil {
		return nil, err
	}
	settings := map[string]AccountSettings{}
	for _, s := range list {
		settings[s.AccountID] = s
	}
	balances, err := dashboard.AccountBalances(ctx, userID, today)
	if err != nil {
		return nil, err
	}
	out := []Account{}
	for _, a := range balances {
		if !dashboard.IsSpendingAccount(a.Type) {
			continue
		}
		var checked *string
		if a.LastCheckedAt != nil {
			checked = new(dates.Format(db.Instant(*a.LastCheckedAt).Time()))
		}
		v := Account{ID: a.ID, Name: a.Name, Currency: a.Currency, Threshold: settings[a.ID].Threshold,
			DefaultPayment: settings[a.ID].DefaultPayment, DataUntil: latest(a.LastBookingDate, a.LastSnapshotDate, checked),
			TransactionsUntil: latest(a.LastBookingDate, checked)}
		if !a.NoData {
			v.Balance = new(a.CashBalance)
		}
		out = append(out, v)
	}
	return out, nil
}

// expected is the movements of every source from today to to, and the bills they were read from.
func expected(ctx context.Context, userID, today, to string, accounts []Account) ([]ProjectedItem, []bills.WithStatus, error) {
	views, err := bills.Views(ctx, userID, today)
	if err != nil {
		return nil, nil, err
	}
	planned, err := ListPlannedItems(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	still := expectedPlanned(planned, accounts, today)
	recurring, err := recurringItems(ctx, userID, today, to, accounts, still, views)
	if err != nil {
		return nil, nil, err
	}
	return slices.Concat(BillsToItems(views, today), still, recurring), views, nil
}

// Load is the forecast of the next days.
func Load(ctx context.Context, userID, today string, days int) (*View, error) {
	accounts, err := Accounts(ctx, userID, today)
	if err != nil {
		return nil, err
	}
	items, views, err := expected(ctx, userID, today, dates.AddDays(today, days), accounts)
	if err != nil {
		return nil, err
	}
	return &View{ProjectForecast(Projection{accounts, items, today, days}), today, UnprojectedBills(views)}, nil
}

type LowBalanceAlert struct {
	AccountID string `json:"accountId"`
	Name      string `json:"name"`
	Currency  string `json:"currency"`
	Date      string `json:"date"`
	Balance   int64  `json:"balance"`
}

// NegativeBalanceAlerts is the accounts whose projected balance goes below zero
// within days (30 when 0), soonest first.
func NegativeBalanceAlerts(ctx context.Context, userID, today string, days int) ([]LowBalanceAlert, error) {
	if days == 0 {
		days = 30
	}
	view, err := Load(ctx, userID, today, days)
	if err != nil {
		return nil, err
	}
	out := []LowBalanceAlert{}
	for _, a := range view.Accounts {
		if a.NegativeDate == nil {
			continue
		}
		i := slices.IndexFunc(a.Points, func(p BalancePoint) bool { return p.Date == *a.NegativeDate })
		out = append(out, LowBalanceAlert{a.AccountID, a.Name, a.Currency, a.Points[i].Date, a.Points[i].Balance})
	}
	slices.SortStableFunc(out, func(a, b LowBalanceAlert) int { return cmp.Compare(a.Date, b.Date) })
	return out, nil
}
