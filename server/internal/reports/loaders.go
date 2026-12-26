package reports

import (
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/balances"
	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/dashboard"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/tax"
)

// MaxStatementTransactions is what a statement covers at most; a longer list
// needs a shorter period.
const MaxStatementTransactions = 10_000

func orToday(today string) string {
	if today == "" {
		return clock.Today()
	}
	return today
}

func maskedIBAN(value *string) *string {
	if value == nil || *value == "" {
		return nil
	}
	return new(iban.Mask(*value))
}

// LoadAccountStatement takes today as "" for the current date, like the other loaders.
func LoadAccountStatement(ctx context.Context, userID, accountID, from, to, today string) (AccountStatementInput, error) {
	var none AccountStatementInput
	today = orToday(today)
	if from > to {
		return none, errs.ForField(errs.Invalid, "The start date is after the end date.", "from")
	}
	account, err := ledger.GetAccount(ctx, userID, accountID, today)
	if err != nil {
		return none, err
	}
	rows, err := db.All[StatementTransaction](ctx, "SELECT booking_date, counterparty_name, description, amount FROM transactions"+
		" WHERE user_id = ? AND account_id = ? AND booking_date >= ? AND booking_date <= ?"+
		" ORDER BY booking_date, seq, id LIMIT ?", userID, accountID, from, to, MaxStatementTransactions+1)
	if err != nil {
		return none, err
	}
	if account.TradesMoveCash {
		// Buys and sells move the cash balance, so they are lines of the statement too.
		type move struct {
			Date     string `db:"date"`
			Side     string `db:"side"`
			Amount   int64  `db:"amount"`
			Security string `db:"security_name"`
		}
		moves, err := db.All[move](ctx, "SELECT t.date, t.side, t.amount, s.name AS security_name FROM trades t"+
			" INNER JOIN securities s ON s.id = t.security_id"+
			" WHERE t.user_id = ? AND t.account_id = ? AND t.side IN ('buy', 'sell') AND t.date >= ? AND t.date <= ?"+
			" ORDER BY t.date, t.seq, t.id LIMIT ?", userID, accountID, from, to, MaxStatementTransactions+1)
		if err != nil {
			return none, err
		}
		for _, m := range moves {
			description, value := "Sell "+m.Security, m.Amount
			if m.Side == "buy" {
				description, value = "Buy "+m.Security, -m.Amount
			}
			rows = append(rows, StatementTransaction{BookingDate: m.Date, Description: &description, Amount: value})
		}
		// Stable: on one day the booked rows stay ahead of the trades.
		slices.SortStableFunc(rows, func(a, b StatementTransaction) int { return js.Compare(a.BookingDate, b.BookingDate) })
	}
	if len(rows) > MaxStatementTransactions {
		return none, errs.ForField(errs.Invalid, "Too many payments in this period; choose a shorter one.", "from")
	}
	opening, err := balances.CashOn(ctx, userID, accountID, dates.AddDays(from, -1))
	if err != nil {
		return none, err
	}
	closing, err := balances.CashOn(ctx, userID, accountID, to)
	if err != nil {
		return none, err
	}
	var institution *string
	if account.Institution != nil {
		institution = &account.Institution.Name
	}
	return AccountStatementInput{
		Account: StatementAccount{Name: account.Name, InstitutionName: institution, IBANMasked: maskedIBAN(account.IBAN), Currency: account.Currency},
		From:    from, To: to, OpeningBalance: opening, ClosingBalance: closing, Transactions: rows, GeneratedOn: today,
	}, nil
}

func LoadBillsReport(ctx context.Context, userID, today string) (BillsReportInput, error) {
	today = orToday(today)
	views, err := bills.Views(ctx, userID, today)
	return BillsReportInput{Bills: views, AsOf: today}, err
}

// LoadNetWorthReport takes basis "" for "total".
func LoadNetWorthReport(ctx context.Context, userID, today, basis string) (NetWorthReportInput, error) {
	today = orToday(today)
	if basis == "" {
		basis = money.BasisTotal
	}
	series, err := dashboard.NetWorthSeries(ctx, userID, dashboard.NetWorthOptions{Today: today, Basis: basis})
	if err != nil {
		return NetWorthReportInput{}, err
	}
	accounts, err := dashboard.AccountBalances(ctx, userID, today)
	if err != nil {
		return NetWorthReportInput{}, err
	}
	list := make([]NetWorthBalance, len(accounts))
	for i, a := range accounts {
		list[i] = NetWorthBalance{AccountBalance: a, IBANMasked: maskedIBAN(a.IBAN)}
		list[i].IBAN = nil
	}
	return NetWorthReportInput{Series: series, Balances: list, AsOf: today, Basis: basis}, nil
}

func LoadTaxReport(ctx context.Context, userID string, year int, today string) (TaxReportInput, error) {
	reconciliation, err := tax.ReconcileYear(ctx, userID, int64(year), tax.MatchOptions{})
	if err != nil {
		return TaxReportInput{}, err
	}
	if reconciliation == nil {
		return TaxReportInput{}, errs.NotFound("Tax year")
	}
	return TaxReportInput{Reconciliation: *reconciliation, AsOf: orToday(today)}, nil
}

func LoadTaxDeductionsReport(ctx context.Context, userID string, year int, today string) (TaxDeductionsReportInput, error) {
	summary, err := tax.Deductions(ctx, userID, year)
	if err != nil {
		return TaxDeductionsReportInput{}, err
	}
	return TaxDeductionsReportInput{Summary: *summary, AsOf: orToday(today)}, nil
}
