// Package holdings is the overviews across accounts: securities held and pillar 3a.
package holdings

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/investments"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/visibility"
)

type CurrencyTotal struct {
	// Currency of the accounts: holdings are already converted into it.
	Currency  string `json:"currency"`
	Value     int64  `json:"value"`
	Cost      int64  `json:"cost"`
	Gain      int64  `json:"gain"`
	Estimated bool   `json:"estimated"`
}

type AccountPosition struct {
	investments.Position
	AccountID       string  `json:"accountId"`
	AccountName     string  `json:"accountName"`
	InstitutionName *string `json:"institutionName"`
	AccountCurrency string  `json:"accountCurrency"`
}

type SecurityGroup struct {
	SecurityID string `json:"securityId"`
	Name       string `json:"name"`
	// Currency Price is quoted in.
	Currency string `json:"currency"`
	// Quantity held across all accounts.
	Quantity int64 `json:"quantity"`
	// Price, PriceDate and PriceSource of the most recent price among the positions.
	Price       int64             `json:"price"`
	PriceDate   string            `json:"priceDate"`
	PriceSource string            `json:"priceSource"`
	Totals      []CurrencyTotal   `json:"totals"`
	Positions   []AccountPosition `json:"positions"`
}

type Investments struct {
	Totals     []CurrencyTotal  `json:"totals"`
	Securities []*SecurityGroup `json:"securities"`
}

func addTo(totals []CurrencyTotal, currency string, p investments.Position) []CurrencyTotal {
	i := slices.IndexFunc(totals, func(t CurrencyTotal) bool { return t.Currency == currency })
	if i < 0 {
		i = len(totals)
		totals = append(totals, CurrencyTotal{Currency: currency})
	}
	t := &totals[i]
	t.Value += p.Value
	t.Cost += p.Cost
	t.Gain += p.Gain
	t.Estimated = t.Estimated || p.Estimated
	return totals
}

func sortTotals(t []CurrencyTotal) {
	slices.SortStableFunc(t, func(a, b CurrencyTotal) int { return strings.Compare(a.Currency, b.Currency) })
}

// InvestmentsOverview is the current holdings of the user's non-archived
// accounts, as totals per account currency and grouped by security. A
// credential limited to some accounts only counts those.
func InvestmentsOverview(ctx context.Context, userID, today string, v visibility.Visibility) (Investments, error) {
	out := Investments{Totals: []CurrencyTotal{}, Securities: []*SecurityGroup{}}
	accounts, err := ledger.ListAccounts(ctx, userID, today)
	if err != nil {
		return out, err
	}
	accounts = slices.DeleteFunc(accounts, func(a ledger.AccountView) bool { return a.Archived || !v.AccountAllowed(a.ID) })
	ids := make([]string, len(accounts))
	for i, a := range accounts {
		ids[i] = a.ID
	}
	inputs, err := investments.LoadHoldingsInputs(ctx, userID, ids, today)
	if err != nil {
		return out, err
	}
	groups := map[string]*SecurityGroup{}
	for _, account := range accounts {
		input := inputs[account.ID]
		if input == nil {
			continue
		}
		var institution *string
		if account.Institution != nil {
			institution = &account.Institution.Name
		}
		for _, p := range investments.MakeHoldingsAt(*input)(today).Positions {
			out.Totals = addTo(out.Totals, account.Currency, p)
			position := AccountPosition{p, account.ID, account.Name, institution, account.Currency}
			g := groups[p.SecurityID]
			if g == nil {
				g = &SecurityGroup{SecurityID: p.SecurityID, Name: p.Name, Currency: p.Currency, Quantity: p.Quantity,
					Price: p.Price, PriceDate: p.PriceDate, PriceSource: p.PriceSource}
				groups[p.SecurityID] = g
				out.Securities = append(out.Securities, g)
			} else {
				g.Quantity += p.Quantity
				if p.PriceDate > g.PriceDate {
					g.Price, g.PriceDate, g.PriceSource = p.Price, p.PriceDate, p.PriceSource
				}
			}
			g.Positions = append(g.Positions, position)
			g.Totals = addTo(g.Totals, account.Currency, p)
		}
	}
	slices.SortFunc(out.Securities, func(a, b *SecurityGroup) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.SecurityID, b.SecurityID))
	})
	for _, g := range out.Securities {
		sortTotals(g.Totals)
	}
	sortTotals(out.Totals)
	return out, nil
}
