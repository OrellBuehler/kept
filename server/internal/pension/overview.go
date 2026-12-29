package pension

import (
	"cmp"
	"context"
	"slices"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/dashboard"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/pension/capitaltax"
	"github.com/OrellBuehler/kept/server/internal/pillar3a"
)

const (
	spendingMonths    = 12
	minSpendingMonths = 3
	// A history that begins this early in a month has that month whole enough.
	latestFirstDay = 7
	pillar3aYears  = 3
)

// averageSpending is the average monthly spending in CHF over the last 12 full
// months that have payments, counted as on the dashboard (own transfers and
// pillar 3a left out, shared accounts at the user's share). Nil with fewer than
// three.
func averageSpending(ctx context.Context, userID, today string) (*int64, error) {
	from, err := db.Value[*string](ctx, "SELECT min(booking_date) FROM transactions WHERE user_id = ? AND currency = ?", userID, Currency)
	if err != nil || from == nil || *from == "" {
		return nil, err
	}
	startMonth := (*from)[:7]
	if number(*from, 2) > latestFirstDay {
		startMonth = dates.AddMonth(startMonth, 1)
	}
	months, spent := 0, int64(0)
	// Each summary covers a month and the one before it.
	for back := 1; back < spendingMonths; back += 2 {
		summary, err := dashboard.MonthSummary(ctx, userID, dashboard.MonthOptions{Month: dates.AddMonth(today[:7], -back), Basis: "share"})
		if err != nil {
			return nil, err
		}
		for _, m := range []struct {
			month  string
			totals []dashboard.CurrencyMonthTotals
		}{{summary.Month, summary.Totals}, {summary.PreviousMonth, summary.PreviousTotals}} {
			i := slices.IndexFunc(m.totals, func(t dashboard.CurrencyMonthTotals) bool { return t.Currency == Currency })
			if m.month < startMonth || i < 0 || m.totals[i].Income == 0 && m.totals[i].Expenses == 0 {
				continue
			}
			months++
			spent += m.totals[i].Expenses
		}
	}
	if months < minSpendingMonths || spent == 0 {
		return nil, nil
	}
	average := int64(js.Round(float64(spent) / float64(months)))
	return &average, nil
}

// yearlyPillar3a is the average of the ordinary contributions of the last three
// full years, counted from the first year that had any; 0 without.
func yearlyPillar3a(ctx context.Context, userID, today string) (int64, error) {
	thisYear, _ := strconv.Atoi(today[:4])
	contributions, err := pillar3a.ListContributions(ctx, userID, pillar3a.ListOptions{})
	if err != nil {
		return 0, err
	}
	first, recent, paid := 0, 0, int64(0)
	for _, c := range contributions {
		if c.Kind != "ordinary" || c.Year >= thisYear {
			continue
		}
		if first == 0 || c.Year < first {
			first = c.Year
		}
		if c.Year >= thisYear-pillar3aYears {
			recent++
			paid += c.Amount
		}
	}
	if recent == 0 {
		return 0, nil
	}
	from := max(thisYear-pillar3aYears, first)
	return int64(js.Round(float64(paid) / float64(thisYear-from))), nil
}

func ahvOf(p Profile, today string) *Ahv {
	if p.AhvSource == nil {
		return nil
	}
	switch *p.AhvSource {
	case "none":
		return &Ahv{}
	case "amount":
		if p.AhvMonthly != nil {
			return &Ahv{Monthly: *p.AhvMonthly}
		}
	case "estimate":
		if p.AhvIncome != nil {
			year, _ := strconv.Atoi(today[:4])
			return &Ahv{EstimateAhvMonthly(*p.AhvIncome, p.AhvMissingYears, year), AhvYear(year).Unconfirmed}
		}
	}
	return nil
}

// Overview is everything the pension page shows, with the estimate for the
// query's choice.
func Overview(ctx context.Context, userID, today string, query Query) (*PageData, error) {
	profile, err := GetProfile(ctx, userID)
	if err != nil {
		return nil, err
	}
	accounts, err := ledger.ListAccounts(ctx, userID, today)
	if err != nil {
		return nil, err
	}
	certificates, err := ListCertificates(ctx, userID, profile.BirthMonth)
	if err != nil {
		return nil, err
	}
	data := &PageData{
		Today: today, Profile: profile, Accounts: []AccountRef{}, Certificates: certificates,
		Current: []string{}, Uncounted: []Uncounted{}, Ages: []int{}, Missing: []string{}, Cantons: capitaltax.Cantons,
	}
	var current []CertificateView
	for _, a := range accounts {
		if a.Type == "pillar_3a" && !a.Archived {
			data.Pillar3a.Value += a.Balance
		}
		if a.Type != "pension" || a.Currency != Currency {
			continue
		}
		data.Accounts = append(data.Accounts, AccountRef{a.ID, a.Name, a.Archived})
		if a.Archived {
			continue
		}
		// The list is newest first, so the first of an account is its newest.
		i := slices.IndexFunc(certificates, func(c CertificateView) bool { return c.AccountID == a.ID })
		switch {
		case i < 0:
			if a.Balance != 0 {
				data.Uncounted = append(data.Uncounted, Uncounted{a.ID, a.Name, "no_certificate"})
			}
		case a.Balance == 0 && certificates[i].Savings > 0 && certificates[i].AsOf <= today:
			data.Uncounted = append(data.Uncounted, Uncounted{a.ID, a.Name, "empty"})
		default:
			current = append(current, certificates[i])
		}
	}
	funds := []Fund{}
	certified := []Certificate{}
	for _, c := range current {
		cert := Certificate{c.AsOf, c.Savings, c.Projected, c.InterestBps, c.YearlyPension, c.Early}
		certified = append(certified, cert)
		funds = append(funds, Fund{AccountID: c.AccountID, Certificate: cert, HomeWithdrawal: c.HomeWithdrawal})
		data.Current = append(data.Current, c.ID)
	}

	if profile.MonthlySpending != nil {
		data.Spending = &Spending{*profile.MonthlySpending, true}
	} else {
		average, err := averageSpending(ctx, userID, today)
		if err != nil {
			return nil, err
		}
		if average != nil {
			data.Spending = &Spending{*average, false}
		}
	}
	if data.Pillar3a.Yearly, err = yearlyPillar3a(ctx, userID, today); err != nil {
		return nil, err
	}
	data.Ahv = ahvOf(profile, today)
	if profile.BirthMonth != nil {
		data.Ages = RetirementAges(certified, *profile.BirthMonth, today)
		if data.Ahv != nil {
			data.Input = &Input{
				BirthMonth: *profile.BirthMonth, Today: today, RetirementAge: ReferenceAge, Funds: funds,
				AhvMonthly: data.Ahv.Monthly, Pillar3a: data.Pillar3a,
			}
		}
	}

	// With several funds the buy-in goes where the certificate allows the most.
	var buyInTo *CertificateView
	allowed := slices.DeleteFunc(slices.Clone(current), func(c CertificateView) bool { return orZero(c.MaxBuyIn) <= 0 })
	if len(allowed) > 0 {
		slices.SortStableFunc(allowed, func(a, b CertificateView) int { return cmp.Compare(*b.MaxBuyIn, *a.MaxBuyIn) })
		buyInTo = &allowed[0]
	}
	data.Scenario = Scenario{Choice: Choice{Age: ReferenceAge, LumpBps: query.LumpBps}}
	if query.Age != nil && slices.Contains(data.Ages, *query.Age) {
		data.Scenario.Age = *query.Age
	}
	if buyInTo != nil {
		data.Scenario.BuyIn = min(query.BuyIn, *buyInTo.MaxBuyIn)
		data.Scenario.MaxBuyIn, data.Scenario.BuyInAccountID = buyInTo.MaxBuyIn, &buyInTo.AccountID
	} else {
		data.Scenario.BuyIn = min(query.BuyIn, 0)
	}

	if len(current) == 0 {
		data.Missing = append(data.Missing, "certificate")
	}
	if profile.BirthMonth == nil {
		data.Missing = append(data.Missing, "birthMonth")
	}
	if data.Ahv == nil {
		data.Missing = append(data.Missing, "ahv")
	}
	if data.Input != nil {
		in := ScenarioInput(*data.Input, data.Scenario.Choice)
		if data.Projection = Project(in); data.Projection != nil {
			data.Projection.LumpSumTax = lumpSumTaxOf(in, data.Projection.Projection, profile)
		}
	}
	return data, nil
}
