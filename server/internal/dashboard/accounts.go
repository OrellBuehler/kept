package dashboard

import (
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/investments"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/pillarvalue"
)

const (
	// ImportStaleDays: an account with imports is stale when its last import is older than this.
	ImportStaleDays = 45
	// SnapshotStaleDays: an account that was never imported is stale when its last snapshot is older than this.
	SnapshotStaleDays = 120
)

// IsSpendingAccount reports whether an account holds money to spend; property
// and long-term debts only count in net worth.
func IsSpendingAccount(accountType string) bool {
	return accountType != "property" && !slices.Contains(ledger.LoanAccountTypes, accountType)
}

type AccountBalance struct {
	ID             string                 `json:"id"`
	Name           string                 `json:"name"`
	Type           string                 `json:"type"`
	Currency       string                 `json:"currency"`
	IBAN           *string                `json:"iban"`
	ContractNumber *string                `json:"contractNumber"`
	WebsiteURL     *string                `json:"websiteUrl"`
	DepositIBAN    *string                `json:"depositIban"`
	Institution    *ledger.InstitutionRef `json:"institution"`
	Balance        int64                  `json:"balance"`
	// CashBalance is Balance without the value of holdings and portfolios.
	CashBalance int64 `json:"cashBalance"`
	// Holdings are the securities held through trades; nil without trades.
	Holdings             *ledger.AccountHoldings `json:"holdings"`
	NoticeMonths         *int64                  `json:"noticeMonths"`
	FreeWithdrawal       *int64                  `json:"freeWithdrawal"`
	FreeWithdrawalPeriod *string                 `json:"freeWithdrawalPeriod"`
	ShareBps             int64                   `json:"shareBps"`
	SharedWith           *string                 `json:"sharedWith"`
	// ShareBalance is Balance at the ownership share.
	ShareBalance    int64   `json:"shareBalance"`
	LastBookingDate *string `json:"lastBookingDate"`
	// LastImportAt is nil for an account that was never imported.
	LastImportAt *int64 `json:"lastImportAt"`
	// LastCheckedAt is when the user last confirmed there is nothing new to import.
	LastCheckedAt    *int64  `json:"lastCheckedAt"`
	LastSnapshotDate *string `json:"lastSnapshotDate"`
	// LastPortfolioValueDate (pillar 3a) is that of the newest manually entered portfolio value.
	LastPortfolioValueDate *string `json:"lastPortfolioValueDate"`
	Stale                  bool    `json:"stale"`
	// NoData: no import, snapshot or transaction yet, so there is nothing to be stale.
	NoData bool `json:"noData"`
	// StaleDays is the age of the data Stale is based on: the last import, or,
	// for accounts that were never imported, the last snapshot or portfolio value
	// (whichever is newer). For an imported account the day the user confirmed
	// there is nothing new to import counts when it is later. Recent holdings
	// activity (a trade or a manual price of a held security; fetched prices do
	// not count) takes over when it clears staleness or when there is neither.
	// Nil when the account has none of these.
	StaleDays *int `json:"staleDays"`
}

type CurrencyTotal struct {
	Currency string `json:"currency"`
	Balance  int64  `json:"balance"`
	// ShareBalance sums the balances at each account's ownership share.
	ShareBalance int64 `json:"shareBalance"`
	AccountCount int   `json:"accountCount"`
}

func localDate(ms int64) string { return dates.Format(db.Instant(ms).Time()) }

// AccountBalances is the non-archived accounts with their balance as of today and staleness.
func AccountBalances(ctx context.Context, userID, today string) ([]AccountBalance, error) {
	type snapshot struct {
		ID   string  `db:"account_id"`
		Date *string `db:"d"`
	}
	snapshots, err := db.All[snapshot](ctx, "SELECT account_id, max(date) AS d FROM balance_snapshots WHERE user_id = ? AND date <= ? GROUP BY account_id", userID, today)
	if err != nil {
		return nil, err
	}
	lastSnapshot := make(map[string]*string, len(snapshots))
	for _, s := range snapshots {
		lastSnapshot[s.ID] = s.Date
	}
	all, err := ledger.ListAccounts(ctx, userID, today)
	if err != nil {
		return nil, err
	}
	open := slices.DeleteFunc(all, func(a ledger.AccountView) bool { return a.Archived })
	ids := make([]string, len(open))
	for i, a := range open {
		ids[i] = a.ID
	}
	activity, err := investments.LatestActivity(ctx, userID, ids, today)
	if err != nil {
		return nil, err
	}
	valueDates, err := pillarvalue.LatestDates(ctx, userID, ids, today)
	if err != nil {
		return nil, err
	}
	out := make([]AccountBalance, len(open))
	for i, a := range open {
		v := AccountBalance{
			ID: a.ID, Name: a.Name, Type: a.Type, Currency: a.Currency, IBAN: a.IBAN, ContractNumber: a.ContractNumber,
			WebsiteURL: a.WebsiteURL, DepositIBAN: a.DepositIBAN, Institution: a.Institution, Balance: a.Balance,
			CashBalance: a.CashBalance, Holdings: a.Holdings, NoticeMonths: a.NoticeMonths, FreeWithdrawal: a.FreeWithdrawal,
			FreeWithdrawalPeriod: a.FreeWithdrawalPeriod, ShareBps: a.ShareBps, SharedWith: a.SharedWith, ShareBalance: a.ShareBalance,
			LastBookingDate: a.LastBookingDate, LastImportAt: a.LastImportAt, LastCheckedAt: a.LastCheckedAt,
			LastSnapshotDate: lastSnapshot[a.ID],
		}
		if d, ok := valueDates[a.ID]; ok {
			v.LastPortfolioValueDate = &d
		}
		// A manually entered portfolio value is as good as a manual snapshot.
		balanceDate := v.LastSnapshotDate
		if p := v.LastPortfolioValueDate; p != nil && (balanceDate == nil || *p > *balanceDate) {
			balanceDate = p
		}
		age := func(date string) int { return max(0, dates.Between(date, today)) }
		if a.LastImportAt != nil {
			// "Nothing new to import", confirmed by the user, counts like an import.
			fresh := *a.LastImportAt
			if a.LastCheckedAt != nil {
				fresh = max(fresh, *a.LastCheckedAt)
			}
			days := age(localDate(fresh))
			v.StaleDays, v.Stale = &days, days > ImportStaleDays
		} else if balanceDate != nil {
			days := age(*balanceDate)
			v.StaleDays, v.Stale = &days, days > SnapshotStaleDays
		}
		active, traded := activity[a.ID]
		if traded {
			days := age(active)
			if v.StaleDays == nil {
				v.StaleDays, v.Stale = &days, days > ImportStaleDays
			} else if v.Stale && days <= ImportStaleDays {
				v.StaleDays, v.Stale = &days, false
			}
		}
		// A house or a mortgage has no statement to be late with.
		v.Stale = v.Stale && IsSpendingAccount(a.Type)
		v.NoData = a.LastImportAt == nil && v.LastSnapshotDate == nil && v.LastPortfolioValueDate == nil &&
			a.LastBookingDate == nil && !traded
		out[i] = v
	}
	return out, nil
}

// BalanceTotals adds the accounts up per currency.
func BalanceTotals(accounts []AccountBalance) []CurrencyTotal {
	totals := map[string]CurrencyTotal{}
	for _, a := range accounts {
		t := totals[a.Currency]
		t.Currency = a.Currency
		t.Balance += a.Balance
		t.ShareBalance += a.ShareBalance
		t.AccountCount++
		totals[a.Currency] = t
	}
	out := []CurrencyTotal{}
	for _, currency := range jsonx.SortedKeys(totals) {
		out = append(out, totals[currency])
	}
	return out
}

type LastImport struct {
	AccountID       string  `json:"accountId"`
	AccountName     string  `json:"accountName"`
	LastImportAt    *int64  `json:"lastImportAt"`
	LastBookingDate *string `json:"lastBookingDate"`
	Stale           bool    `json:"stale"`
	StaleDays       *int    `json:"staleDays"`
}

// LastImports says per account when it was last imported and whether it is
// stale. balances are the AccountBalances of today, loaded when nil.
func LastImports(ctx context.Context, userID, today string, balances []AccountBalance) ([]LastImport, error) {
	if balances == nil {
		var err error
		if balances, err = AccountBalances(ctx, userID, today); err != nil {
			return nil, err
		}
	}
	out := make([]LastImport, len(balances))
	for i, a := range balances {
		out[i] = LastImport{a.ID, a.Name, a.LastImportAt, a.LastBookingDate, a.Stale, a.StaleDays}
	}
	return out, nil
}
