package forecast

import (
	"cmp"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

// Cash-flow projection (no database)
//
//   - An item is an expected movement: negative amount = outflow, positive = inflow.
//   - Items are applied on their date; items dated before from (e.g. overdue
//     bills) are treated as happening on from; items after the horizon are ignored.
//   - The balance on day D is the starting balance plus all items dated <= D, so
//     the first point (from) already contains the items of that day.
//   - Currencies are never mixed. An item that names an account of another
//     currency, an unknown account, or no account is assigned to the default
//     payment account of its currency, or stays unassigned if there is none.
//   - An account without balance data starts from 0 and is flagged HasBalance
//     false; it gets no low-balance warning because the starting point is unknown.

type ProjectedItem struct {
	Date      string  `json:"date"`
	Amount    int64   `json:"amount"`
	Currency  string  `json:"currency"`
	AccountID *string `json:"accountId"`
	// Source is what produced the item: "bill", "planned" or "recurring".
	Source string `json:"source"`
	Label  string `json:"label"`
	// Ref is the id of the underlying record in its source, when it has one.
	Ref *string `json:"ref,omitempty"`
}

type Account struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
	// Balance is nil when the account has no data yet.
	Balance *int64 `json:"balance"`
	// Threshold warns when the balance drops below it; nil means 0.
	Threshold      *int64 `json:"threshold"`
	DefaultPayment bool   `json:"defaultPayment"`
	// DataUntil is the latest date the account's data reaches (booking, balance or "nothing new" check).
	DataUntil *string `json:"dataUntil"`
	// TransactionsUntil is the latest date its transactions reach: a balance alone does not count.
	TransactionsUntil *string `json:"transactionsUntil"`
}

type BalancePoint struct {
	Date    string `json:"date"`
	Balance int64  `json:"balance"`
}

type LowBalanceWarning struct {
	// Date is the first day the projected balance is below Limit.
	Date    string `json:"date"`
	Balance int64  `json:"balance"`
	Limit   int64  `json:"limit"`
	// Negative: the balance is below zero (not just below the threshold).
	Negative bool `json:"negative"`
}

type AccountProjection struct {
	AccountID    string             `json:"accountId"`
	Name         string             `json:"name"`
	Currency     string             `json:"currency"`
	HasBalance   bool               `json:"hasBalance"`
	StartBalance int64              `json:"startBalance"`
	EndBalance   int64              `json:"endBalance"`
	Threshold    *int64             `json:"threshold"`
	Points       []BalancePoint     `json:"points"`
	Lowest       BalancePoint       `json:"lowest"`
	Warning      *LowBalanceWarning `json:"warning"`
	// NegativeDate is the first day the balance is below zero, if any.
	NegativeDate *string `json:"negativeDate"`
}

type UnassignedTotal struct {
	Currency string `json:"currency"`
	Inflow   int64  `json:"inflow"`
	Outflow  int64  `json:"outflow"`
	Count    int    `json:"count"`
}

type Forecast struct {
	From     string              `json:"from"`
	To       string              `json:"to"`
	Days     int                 `json:"days"`
	Accounts []AccountProjection `json:"accounts"`
	// Items are those in the horizon with the account they were assigned to, by date.
	Items      []ProjectedItem   `json:"items"`
	Unassigned []UnassignedTotal `json:"unassigned"`
}

func compareItems(a, b ProjectedItem) int {
	return cmp.Or(cmp.Compare(a.Date, b.Date), cmp.Compare(a.Amount, b.Amount), cmp.Compare(a.Label, b.Label))
}

// AssignAccounts resolves each item's account (see the model above); the input is left alone.
func AssignAccounts(items []ProjectedItem, accounts []Account) []ProjectedItem {
	currency := map[string]string{}
	defaults := map[string]string{}
	for _, a := range accounts {
		currency[a.ID] = a.Currency
		if _, ok := defaults[a.Currency]; a.DefaultPayment && !ok {
			defaults[a.Currency] = a.ID
		}
	}
	out := make([]ProjectedItem, len(items))
	for i, item := range items {
		if item.AccountID == nil || currency[*item.AccountID] != item.Currency {
			item.AccountID = nil
			if id, ok := defaults[item.Currency]; ok {
				item.AccountID = &id
			}
		}
		out[i] = item
	}
	return out
}

func projectAccount(account Account, items []ProjectedItem, days []string) AccountProjection {
	delta := map[string]int64{}
	for _, item := range items {
		delta[item.Date] += item.Amount
	}
	out := AccountProjection{AccountID: account.ID, Name: account.Name, Currency: account.Currency,
		HasBalance: account.Balance != nil, Threshold: account.Threshold, Points: make([]BalancePoint, len(days))}
	if account.Balance != nil {
		out.StartBalance = *account.Balance
	}
	var limit int64
	if account.Threshold != nil {
		limit = *account.Threshold
	}
	running := out.StartBalance
	for i, date := range days {
		running += delta[date]
		point := BalancePoint{date, running}
		out.Points[i] = point
		if i == 0 || running < out.Lowest.Balance {
			out.Lowest = point
		}
		if out.HasBalance {
			if out.NegativeDate == nil && running < 0 {
				out.NegativeDate = &out.Points[i].Date
			}
			if out.Warning == nil && running < limit {
				out.Warning = &LowBalanceWarning{date, running, limit, running < 0}
			}
		}
	}
	out.EndBalance = running
	return out
}

type Projection struct {
	Accounts []Account       `json:"accounts"`
	Items    []ProjectedItem `json:"items"`
	From     string          `json:"from"`
	Days     int             `json:"days"`
}

func ProjectForecast(in Projection) Forecast {
	to := dates.AddDays(in.From, in.Days)
	inHorizon := []ProjectedItem{}
	for _, item := range AssignAccounts(in.Items, in.Accounts) {
		if item.Date > to {
			continue
		}
		item.Date = max(item.Date, in.From)
		inHorizon = append(inHorizon, item)
	}
	slices.SortStableFunc(inHorizon, compareItems)

	byAccount := map[string][]ProjectedItem{}
	unassigned := map[string]UnassignedTotal{}
	for _, item := range inHorizon {
		if item.AccountID != nil {
			byAccount[*item.AccountID] = append(byAccount[*item.AccountID], item)
			continue
		}
		total := unassigned[item.Currency]
		total.Currency = item.Currency
		if item.Amount > 0 {
			total.Inflow += item.Amount
		} else {
			total.Outflow += item.Amount
		}
		total.Count++
		unassigned[item.Currency] = total
	}

	// Every account is projected over the same days, so they are written out once.
	days := make([]string, 0, max(in.Days+1, 0))
	for d, end := dates.Parse(in.From), dates.Parse(to); !d.After(end); d = d.AddDate(0, 0, 1) {
		days = append(days, dates.Format(d))
	}
	out := Forecast{From: in.From, To: to, Days: in.Days, Accounts: []AccountProjection{}, Items: inHorizon, Unassigned: []UnassignedTotal{}}
	for _, a := range in.Accounts {
		out.Accounts = append(out.Accounts, projectAccount(a, byAccount[a.ID], days))
	}
	for _, currency := range jsonx.SortedKeys(unassigned) {
		out.Unassigned = append(out.Unassigned, unassigned[currency])
	}
	return out
}
