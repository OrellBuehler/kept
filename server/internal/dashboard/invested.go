package dashboard

import (
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/money"
)

type InvestedTotal struct {
	Currency string `json:"currency"`
	// Value is the market value of the securities (account currency).
	Value int64 `json:"value"`
	// Cost is the remaining cost basis.
	Cost int64 `json:"cost"`
	Gain int64 `json:"gain"`
	// ShareValue and ShareGain are at the ownership share.
	ShareValue   int64 `json:"shareValue"`
	ShareGain    int64 `json:"shareGain"`
	AccountCount int   `json:"accountCount"`
	// Estimated: a position is valued at cost because an FX rate is missing.
	Estimated bool `json:"estimated"`
}

// InvestedTotals is the securities holdings per account currency; accounts
// without holdings are skipped.
func InvestedTotals(accounts []AccountBalance) []InvestedTotal {
	type total struct {
		InvestedTotal
		shareCost int64
	}
	totals := map[string]total{}
	for _, a := range accounts {
		h := a.Holdings
		if h == nil || (h.Value == 0 && h.Cost == 0) {
			continue
		}
		t := totals[a.Currency]
		t.Currency = a.Currency
		t.Value += h.Value
		t.Cost += h.Cost
		t.ShareValue += money.ShareOf(h.Value, a.ShareBps)
		t.shareCost += money.ShareOf(h.Cost, a.ShareBps)
		t.AccountCount++
		t.Estimated = t.Estimated || h.Estimated
		totals[a.Currency] = t
	}
	out := []InvestedTotal{}
	for _, currency := range jsonx.SortedKeys(totals) {
		t := totals[currency]
		t.Gain, t.ShareGain = t.Value-t.Cost, t.ShareValue-t.shareCost
		out = append(out, t.InvestedTotal)
	}
	return out
}
