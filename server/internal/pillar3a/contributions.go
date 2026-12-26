package pillar3a

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
)

type DetectedContribution struct {
	TransactionID string `db:"transaction_id" json:"transactionId"`
	// AccountID is the account the payment was made from.
	AccountID   string `db:"account_id" json:"accountId"`
	PortfolioID string `db:"portfolio_id" json:"portfolioId"`
	BookingDate string `db:"booking_date" json:"bookingDate"`
	// Amount is the positive CHF amount paid.
	Amount int64 `db:"amount" json:"amount"`
}

type ContributionView struct {
	// Key is stable: `tx:<transactionId>` for detected payments, else `c:<id>`.
	Key string `json:"key"`
	// ID of the contribution row (a manual entry or an annotation); nil for a plain detected payment.
	ID            *string `json:"id"`
	TransactionID *string `json:"transactionId"`
	Source        string  `json:"source"`
	PortfolioID   string  `json:"portfolioId"`
	PortfolioName string  `json:"portfolioName"`
	// AccountID is the pillar 3a account of the portfolio.
	AccountID         string  `json:"accountId"`
	PaidFromAccountID *string `json:"paidFromAccountId"`
	BookingDate       *string `json:"bookingDate"`
	// Date is the credit date: it sets the tax year.
	Date     string  `json:"date"`
	Year     int     `json:"year"`
	Amount   int64   `json:"amount"`
	Kind     string  `json:"kind"`
	GapYears []int   `json:"gapYears"`
	Note     *string `json:"note"`
	// DateOverridden: the credit date was set by hand.
	DateOverridden      bool    `json:"dateOverridden"`
	LateDecemberWarning *string `json:"lateDecemberWarning"`
}

// OrphanAnnotation is an annotation whose payment is no longer detected: its
// reference changed, the transaction became a mirror, a refund cancelled it, or
// the amount or currency changed. It is not a contribution, but the gap years
// of a buy-in stay closed until the user deletes it.
type OrphanAnnotation struct {
	ID            string  `json:"id"`
	TransactionID string  `json:"transactionId"`
	PortfolioID   string  `json:"portfolioId"`
	PortfolioName string  `json:"portfolioName"`
	Date          string  `json:"date"`
	Kind          string  `json:"kind"`
	GapYears      []int   `json:"gapYears"`
	Note          *string `json:"note"`
}

// Target names a stored contribution by its id or its transaction.
type Target struct {
	ID            string `json:"id"`
	TransactionID string `json:"transactionId"`
}

type Saved struct {
	Contribution ContributionView `json:"contribution"`
	// Warnings are non-blocking hints.
	Warnings []string `json:"warnings"`
}

// paymentsQuery selects CHF transactions carrying a portfolio's deposit
// reference. Only the paying side: a mirror copies its source's reference.
func paymentsQuery(userID, sign, join, order string) (string, []any) {
	expr, ws := MatchReferenceSQL("t.reference")
	args := append([]any{userID}, ws...)
	return `SELECT t.id AS transaction_id, t.account_id, p.id AS portfolio_id, t.booking_date, t.amount
		FROM transactions t JOIN portfolios p ON p.user_id = ? AND p.deposit_reference = ` + expr + join + `
		WHERE t.user_id = ? AND t.source <> 'mirror' AND t.reference IS NOT NULL AND t.amount ` + sign + ` 0 AND t.currency = 'CHF'
		ORDER BY ` + order, append(args, userID)
}

// toDetected takes refunds off the detected payments. A credit reduces the
// newest payment of the same portfolio from the same account that is not newer
// than the credit, then older ones; a fully refunded payment drops out, a credit
// beyond what was paid is ignored.
func toDetected(paid, credits []DetectedContribution) []DetectedContribution {
	for i := range paid {
		paid[i].Amount = -paid[i].Amount
	}
	for _, credit := range credits {
		var candidates []*DetectedContribution
		for i := range paid {
			p := &paid[i]
			if p.PortfolioID == credit.PortfolioID && p.AccountID == credit.AccountID && p.BookingDate <= credit.BookingDate {
				candidates = append(candidates, p)
			}
		}
		slices.SortStableFunc(candidates, func(a, b *DetectedContribution) int {
			return cmp.Or(strings.Compare(b.BookingDate, a.BookingDate), strings.Compare(b.TransactionID, a.TransactionID))
		})
		left := credit.Amount
		for _, p := range candidates {
			if left <= 0 {
				break
			}
			take := min(left, p.Amount)
			p.Amount -= take
			left -= take
		}
	}
	return slices.DeleteFunc(paid, func(p DetectedContribution) bool { return p.Amount <= 0 })
}

// DetectedContributions is the outgoing CHF payments on any of the user's
// accounts that carry the deposit reference of one of the portfolios (open or
// closed), net of refunds back to the paying account. Newest first.
//
// Dismissed transfers are deliberately not consulted: "this is not a transfer"
// decides income and expense totals, while a payment with the reference stays a
// contribution, the money did go to the pension account.
func DetectedContributions(ctx context.Context, userID string) ([]DetectedContribution, error) {
	q, args := paymentsQuery(userID, "<", "", "t.booking_date DESC, t.id DESC")
	paid, err := db.All[DetectedContribution](ctx, q, args...)
	if err != nil {
		return nil, err
	}
	// The 3a account itself is skipped: a deposit shows up there with the same
	// reference when its statements are imported.
	q, args = paymentsQuery(userID, ">", " AND p.account_id <> t.account_id", "t.booking_date, t.id")
	credits, err := db.All[DetectedContribution](ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return toDetected(paid, credits), nil
}

type gapRow struct {
	ContributionID string `db:"contribution_id"`
	Year           int    `db:"year"`
}

var contributionColumns = db.Cols[model.Pillar3aContribution]("c")

// loadAll is the detected payments merged with their annotations and the
// manual entries, newest credit date first, and the orphaned annotations.
func loadAll(ctx context.Context, userID string) ([]ContributionView, []OrphanAnnotation, error) {
	views, orphans := []ContributionView{}, []OrphanAnnotation{}
	type portfolio struct {
		ID        string `db:"id"`
		Name      string `db:"name"`
		AccountID string `db:"account_id"`
	}
	portfolioList, err := db.All[portfolio](ctx, "SELECT id, name, account_id FROM portfolios WHERE user_id = ?", userID)
	if err != nil {
		return nil, nil, err
	}
	rows, err := db.All[model.Pillar3aContribution](ctx, "SELECT "+contributionColumns+" FROM pillar_3a_contributions c WHERE c.user_id = ?", userID)
	if err != nil {
		return nil, nil, err
	}
	gaps, err := db.All[gapRow](ctx, "SELECT contribution_id, year FROM pillar_3a_buy_in_years WHERE user_id = ? ORDER BY year", userID)
	if err != nil {
		return nil, nil, err
	}
	detected, err := DetectedContributions(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	byID := map[string]portfolio{}
	for _, p := range portfolioList {
		byID[p.ID] = p
	}
	gapYears := map[string][]int{}
	for _, g := range gaps {
		gapYears[g.ContributionID] = append(gapYears[g.ContributionID], g.Year)
	}
	yearsOf := func(kind, id string) []int {
		if kind != "buy_in" || gapYears[id] == nil {
			return []int{}
		}
		return gapYears[id]
	}
	live := map[string]bool{}
	for _, d := range detected {
		live[d.TransactionID] = true
	}
	annotations := map[string]model.Pillar3aContribution{}
	for _, r := range rows {
		if r.TransactionID == nil {
			continue
		}
		annotations[*r.TransactionID] = r
		if !live[*r.TransactionID] {
			orphans = append(orphans, OrphanAnnotation{r.ID, *r.TransactionID, r.PortfolioID, byID[r.PortfolioID].Name, r.Date, r.Kind, yearsOf(r.Kind, r.ID), r.Note})
		}
	}
	for _, d := range detected {
		p := byID[d.PortfolioID]
		v := ContributionView{
			Key: "tx:" + d.TransactionID, TransactionID: &d.TransactionID, Source: "detected",
			PortfolioID: p.ID, PortfolioName: p.Name, AccountID: p.AccountID,
			PaidFromAccountID: &d.AccountID, BookingDate: &d.BookingDate,
			Date: d.BookingDate, Amount: d.Amount, Kind: "ordinary", GapYears: []int{},
		}
		if a, ok := annotations[d.TransactionID]; ok {
			v.ID, v.Date, v.Kind, v.Note = &a.ID, a.Date, a.Kind, a.Note
			v.GapYears = yearsOf(a.Kind, a.ID)
			v.DateOverridden = a.Date != d.BookingDate
		}
		v.Year = TaxYearOf(v.Date)
		if !v.DateOverridden {
			v.LateDecemberWarning = LateDecemberWarning(d.BookingDate)
		}
		views = append(views, v)
	}
	for _, r := range rows {
		p, ok := byID[r.PortfolioID]
		if r.TransactionID != nil || !ok {
			continue
		}
		views = append(views, ContributionView{
			Key: "c:" + r.ID, ID: &r.ID, Source: "manual",
			PortfolioID: p.ID, PortfolioName: p.Name, AccountID: p.AccountID,
			Date: r.Date, Year: TaxYearOf(r.Date), Amount: r.Amount, Kind: r.Kind, GapYears: yearsOf(r.Kind, r.ID), Note: r.Note,
		})
	}
	slices.SortStableFunc(views, func(a, b ContributionView) int {
		return cmp.Or(strings.Compare(b.Date, a.Date), strings.Compare(a.Key, b.Key))
	})
	return views, orphans, nil
}

func ListOrphanAnnotations(ctx context.Context, userID string) ([]OrphanAnnotation, error) {
	_, orphans, err := loadAll(ctx, userID)
	return orphans, err
}

type ListOptions struct {
	// Year limits the list to one tax year.
	Year *int `json:"year"`
}

func ListContributions(ctx context.Context, userID string, opts ListOptions) ([]ContributionView, error) {
	views, _, err := loadAll(ctx, userID)
	if err != nil || opts.Year == nil {
		return views, err
	}
	return slices.DeleteFunc(views, func(c ContributionView) bool { return c.Year != *opts.Year }), nil
}

// ContributionFacts is what the rules need: every effective contribution but the
// one with exceptKey. Orphaned buy-ins keep their gap years closed.
func ContributionFacts(views []ContributionView, exceptKey string, orphans []OrphanAnnotation) ([]ContributionFact, []BuyInYearFact) {
	contributions, years := []ContributionFact{}, []BuyInYearFact{}
	for _, c := range views {
		if c.Key == exceptKey {
			continue
		}
		contributions = append(contributions, ContributionFact{c.Year, c.Kind, c.Amount})
		if c.Kind == "buy_in" && c.ID != nil {
			for _, y := range c.GapYears {
				years = append(years, BuyInYearFact{y, *c.ID})
			}
		}
	}
	for _, o := range orphans {
		if o.Kind == "buy_in" {
			for _, y := range o.GapYears {
				years = append(years, BuyInYearFact{y, o.ID})
			}
		}
	}
	return contributions, years
}

func AgeBenefitDrawn(ctx context.Context, userID string) (bool, error) {
	id, err := db.First[string](ctx, "SELECT id FROM portfolios WHERE user_id = ? AND close_reason = 'age' LIMIT 1", userID)
	return id != nil, err
}

type buyInFacts struct {
	views    []ContributionView
	orphans  []OrphanAnnotation
	settings []YearSetting
	drawn    bool
}

func loadFacts(ctx context.Context, userID string) (f buyInFacts, err error) {
	if f.views, f.orphans, err = loadAll(ctx, userID); err != nil {
		return f, err
	}
	if f.settings, err = ListYearSettings(ctx, userID); err != nil {
		return f, err
	}
	f.drawn, err = AgeBenefitDrawn(ctx, userID)
	return f, err
}

type buyIn struct {
	key            string
	contributionID *string
	date           string
	amount         int64
	gapYears       []int
}

// evaluate applies the buy-in rules to facts the caller loaded.
func (f buyInFacts) evaluate(in buyIn, today string) BuyInCheck {
	contributions, buyInYears := ContributionFacts(f.views, in.key, f.orphans)
	year := TaxYearOf(in.date)
	return ValidateBuyIn(BuyInInput{
		Year:              year,
		Amount:            in.amount,
		GapYears:          in.gapYears,
		Gaps:              GapsFor(GapsInput{buyInYears, contributions, f.settings, today}),
		AgeBenefitDrawn:   f.drawn,
		OrdinaryPaid:      sumOf(contributions, year, "ordinary"),
		OrdinaryLimit:     LimitOf(year, SettingFor(year, f.settings)).Limit,
		OtherBuyInsInYear: sumOf(contributions, year, "buy_in"),
		ContributionID:    in.contributionID,
		Today:             today,
	})
}

func (f buyInFacts) find(key string) *ContributionView {
	for i := range f.views {
		if f.views[i].Key == key {
			return &f.views[i]
		}
	}
	return nil
}

type buyInProblem struct {
	key    string
	check  BuyInCheck
	date   string
	amount int64
}

// errorsOfBuyIns is the errors of every saved buy-in under the rules as they stand.
func (f buyInFacts) errorsOfBuyIns(today string) []buyInProblem {
	var out []buyInProblem
	for _, v := range f.views {
		if v.Kind != "buy_in" {
			continue
		}
		check := f.evaluate(buyIn{v.Key, v.ID, v.Date, v.Amount, v.GapYears}, today)
		if len(check.Errors) > 0 {
			out = append(out, buyInProblem{v.Key, check, v.Date, v.Amount})
		}
	}
	return out
}

// assertNoNewBuyInErrors: a change may not break a buy-in that was fine before,
// e.g. by raising an ordinary contribution in a closed gap year or removing the
// one its full-payment precondition relies on. Buy-ins that were already invalid
// do not block unrelated changes. exceptKey is the contribution just saved,
// validated on its own.
func assertNoNewBuyInErrors(before, after []buyInProblem, exceptKey, what string) error {
	had := map[string][]string{}
	for _, p := range before {
		had[p.key] = p.check.Codes
	}
	var broken []string
	for _, p := range after {
		if p.key == exceptKey {
			continue
		}
		var fresh []string
		for i, e := range p.check.Errors {
			if !slices.Contains(had[p.key], p.check.Codes[i]) {
				fresh = append(fresh, e)
			}
		}
		if len(fresh) > 0 {
			broken = append(broken, "The buy-in of "+p.date+" ("+chf(p.amount)+") would become invalid: "+strings.Join(fresh, " "))
		}
	}
	if len(broken) > 0 {
		return errs.New(errs.Invalid, what+" "+strings.Join(broken, " "))
	}
	return nil
}

type BuyInQuery struct {
	// Key names the contribution being edited (see ContributionView.Key), "" for a new one.
	Key      string `json:"key"`
	Date     string `json:"date"`
	Amount   int64  `json:"amount"`
	GapYears []int  `json:"gapYears"`
}

// CheckBuyIn previews the buy-in rules without saving; today "" is the local date.
func CheckBuyIn(ctx context.Context, userID string, in BuyInQuery, today string) (BuyInCheck, error) {
	facts, err := loadFacts(ctx, userID)
	if err != nil {
		return BuyInCheck{}, err
	}
	var id *string
	if own := facts.find(in.Key); own != nil {
		id = own.ID
	}
	return facts.evaluate(buyIn{in.Key, id, in.Date, in.Amount, in.GapYears}, cmp.Or(today, clock.Today())), nil
}

// Stored is a contribution as it is stored: its row, the gap years it closes and its portfolio.
type Stored struct {
	Row           model.Pillar3aContribution `json:"row"`
	GapYears      []int                      `json:"gapYears"`
	PortfolioName string                     `json:"portfolioName"`
}

// ContributionFields is a contribution in the change log, with the gap years
// that live in a table of their own.
func ContributionFields(r model.Pillar3aContribution, gapYears []int) audit.Snapshot {
	years := append([]int{}, gapYears...)
	slices.Sort(years)
	return audit.Snapshot{"portfolioId": r.PortfolioID, "transactionId": r.TransactionID, "date": r.Date, "amount": r.Amount, "kind": r.Kind, "note": r.Note, "gapYears": years}
}

// FindContribution is nil when the user has none for the target.
func FindContribution(ctx context.Context, userID string, target Target) (*Stored, error) {
	column, value := "c.id", target.ID
	if target.ID == "" {
		column, value = "c.transaction_id", target.TransactionID
	}
	type found struct {
		model.Pillar3aContribution
		PortfolioName string `db:"portfolio_name"`
	}
	row, err := db.First[found](ctx, "SELECT "+contributionColumns+`, p.name AS portfolio_name FROM pillar_3a_contributions c
		JOIN portfolios p ON p.id = c.portfolio_id WHERE c.user_id = ? AND `+column+" = ? LIMIT 1", userID, value)
	if err != nil || row == nil {
		return nil, err
	}
	gaps, err := db.All[int](ctx, "SELECT year FROM pillar_3a_buy_in_years WHERE user_id = ? AND contribution_id = ? ORDER BY year", userID, row.ID)
	if err != nil {
		return nil, err
	}
	return &Stored{row.Pillar3aContribution, gaps, row.PortfolioName}, nil
}

type Spec struct {
	ExistingID    string  `json:"existingId"`
	TransactionID *string `json:"transactionId"`
	PortfolioID   string  `json:"portfolioId"`
	Date          string  `json:"date"`
	Amount        int64   `json:"amount"`
	Kind          string  `json:"kind"`
	GapYears      []int   `json:"gapYears"`
	Note          *string `json:"note"`
}

// Kept restores a deleted row under its old id and creation time.
type Kept struct {
	ID        string      `json:"id"`
	CreatedAt *db.Instant `json:"createdAt"`
}

// SaveContributionInTx is the buy-in checks and the writes of saving a
// contribution, under the ledger lock; it records nothing.
func SaveContributionInTx(ctx context.Context, userID string, spec Spec, today string, kept Kept) (before *Stored, after Stored, warnings []string, err error) {
	warnings = []string{}
	factsBefore, err := loadFacts(ctx, userID)
	if err != nil {
		return nil, after, warnings, err
	}
	if spec.ExistingID != "" {
		if before, err = FindContribution(ctx, userID, Target{ID: spec.ExistingID}); err != nil {
			return nil, after, warnings, err
		}
		if before == nil {
			return nil, after, warnings, errs.NotFound("Contribution")
		}
	}
	key := ""
	var existing *string
	if spec.ExistingID != "" {
		key, existing = "c:"+spec.ExistingID, &spec.ExistingID
	}
	if spec.TransactionID != nil {
		key = "tx:" + *spec.TransactionID
	}
	gapYears := []int{}
	if spec.Kind == "buy_in" {
		gapYears = unique(spec.GapYears)
		check := factsBefore.evaluate(buyIn{key, existing, spec.Date, spec.Amount, gapYears}, today)
		if len(check.Errors) > 0 {
			return nil, after, warnings, errs.ForField(errs.Invalid, strings.Join(check.Errors, " "), "gapYears")
		}
		warnings = check.Warnings
	}
	values := db.Values{"portfolio_id": spec.PortfolioID, "date": spec.Date, "amount": spec.Amount, "kind": spec.Kind, "note": spec.Note}
	id := spec.ExistingID
	if id != "" {
		_, err = db.Update(ctx, "pillar_3a_contributions", values, "user_id = ? AND id = ?", userID, id)
	} else {
		values["user_id"], values["transaction_id"] = userID, spec.TransactionID
		if kept.ID != "" {
			values["id"] = kept.ID
		}
		if kept.CreatedAt != nil {
			values["created_at"] = *kept.CreatedAt
		}
		id, err = db.Insert(ctx, "pillar_3a_contributions", values)
	}
	if err != nil {
		return nil, after, warnings, err
	}
	if _, err = db.Delete(ctx, "pillar_3a_buy_in_years", "contribution_id = ?", id); err != nil {
		return nil, after, warnings, err
	}
	for _, year := range gapYears {
		if _, err = db.Insert(ctx, "pillar_3a_buy_in_years", db.Values{"user_id": userID, "contribution_id": id, "year": year}); err != nil {
			return nil, after, warnings, err
		}
	}
	factsAfter, err := loadFacts(ctx, userID)
	if err != nil {
		return nil, after, warnings, err
	}
	savedKey := "c:" + id
	if spec.TransactionID != nil {
		savedKey = "tx:" + *spec.TransactionID
	}
	if err = assertNoNewBuyInErrors(factsBefore.errorsOfBuyIns(today), factsAfter.errorsOfBuyIns(today), savedKey, "This change is not possible."); err != nil {
		return nil, after, warnings, err
	}
	stored, err := FindContribution(ctx, userID, Target{ID: id})
	if err == nil && stored == nil {
		err = errs.ChangedMeanwhile()
	}
	if err != nil {
		return nil, after, warnings, err
	}
	return before, *stored, warnings, nil
}

func save(ctx context.Context, userID string, spec Spec, today string) (Saved, error) {
	var savedID string
	out := Saved{Warnings: []string{}}
	err := db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		before, after, warnings, err := SaveContributionInTx(ctx, userID, spec, today, Kept{})
		if err != nil {
			return err
		}
		savedID, out.Warnings = after.Row.ID, warnings
		entry := audit.Entry{UserID: userID, EntityID: savedID, Summary: audit.DatedSummary(after.PortfolioName, after.Row.Date)}
		fields := ContributionFields(after.Row, after.GapYears)
		if before != nil {
			entry.Action = "pillar3a_contribution.update"
			return audit.RecordUpdate(ctx, entry, ContributionFields(before.Row, before.GapYears), fields)
		}
		entry.Action, entry.After = "pillar3a_contribution.create", fields
		if after.Row.TransactionID != nil {
			entry.Action = "pillar3a_contribution.annotate"
		}
		_, err = audit.Record(ctx, entry)
		return err
	})
	// Two annotations of one payment can both find no row and both insert: the
	// loser hits the unique index.
	switch {
	case errs.IsUniqueViolationOn(err, "pillar_3a_contributions_transaction_uq", "pillar_3a_contributions", "transaction_id"):
		return out, errs.New(errs.Conflict, "This payment was just saved from another request. Reload and try again.")
	case errs.IsUniqueViolationOn(err, "pillar_3a_buy_in_years_user_year_uq", "pillar_3a_buy_in_years", "user_id", "year"):
		return out, errs.ForField(errs.Conflict, "A gap year can only be closed by one buy-in.", "gapYears")
	case err != nil:
		return out, err
	}
	views, _, err := loadAll(ctx, userID)
	if err != nil {
		return out, err
	}
	for _, c := range views {
		if c.ID != nil && *c.ID == savedID {
			out.Contribution = c
			return out, nil
		}
	}
	return out, errs.NotFound("Contribution")
}

func manualSpec(existingID string, in ManualInput) Spec {
	return Spec{ExistingID: existingID, PortfolioID: in.PortfolioID, Date: in.Date, Amount: in.Amount, Kind: in.Kind, GapYears: in.GapYears, Note: in.Note}
}

// AddManualContribution records a contribution the app cannot see as a payment,
// e.g. one paid from an account that is not tracked. today "" is the local date.
func AddManualContribution(ctx context.Context, userID string, in ManualInput, today string) (Saved, error) {
	if _, err := findPortfolio(ctx, userID, in.PortfolioID); err != nil {
		return Saved{}, err
	}
	return save(ctx, userID, manualSpec("", in), cmp.Or(today, clock.Today()))
}

func UpdateManualContribution(ctx context.Context, userID, id string, in ManualInput, today string) (Saved, error) {
	found, err := db.First[string](ctx, "SELECT id FROM pillar_3a_contributions WHERE user_id = ? AND id = ? AND transaction_id IS NULL LIMIT 1", userID, id)
	if err == nil && found == nil {
		err = errs.NotFound("Contribution")
	}
	if err != nil {
		return Saved{}, err
	}
	if _, err := findPortfolio(ctx, userID, in.PortfolioID); err != nil {
		return Saved{}, err
	}
	return save(ctx, userID, manualSpec(id, in), cmp.Or(today, clock.Today()))
}

// UpdateDetectedContribution annotates a detected payment: kind, credit date,
// gap years and note. The amount always comes from the transaction.
func UpdateDetectedContribution(ctx context.Context, userID, transactionID string, in Details, today string) (Saved, error) {
	detected, err := DetectedContributions(ctx, userID)
	if err != nil {
		return Saved{}, err
	}
	i := slices.IndexFunc(detected, func(d DetectedContribution) bool { return d.TransactionID == transactionID })
	if i < 0 {
		return Saved{}, errs.NotFound("Contribution")
	}
	existing, err := db.Value[string](ctx, "SELECT id FROM pillar_3a_contributions WHERE user_id = ? AND transaction_id = ? LIMIT 1", userID, transactionID)
	if err != nil {
		return Saved{}, err
	}
	return save(ctx, userID, Spec{
		ExistingID: existing, TransactionID: &transactionID, PortfolioID: detected[i].PortfolioID,
		Date: in.Date, Amount: detected[i].Amount, Kind: in.Kind, GapYears: in.GapYears, Note: in.Note,
	}, cmp.Or(today, clock.Today()))
}

// DeleteContributionInTx is the buy-in checks and the delete of DeleteContribution; it records nothing.
func DeleteContributionInTx(ctx context.Context, userID string, target Target, today string) (Stored, error) {
	factsBefore, err := loadFacts(ctx, userID)
	if err != nil {
		return Stored{}, err
	}
	found, err := FindContribution(ctx, userID, target)
	if err == nil && found == nil {
		err = errs.NotFound("Contribution")
	}
	if err != nil {
		return Stored{}, err
	}
	if _, err := db.Delete(ctx, "pillar_3a_contributions", "user_id = ? AND id = ?", userID, found.Row.ID); err != nil {
		return Stored{}, err
	}
	factsAfter, err := loadFacts(ctx, userID)
	if err != nil {
		return Stored{}, err
	}
	return *found, assertNoNewBuyInErrors(factsBefore.errorsOfBuyIns(today), factsAfter.errorsOfBuyIns(today), "", "This cannot be deleted.")
}

// DeleteContribution deletes a manual contribution, an annotation (the payment
// is a plain ordinary contribution again) or an orphaned annotation. Gap years
// of a buy-in are released. Refused when it would invalidate another buy-in.
func DeleteContribution(ctx context.Context, userID string, target Target, today string) error {
	today = cmp.Or(today, clock.Today())
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		deleted, err := DeleteContributionInTx(ctx, userID, target, today)
		if err != nil {
			return err
		}
		before := ContributionFields(deleted.Row, deleted.GapYears)
		before["createdAt"] = deleted.Row.CreatedAt.Ms()
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "pillar3a_contribution.delete", EntityID: deleted.Row.ID,
			Summary: audit.DatedSummary(deleted.PortfolioName, deleted.Row.Date), Before: before})
		return err
	})
}
