package tax

import (
	"cmp"
	"context"
	"slices"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/transfers"
)

type YearView struct {
	// ID is nil while the year only exists through tagged payments.
	ID            *string `json:"id"`
	Year          int64   `json:"year"`
	Authority     *string `json:"authority"`
	Currency      string  `json:"currency"`
	AssessedTotal *int64  `json:"assessedTotal"`
	Notes         *string `json:"notes"`
}

// PaymentLine is a payment of yours that counts for the year.
type PaymentLine struct {
	Line
	TransactionID string `json:"transactionId"`
	AccountID     string `json:"accountId"`
	Currency      string `json:"currency"`
	// Label is the counterparty or creditor name, for display only.
	Label *string `json:"label"`
	// Via is "tagged" (the transaction carries the year) or "bill" (allocated to a bill that does).
	Via     string   `json:"via"`
	BillIDs []string `json:"billIds"`
}

type CreditLine struct {
	Line
	Description *string `json:"description"`
}

// Row is one line of a reconciliation.
type Row struct {
	// Kind is matched, amount_mismatch, missing_office or missing_mine.
	Kind   string       `json:"kind"`
	Date   string       `json:"date"`
	Mine   *PaymentLine `json:"mine"`
	Office *CreditLine  `json:"office"`
	// Difference is mine - office, with a missing side counting as zero.
	Difference int64 `json:"difference"`
}

type Suggestion struct {
	CreditID      string  `json:"creditId"`
	TransactionID string  `json:"transactionId"`
	AccountID     string  `json:"accountId"`
	BookingDate   string  `json:"bookingDate"`
	Amount        int64   `json:"amount"`
	Label         *string `json:"label"`
}

type Counts struct {
	Matched        int `json:"matched"`
	AmountMismatch int `json:"amount_mismatch"`
	MissingOffice  int `json:"missing_office"`
	MissingMine    int `json:"missing_mine"`
}

func (c Counts) unmatched() int { return c.AmountMismatch + c.MissingOffice + c.MissingMine }

type Reconciliation struct {
	Year    YearView `json:"year"`
	Rows    []Row    `json:"rows"`
	Balance Balance  `json:"balance"`
	Counts  Counts   `json:"counts"`
	// Reconciled: both sides have lines and every one is matched exactly.
	Reconciled bool `json:"reconciled"`
	// OtherCurrencyLines are tagged payments in another currency than the year's; they are not counted.
	OtherCurrencyLines int          `json:"otherCurrencyLines"`
	Suggestions        []Suggestion `json:"suggestions"`
}

type YearSummary struct {
	Year          int64   `json:"year"`
	Authority     *string `json:"authority"`
	Currency      string  `json:"currency"`
	Balance       Balance `json:"balance"`
	Discrepancies int     `json:"discrepancies"`
	Reconciled    bool    `json:"reconciled"`
	HasStatement  bool    `json:"hasStatement"`
}

const (
	// Wider than the matching tolerance: a hint, not a decision.
	suggestionWindowDays  = 30
	maxSuggestionsPerLine = 5
)

func yearRow(ctx context.Context, userID string, year int64) (*model.TaxYear, error) {
	return db.First[model.TaxYear](ctx, "SELECT "+db.Cols[model.TaxYear]("")+" FROM tax_years WHERE user_id = ? AND year = ? LIMIT 1", userID, year)
}

// inferCurrency takes the currency of the year's tagged payments or bills, when
// there is no row to say; nil without either.
func inferCurrency(ctx context.Context, userID string, year int64) (*string, error) {
	currency, err := db.First[string](ctx, "SELECT currency FROM transactions WHERE user_id = ? AND tax_year = ? ORDER BY booking_date LIMIT 1", userID, year)
	if err != nil || currency != nil {
		return currency, err
	}
	return db.First[string](ctx, "SELECT currency FROM bills WHERE user_id = ? AND tax_year = ? ORDER BY created_at LIMIT 1", userID, year)
}

func yearView(ctx context.Context, userID string, year int64) (*YearView, error) {
	row, err := yearRow(ctx, userID, year)
	if err != nil {
		return nil, err
	}
	if row != nil {
		return &YearView{&row.ID, row.Year, row.Authority, row.Currency, row.AssessedTotal, row.Notes}, nil
	}
	currency, err := inferCurrency(ctx, userID, year)
	if err != nil || currency == nil {
		return nil, err
	}
	return &YearView{Year: year, Currency: *currency}, nil
}

func GetTaxYear(ctx context.Context, userID string, year int64) (*YearView, error) {
	view, err := yearView(ctx, userID, year)
	if err == nil && view == nil {
		err = errs.NotFound("Tax year")
	}
	return view, err
}

func yearFields(authority *string, currency string, assessedTotal *int64, notes *string) audit.Snapshot {
	return audit.Snapshot{"authority": authority, "currency": currency, "assessedTotal": assessedTotal, "notes": notes}
}

func creditFields(bookingDate string, amount int64, ref, description *string) audit.Snapshot {
	return audit.Snapshot{"bookingDate": bookingDate, "amount": amount, "reference": ref, "description": description}
}

func yearSummaryText(year int64) *string {
	s := "Tax year " + strconv.FormatInt(year, 10)
	return &s
}

func UpsertTaxYear(ctx context.Context, userID string, in YearInput) (*YearView, error) {
	err := db.Tx(ctx, func(ctx context.Context) error {
		previous, err := yearRow(ctx, userID, in.Year)
		if err != nil {
			return err
		}
		// One statement: the unique index on (user, year) decides insert or update.
		_, err = db.InsertOn(ctx, "tax_years", db.Values{
			"user_id": userID, "year": in.Year, "authority": in.Authority, "currency": in.Currency,
			"assessed_total": in.AssessedTotal, "notes": in.Notes, "created_at": clock.Now(), "updated_at": clock.Now(),
		}, `ON CONFLICT (user_id, year) DO UPDATE SET authority = excluded.authority, currency = excluded.currency,
			assessed_total = excluded.assessed_total, notes = excluded.notes, updated_at = excluded.updated_at`)
		if err != nil {
			return err
		}
		row, err := yearRow(ctx, userID, in.Year)
		if err != nil {
			return err
		}
		after := yearFields(in.Authority, in.Currency, in.AssessedTotal, in.Notes)
		entry := audit.Entry{UserID: userID, EntityID: row.ID, Summary: yearSummaryText(in.Year)}
		if previous == nil {
			after["year"] = in.Year
			entry.Action, entry.After = "tax_year.create", after
			_, err = audit.Record(ctx, entry)
			return err
		}
		entry.Action = "tax_year.update"
		return audit.RecordUpdate(ctx, entry,
			yearFields(previous.Authority, previous.Currency, previous.AssessedTotal, previous.Notes), after, "currency")
	})
	if err != nil {
		return nil, err
	}
	return GetTaxYear(ctx, userID, in.Year)
}

// DeleteTaxYear removes the year's details and the office statement; tagged
// payments stay tagged.
func DeleteTaxYear(ctx context.Context, userID string, year int64) error {
	row, err := yearRow(ctx, userID, year)
	if err != nil {
		return err
	}
	if row == nil {
		return errs.NotFound("Tax year")
	}
	return db.Tx(ctx, func(ctx context.Context) error {
		credits, err := db.Value[int64](ctx, "SELECT count(*) FROM tax_credits WHERE user_id = ? AND tax_year_id = ?", userID, row.ID)
		if err != nil {
			return err
		}
		if _, err := db.Delete(ctx, "tax_years", "user_id = ? AND id = ?", userID, row.ID); err != nil {
			return err
		}
		before := yearFields(row.Authority, row.Currency, row.AssessedTotal, row.Notes)
		before["year"], before["statementLines"] = year, credits
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "tax_year.delete", EntityID: row.ID, Summary: yearSummaryText(year), Before: before})
		return err
	})
}

func ensureYearRow(ctx context.Context, userID string, year int64) (*model.TaxYear, error) {
	existing, err := yearRow(ctx, userID, year)
	if err != nil || existing != nil {
		return existing, err
	}
	currency, err := inferCurrency(ctx, userID, year)
	if err != nil {
		return nil, err
	}
	if currency == nil {
		return nil, errs.NotFound("Tax year")
	}
	// A concurrent insert for the same year wins; either way the row is read back.
	if _, err := db.InsertOn(ctx, "tax_years", db.Values{"user_id": userID, "year": year, "currency": *currency},
		"ON CONFLICT (user_id, year) DO NOTHING"); err != nil {
		return nil, err
	}
	return yearRow(ctx, userID, year)
}

func toCredit(c model.TaxCredit) CreditLine {
	return CreditLine{Line{c.ID, c.BookingDate, c.Amount, c.Reference}, c.Description}
}

func AddTaxCredit(ctx context.Context, userID string, year int64, in CreditInput) (*CreditLine, error) {
	row, err := ensureYearRow(ctx, userID, year)
	if err != nil {
		return nil, err
	}
	var out CreditLine
	err = db.Tx(ctx, func(ctx context.Context) error {
		created, err := db.InsertRow[model.TaxCredit](ctx, "tax_credits", db.Values{
			"user_id": userID, "tax_year_id": row.ID, "booking_date": in.BookingDate, "amount": in.Amount,
			"reference": in.Reference, "description": in.Description,
		})
		if err != nil {
			return err
		}
		out = toCredit(*created)
		after := creditFields(created.BookingDate, created.Amount, created.Reference, created.Description)
		after["year"], after["currency"] = year, row.Currency
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "tax_credit.create", EntityID: created.ID, Summary: yearSummaryText(year), After: after})
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

type storedCredit struct {
	Year        int64   `db:"year"`
	BookingDate string  `db:"booking_date"`
	Amount      int64   `db:"amount"`
	Reference   *string `db:"reference"`
	Description *string `db:"description"`
	Currency    string  `db:"currency"`
}

func findCredit(ctx context.Context, userID, creditID string) (*storedCredit, error) {
	return db.First[storedCredit](ctx, `SELECT y.year, c.booking_date, c.amount, c.reference, c.description, y.currency
		FROM tax_credits c JOIN tax_years y ON y.id = c.tax_year_id WHERE c.user_id = ? AND c.id = ? LIMIT 1`, userID, creditID)
}

func (c storedCredit) fields() audit.Snapshot {
	s := creditFields(c.BookingDate, c.Amount, c.Reference, c.Description)
	s["currency"] = c.Currency
	return s
}

// UpdateTaxCredit changes a statement line of year; a line of another year is not found.
func UpdateTaxCredit(ctx context.Context, userID string, year int64, creditID string, in CreditInput) (*CreditLine, error) {
	var out CreditLine
	err := db.Tx(ctx, func(ctx context.Context) error {
		previous, err := findCredit(ctx, userID, creditID)
		if err != nil {
			return err
		}
		if previous == nil || previous.Year != year {
			return errs.NotFound("Statement line")
		}
		updated, err := db.UpdateRows[model.TaxCredit](ctx, "tax_credits", db.Values{
			"booking_date": in.BookingDate, "amount": in.Amount, "reference": in.Reference, "description": in.Description,
		}, "user_id = ? AND id = ?", userID, creditID)
		if err != nil {
			return err
		}
		if len(updated) == 0 {
			return errs.NotFound("Statement line")
		}
		out = toCredit(updated[0])
		after := creditFields(in.BookingDate, in.Amount, in.Reference, in.Description)
		after["currency"] = previous.Currency
		return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "tax_credit.update", EntityID: creditID, Summary: yearSummaryText(year)},
			previous.fields(), after, "currency")
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteTaxCredit removes a statement line and returns its year.
func DeleteTaxCredit(ctx context.Context, userID, creditID string) (int64, error) {
	var year int64
	err := db.Tx(ctx, func(ctx context.Context) error {
		credit, err := findCredit(ctx, userID, creditID)
		if err != nil {
			return err
		}
		if credit == nil {
			return errs.NotFound("Statement line")
		}
		year = credit.Year
		if _, err := db.Delete(ctx, "tax_credits", "user_id = ? AND id = ?", userID, creditID); err != nil {
			return err
		}
		before := credit.fields()
		before["year"] = credit.Year
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "tax_credit.delete", EntityID: creditID, Summary: yearSummaryText(year), Before: before})
		return err
	})
	return year, err
}

// SetTransactionTaxYear marks a transaction as a tax payment for year, or clears the mark with nil.
func SetTransactionTaxYear(ctx context.Context, userID, transactionID string, year *int64) error {
	return transfers.UpdateUnlessMirror(ctx, userID, transactionID, db.Values{"tax_year": year}, "tagged as a tax payment")
}

func creditLines(ctx context.Context, userID string, yearID *string) ([]CreditLine, error) {
	out := []CreditLine{}
	if yearID == nil {
		return out, nil
	}
	rows, err := db.All[model.TaxCredit](ctx, "SELECT "+db.Cols[model.TaxCredit]("")+
		" FROM tax_credits WHERE user_id = ? AND tax_year_id = ? ORDER BY booking_date, seq, id", userID, *yearID)
	for _, r := range rows {
		out = append(out, toCredit(r))
	}
	return out, err
}

// PaymentLines is everything that counts as paid by you for the year, oldest
// first. A transaction tagged with the year counts in full (its outflow).
// Otherwise payments allocated to bills tagged with the year count by their
// allocated amount. A transaction counts once; a tag on the transaction wins
// over bills, and a transaction tagged with another year is never counted here.
func PaymentLines(ctx context.Context, userID string, year int64) ([]PaymentLine, error) {
	lines := map[string]*PaymentLine{}
	tagged, err := db.All[model.Transaction](ctx, "SELECT "+db.Cols[model.Transaction]("")+
		" FROM transactions WHERE user_id = ? AND tax_year = ?", userID, year)
	if err != nil {
		return nil, err
	}
	for _, t := range tagged {
		lines[t.ID] = &PaymentLine{
			Line:          Line{t.ID, t.BookingDate, -t.Amount, t.Reference},
			TransactionID: t.ID, AccountID: t.AccountID, Currency: t.Currency, Label: t.CounterpartyName,
			Via: "tagged", BillIDs: []string{},
		}
	}

	type allocation struct {
		Allocation       int64   `db:"allocation"`
		BillID           string  `db:"bill_id"`
		Kind             string  `db:"kind"`
		Creditor         *string `db:"creditor_name"`
		ID               string  `db:"id"`
		AccountID        string  `db:"account_id"`
		Currency         string  `db:"currency"`
		BookingDate      string  `db:"booking_date"`
		Reference        *string `db:"reference"`
		CounterpartyName *string `db:"counterparty_name"`
	}
	allocated, err := db.All[allocation](ctx, `SELECT ba.amount AS allocation, b.id AS bill_id, b.kind, b.creditor_name,
		t.id, t.account_id, t.currency, t.booking_date, t.reference, t.counterparty_name
		FROM bill_allocations ba JOIN bills b ON b.id = ba.bill_id JOIN transactions t ON t.id = ba.transaction_id
		WHERE ba.user_id = ? AND b.user_id = ? AND t.user_id = ? AND b.tax_year = ? AND t.tax_year IS NULL`,
		userID, userID, userID, year)
	if err != nil {
		return nil, err
	}
	for _, a := range allocated {
		signed := a.Allocation
		if a.Kind == "credit_note" {
			signed = -signed
		}
		if existing := lines[a.ID]; existing != nil {
			existing.Amount += signed
			existing.BillIDs = append(existing.BillIDs, a.BillID)
			continue
		}
		label := a.Creditor
		if label == nil {
			label = a.CounterpartyName
		}
		lines[a.ID] = &PaymentLine{
			Line:          Line{a.ID, a.BookingDate, signed, a.Reference},
			TransactionID: a.ID, AccountID: a.AccountID, Currency: a.Currency, Label: label,
			Via: "bill", BillIDs: []string{a.BillID},
		}
	}

	out := []PaymentLine{}
	for _, l := range lines {
		out = append(out, *l)
	}
	slices.SortFunc(out, func(a, b PaymentLine) int {
		return cmp.Or(js.Compare(a.Date, b.Date), js.Compare(a.ID, b.ID))
	})
	return out, nil
}

func suggestionsFor(ctx context.Context, userID string, officeOnly []CreditLine, counted map[string]bool, currency string) ([]Suggestion, error) {
	out := []Suggestion{}
	for _, credit := range officeOnly {
		rows, err := db.All[model.Transaction](ctx, "SELECT "+db.Cols[model.Transaction]("")+` FROM transactions
			WHERE user_id = ? AND source <> 'mirror' AND tax_year IS NULL AND currency = ? AND amount = ? AND booking_date BETWEEN ? AND ?`,
			userID, currency, -credit.Amount,
			dates.AddDays(credit.Date, -suggestionWindowDays), dates.AddDays(credit.Date, suggestionWindowDays))
		if err != nil {
			return nil, err
		}
		rows = slices.DeleteFunc(rows, func(t model.Transaction) bool { return counted[t.ID] })
		slices.SortFunc(rows, func(a, b model.Transaction) int {
			return cmp.Or(DayDistance(a.BookingDate, credit.Date)-DayDistance(b.BookingDate, credit.Date), js.Compare(a.ID, b.ID))
		})
		for _, t := range rows[:min(len(rows), maxSuggestionsPerLine)] {
			out = append(out, Suggestion{credit.ID, t.ID, t.AccountID, t.BookingDate, t.Amount, t.CounterpartyName})
		}
	}
	return out, nil
}

var kindOrder = map[string]int{"amount_mismatch": 0, "missing_office": 1, "missing_mine": 2, "matched": 3}

// ReconcileYear reconciles one tax year; nil when the year has neither details
// nor tagged payments.
func ReconcileYear(ctx context.Context, userID string, year int64, opts MatchOptions) (*Reconciliation, error) {
	// The payments, credits and suggestions come from several reads that must
	// describe one state of the books.
	return db.ReadSnapshotValue(ctx, func(ctx context.Context) (*Reconciliation, error) {
		view, err := yearView(ctx, userID, year)
		if err != nil || view == nil {
			return nil, err
		}
		all, err := PaymentLines(ctx, userID, year)
		if err != nil {
			return nil, err
		}
		mine := []PaymentLine{}
		counted := map[string]bool{}
		for _, l := range all {
			counted[l.TransactionID] = true
			if l.Currency == view.Currency {
				mine = append(mine, l)
			}
		}
		office, err := creditLines(ctx, userID, view.ID)
		if err != nil {
			return nil, err
		}
		matching := MatchLines(mine, office, opts)

		rows := []Row{}
		for _, p := range matching.Pairs {
			rows = append(rows, Row{p.Status, min(p.Mine.Date, p.Office.Date), &p.Mine, &p.Office, p.Difference})
		}
		for _, m := range matching.MineOnly {
			rows = append(rows, Row{"missing_office", m.Date, &m, nil, m.Amount})
		}
		for _, o := range matching.OfficeOnly {
			rows = append(rows, Row{"missing_mine", o.Date, nil, &o, -o.Amount})
		}
		slices.SortStableFunc(rows, func(a, b Row) int {
			return cmp.Or(js.Compare(a.Date, b.Date), kindOrder[a.Kind]-kindOrder[b.Kind])
		})

		var counts Counts
		for _, r := range rows {
			switch r.Kind {
			case "matched":
				counts.Matched++
			case "amount_mismatch":
				counts.AmountMismatch++
			case "missing_office":
				counts.MissingOffice++
			case "missing_mine":
				counts.MissingMine++
			}
		}
		suggestions, err := suggestionsFor(ctx, userID, matching.OfficeOnly, counted, view.Currency)
		if err != nil {
			return nil, err
		}
		return &Reconciliation{
			Year: *view, Rows: rows, Balance: ComputeBalance(mine, office, view.AssessedTotal), Counts: counts,
			Reconciled:         len(rows) > 0 && counts.unmatched() == 0,
			OtherCurrencyLines: len(all) - len(mine),
			Suggestions:        suggestions,
		}, nil
	})
}

// ListTaxYears is every year with a details row or tagged payments or bills, newest first.
func ListTaxYears(ctx context.Context, userID string) ([]YearSummary, error) {
	return db.ReadSnapshotValue(ctx, func(ctx context.Context) ([]YearSummary, error) {
		years, err := db.All[int64](ctx, `SELECT year FROM tax_years WHERE user_id = ?
			UNION SELECT tax_year FROM transactions WHERE user_id = ? AND tax_year IS NOT NULL
			UNION SELECT tax_year FROM bills WHERE user_id = ? AND tax_year IS NOT NULL`, userID, userID, userID)
		if err != nil {
			return nil, err
		}
		slices.Sort(years)
		slices.Reverse(years)
		out := []YearSummary{}
		for _, year := range years {
			rec, err := ReconcileYear(ctx, userID, year, MatchOptions{})
			if err != nil {
				return nil, err
			}
			if rec == nil {
				continue
			}
			s := YearSummary{
				Year: year, Authority: rec.Year.Authority, Currency: rec.Year.Currency, Balance: rec.Balance,
				Reconciled: rec.Reconciled, HasStatement: rec.Balance.Basis == "statement",
			}
			// Without a statement every payment is "missing", which is no difference.
			if s.HasStatement {
				s.Discrepancies = rec.Counts.unmatched()
			}
			out = append(out, s)
		}
		return out, nil
	})
}
