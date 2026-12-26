package holdings

import (
	"cmp"
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/pillar3a"
)

type Pillar3aYear struct {
	Year         int    `json:"year"`
	Deduction    string `json:"deduction"`
	EarnedIncome *int64 `json:"earnedIncome"`
	// SettingInherited: the year has no setting of its own.
	SettingInherited bool  `json:"settingInherited"`
	Limit            int64 `json:"limit"`
	// LimitUnconfirmed: the limit is an estimate.
	LimitUnconfirmed bool  `json:"limitUnconfirmed"`
	Ordinary         int64 `json:"ordinary"`
	BuyIn            int64 `json:"buyIn"`
	// Gap is what ordinary contributions still could fill.
	Gap       int64   `json:"gap"`
	OverLimit int64   `json:"overLimit"`
	ClosedBy  *string `json:"closedBy"`
	// BuyInEligible: a buy-in may still close this year.
	BuyInEligible bool `json:"buyInEligible"`
}

type Pillar3aPortfolio struct {
	PortfolioID string `json:"portfolioId"`
	AccountID   string `json:"accountId"`
	AccountName string `json:"accountName"`
	// Archived account: listed, but left out of the totals.
	Archived         bool    `json:"archived"`
	Name             string  `json:"name"`
	Strategy         *string `json:"strategy"`
	DepositReference *string `json:"depositReference"`
	ClosedOn         *string `json:"closedOn"`
	CloseReason      *string `json:"closeReason"`
	// The newest value dated on or before today.
	LatestValue     *int64  `json:"latestValue"`
	LatestValueDate *string `json:"latestValueDate"`
	// Contributed is all contributions of all years.
	Contributed int64 `json:"contributed"`
	// Gain is LatestValue minus Contributed; nil without a value.
	Gain         *int64 `json:"gain"`
	ReportedGain *int64 `json:"reportedGain"`
	ReturnBps    *int64 `json:"returnBps"`
}

type Pillar3aTotals struct {
	// Value and Contributed of the portfolios open today, on accounts that are not archived.
	Value       int64 `json:"value"`
	Contributed int64 `json:"contributed"`
	Gain        int64 `json:"gain"`
	// AccountsValue is the balance of all pillar 3a accounts, portfolios and cash.
	AccountsValue int64 `json:"accountsValue"`
}

type Pillar3a struct {
	Today string `json:"today"`
	// Years newest first: from 2025 (or the earliest with contributions) to the running one.
	Years           []Pillar3aYear      `json:"years"`
	Gaps            []pillar3a.GapYear  `json:"gaps"`
	Portfolios      []Pillar3aPortfolio `json:"portfolios"`
	Totals          Pillar3aTotals      `json:"totals"`
	AgeBenefitDrawn bool                `json:"ageBenefitDrawn"`
	// OrphanAnnotations hold their buy-in gap years closed until deleted.
	OrphanAnnotations []pillar3a.OrphanAnnotation `json:"orphanAnnotations"`
}

func Pillar3aOverview(ctx context.Context, userID, today string) (Pillar3a, error) {
	out := Pillar3a{Today: today, Years: []Pillar3aYear{}, Portfolios: []Pillar3aPortfolio{}}
	views, err := pillar3a.ListContributions(ctx, userID, pillar3a.ListOptions{})
	if err != nil {
		return out, err
	}
	settings, err := pillar3a.ListYearSettings(ctx, userID)
	if err != nil {
		return out, err
	}
	if out.OrphanAnnotations, err = pillar3a.ListOrphanAnnotations(ctx, userID); err != nil {
		return out, err
	}
	contributions, buyInYears := pillar3a.ContributionFacts(views, "", out.OrphanAnnotations)
	out.Gaps = pillar3a.GapsFor(pillar3a.GapsInput{BuyInYears: buyInYears, Contributions: contributions, Settings: settings, Today: today})

	thisYear := pillar3a.TaxYearOf(today)
	firstYear := min(pillar3a.FirstBuyInGapYear, thisYear)
	for _, v := range views {
		firstYear = min(firstYear, v.Year)
	}
	for year := thisYear; year >= firstYear; year-- {
		setting := pillar3a.SettingFor(year, settings)
		limit := pillar3a.LimitOf(year, setting)
		y := Pillar3aYear{Year: year, Deduction: setting.Deduction, EarnedIncome: setting.EarnedIncome, SettingInherited: setting.Inherited,
			Limit: limit.Limit, LimitUnconfirmed: limit.Unconfirmed}
		for _, v := range views {
			switch {
			case v.Year != year:
			case v.Kind == "ordinary":
				y.Ordinary += v.Amount
			case v.Kind == "buy_in":
				y.BuyIn += v.Amount
			}
		}
		y.Gap, y.OverLimit = max(0, y.Limit-y.Ordinary), max(0, y.Ordinary-y.Limit)
		if i := slices.IndexFunc(out.Gaps, func(g pillar3a.GapYear) bool { return g.Year == year }); i >= 0 {
			y.ClosedBy = out.Gaps[i].ClosedBy
		}
		y.BuyInEligible = year >= pillar3a.FirstBuyInGapYear && year < thisYear && y.Gap > 0 && y.ClosedBy == nil
		out.Years = append(out.Years, y)
	}

	latest, err := pillar3a.LatestValues(ctx, userID, today)
	if err != nil {
		return out, err
	}
	contributedBy := map[string]int64{}
	for _, v := range views {
		contributedBy[v.PortfolioID] += v.Amount
	}

	type row struct {
		ID          string  `db:"id"`
		AccountID   string  `db:"account_id"`
		AccountName string  `db:"account_name"`
		Archived    bool    `db:"archived"`
		Name        string  `db:"name"`
		Strategy    *string `db:"strategy"`
		Reference   *string `db:"deposit_reference"`
		ClosedOn    *string `db:"closed_on"`
		CloseReason *string `db:"close_reason"`
		SortOrder   int64   `db:"sort_order"`
	}
	rows, err := db.All[row](ctx, `SELECT p.id, p.account_id, a.name AS account_name, a.archived, p.name, p.strategy, p.deposit_reference,
		p.closed_on, p.close_reason, p.sort_order FROM portfolios p JOIN accounts a ON a.id = p.account_id WHERE p.user_id = ?`, userID)
	if err != nil {
		return out, err
	}
	closed := func(r row) int {
		if r.ClosedOn != nil {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(rows, func(a, b row) int {
		return cmp.Or(closed(a)-closed(b), cmp.Compare(a.SortOrder, b.SortOrder), js.Compare(a.Name, b.Name))
	})

	for _, r := range rows {
		p := Pillar3aPortfolio{PortfolioID: r.ID, AccountID: r.AccountID, AccountName: r.AccountName, Archived: r.Archived, Name: r.Name,
			Strategy: r.Strategy, DepositReference: r.Reference, ClosedOn: r.ClosedOn, CloseReason: r.CloseReason, Contributed: contributedBy[r.ID]}
		v, valued := latest[r.ID]
		if valued {
			gain := v.Amount - p.Contributed
			p.LatestValue, p.LatestValueDate, p.Gain, p.ReportedGain = &v.Amount, &v.Date, &gain, v.Gain
			p.ReturnBps = pillar3a.ReturnBps(pillar3a.ValueFigures{Amount: v.Amount, Gain: v.Gain, GainBps: v.GainBps})
		}
		if !r.Archived && (r.ClosedOn == nil || today < *r.ClosedOn) {
			out.Totals.Value += v.Amount
			out.Totals.Contributed += p.Contributed
		}
		out.Portfolios = append(out.Portfolios, p)
	}
	out.Totals.Gain = out.Totals.Value - out.Totals.Contributed

	accounts, err := ledger.ListAccounts(ctx, userID, today)
	if err != nil {
		return out, err
	}
	for _, a := range accounts {
		if a.Type == "pillar_3a" && !a.Archived {
			out.Totals.AccountsValue += a.Balance
		}
	}
	out.AgeBenefitDrawn, err = pillar3a.AgeBenefitDrawn(ctx, userID)
	return out, err
}
