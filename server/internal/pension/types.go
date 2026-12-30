package pension

import (
	"slices"

	"github.com/OrellBuehler/kept/server/internal/pension/capitaltax"
)

// The data of the pension page. The web page and both apps are built from it:
// released apps depend on these names, so change them additively only. Amounts
// are CHF minor units; nil means not known.

var AhvSources = []string{"amount", "estimate", "none"}

var CertificateProblems = map[string]string{
	ProjectedTooLow: "The projected savings are lower than today's savings with interest. Check the two numbers.",
	AfterRetirement: "This date is after your 65th birthday.",
	EarlyTooHigh:    "The savings and the pension cannot be higher at an earlier age than at a later one.",
}

// The warnings of a projection, in the order they are listed.
const (
	// WarnBuyInLumpSum: a buy-in now and a lump sum within three years do not go together.
	WarnBuyInLumpSum = "buy_in_lump_sum"
	// WarnHomeWithdrawalFirst: a home withdrawal must be repaid before a buy-in.
	WarnHomeWithdrawalFirst = "home_withdrawal_first"
	// WarnLumpSumConsent: a married person needs the partner's written consent for a lump sum.
	WarnLumpSumConsent = "lump_sum_consent"
	// WarnAhvUntil65: stopping early does not end the contributions to AHV.
	WarnAhvUntil65 = "ahv_until_65"
	// WarnAhvWomen: a reference age or a supplement of their own applies to these birth years.
	WarnAhvWomen = "ahv_women_born_1961_1969"
)

type Profile struct {
	// BirthMonth is YYYY-MM.
	BirthMonth *string `db:"birth_month" json:"birthMonth"`
	// AhvSource is nil until the user has answered.
	AhvSource *string `db:"ahv_source" json:"ahvSource"`
	// AhvMonthly is, for source "amount", the monthly pension at 65 without the 13th.
	AhvMonthly *int64 `db:"ahv_monthly" json:"ahvMonthly"`
	// AhvIncome is, for source "estimate", the average yearly income.
	AhvIncome       *int64 `db:"ahv_income" json:"ahvIncome"`
	AhvMissingYears int    `db:"ahv_missing_years" json:"ahvMissingYears"`
	// MonthlySpending is typed by the user; nil means their own average.
	MonthlySpending *int64 `db:"monthly_spending" json:"monthlySpending"`
	// Canton is the canton whose tax applies to a lump sum, as its two letters.
	Canton *string `db:"canton" json:"canton"`
	// Married is nil until the user has said it; it counts as no.
	Married *bool `db:"married" json:"married"`
}

type AccountRef struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Archived bool   `json:"archived"`
}

// Uncounted is a pension account the estimate leaves out.
type Uncounted struct {
	AccountID string `json:"accountId"`
	Name      string `json:"name"`
	// Reason is "empty" (it has a certificate, but its balance is zero since: the
	// money has moved) or "no_certificate" (it holds money and has none).
	Reason string `json:"reason"`
}

type CertificateView struct {
	ID             string `json:"id"`
	AccountID      string `json:"accountId"`
	AccountName    string `json:"accountName"`
	AsOf           string `json:"asOf"`
	Savings        int64  `json:"savings"`
	Projected      int64  `json:"projected"`
	InterestBps    int64  `json:"interestBps"`
	YearlyPension  *int64 `json:"yearlyPension"`
	MaxBuyIn       *int64 `json:"maxBuyIn"`
	HomeWithdrawal *int64 `json:"homeWithdrawal"`
	// Early is by age, youngest first.
	Early []EarlyRetirement `json:"early"`
	// Problem is what does not fit about the numbers; see CertificateProblems.
	Problem *string `json:"problem"`
}

// Choice is what the user tries out; nothing of it is stored.
type Choice struct {
	Age int `json:"age"`
	// LumpBps is the share of the pension fund taken as a lump sum.
	LumpBps int64 `json:"lumpBps"`
	BuyIn   int64 `json:"buyIn"`
	// BuyInAccountID is the fund the buy-in goes into; nil when no certificate allows one.
	BuyInAccountID *string `json:"buyInAccountId"`
}

type Scenario struct {
	Choice
	MaxBuyIn *int64 `json:"maxBuyIn"`
}

type ProjectionView struct {
	Projection
	Warnings []string `json:"warnings"`
	// LumpSumTax is the tax on what is paid out once. Nil while the canton is
	// not known, and when everything is paid as a pension.
	LumpSumTax *LumpSumTax `json:"lumpSumTax"`
}

type Spending struct {
	Monthly int64 `json:"monthly"`
	Own     bool  `json:"own"`
}

type Ahv struct {
	Monthly     int64 `json:"monthly"`
	Unconfirmed bool  `json:"unconfirmed"`
}

type PageData struct {
	Today   string  `json:"today"`
	Profile Profile `json:"profile"`
	// Accounts are the user's pension accounts in CHF, in display order.
	Accounts []AccountRef `json:"accounts"`
	// Certificates are all of them, newest first.
	Certificates []CertificateView `json:"certificates"`
	// Current are the ids of the newest certificate of each account that counts.
	Current []string `json:"current"`
	// Uncounted are the accounts left out although they are not archived.
	Uncounted []Uncounted `json:"uncounted"`
	// Spending is monthly. Own: typed by the user, else the average of their
	// payments. Nil with neither.
	Spending *Spending `json:"spending"`
	Pillar3a Pillar3a  `json:"pillar3a"`
	// Ahv is the monthly AHV pension at 65 without the 13th; nil while not answered.
	Ahv *Ahv `json:"ahv"`
	// Ages are the retirement ages that can be tried.
	Ages []int `json:"ages"`
	// Input is what the defaults are computed from; nil while birth month or AHV is missing.
	Input    *Input   `json:"input"`
	Scenario Scenario `json:"scenario"`
	// Projection is the estimate for Scenario. Nil while something in Missing
	// other than the certificate is open; nil with Missing empty once 65 is reached.
	Projection *ProjectionView `json:"projection"`
	Missing    []string        `json:"missing"`
	// Cantons are what the profile's canton can be, by name.
	Cantons []capitaltax.Canton `json:"cantons"`
}

// ScenarioInput is the defaults with a choice applied.
func ScenarioInput(in Input, choice Choice) Input {
	in.RetirementAge, in.LumpSumBps = choice.Age, choice.LumpBps
	in.Funds = slices.Clone(in.Funds)
	for i, f := range in.Funds {
		in.Funds[i].BuyIn = 0
		if choice.BuyInAccountID != nil && f.AccountID == *choice.BuyInAccountID {
			in.Funds[i].BuyIn = choice.BuyIn
		}
	}
	return in
}

func warningsOf(in Input, p Projection) []string {
	birthYear := number(in.BirthMonth, 0)
	buyIn := slices.ContainsFunc(in.Funds, func(f Fund) bool { return f.BuyIn > 0 })
	withdrawn := slices.ContainsFunc(in.Funds, func(f Fund) bool { return orZero(f.HomeWithdrawal) > 0 })
	out := []string{}
	for _, w := range []struct {
		code    string
		applies bool
	}{
		{WarnBuyInLumpSum, p.BuyInBlocksLumpSum},
		{WarnHomeWithdrawalFirst, buyIn && withdrawn},
		{WarnLumpSumConsent, p.LumpSum > 0},
		{WarnAhvUntil65, in.RetirementAge < ReferenceAge},
		{WarnAhvWomen, in.AhvMonthly > 0 && birthYear >= 1961 && birthYear <= 1969},
	} {
		if w.applies {
			out = append(out, w.code)
		}
	}
	return out
}

// Project is ProjectPension with the warnings that go with it.
func Project(in Input) *ProjectionView {
	p := ProjectPension(in)
	if p == nil {
		return nil
	}
	return &ProjectionView{Projection: *p, Warnings: warningsOf(in, *p)}
}
