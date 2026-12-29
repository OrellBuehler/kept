package recurring

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
)

type View struct {
	ID               string  `json:"id"`
	Status           string  `json:"status"`
	Name             string  `json:"name"`
	CounterpartyIBAN *string `json:"counterpartyIban"`
	Cadence          string  `json:"cadence"`
	Currency         string  `json:"currency"`
	// Amount is the typical amount per occurrence, negative for payments.
	Amount int64 `json:"amount"`
	// AnnualCost and MonthlyCost (annual / 12, rounded) are signed like Amount.
	AnnualCost   int64  `json:"annualCost"`
	MonthlyCost  int64  `json:"monthlyCost"`
	FirstDate    string `json:"firstDate"`
	LastDate     string `json:"lastDate"`
	LastAmount   int64  `json:"lastAmount"`
	Occurrences  int64  `json:"occurrences"`
	NextExpected string `json:"nextExpected"`
	// Overdue: the next payment is more than a week late.
	Overdue bool `json:"overdue"`
	// AccountClosed: the latest payment is on an archived account, so the series
	// is not overdue, not in the totals and not projected.
	AccountClosed bool         `json:"accountClosed"`
	PriceChange   *PriceChange `json:"priceChange"`
	// CancelBy is the last day to cancel, as the user entered it; CancelInDays is
	// negative once it has passed.
	CancelBy     *string `json:"cancelBy"`
	CancelInDays *int    `json:"cancelInDays"`
}

type Totals struct {
	Currency string `json:"currency"`
	// The confirmed payments and income, both as positive numbers.
	OutflowMonthly int64 `json:"outflowMonthly"`
	OutflowAnnual  int64 `json:"outflowAnnual"`
	InflowMonthly  int64 `json:"inflowMonthly"`
	InflowAnnual   int64 `json:"inflowAnnual"`
}

type ProjectedOccurrence struct {
	SeriesID string `json:"seriesId"`
	Name     string `json:"name"`
	Date     string `json:"date"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	Cadence  string `json:"cadence"`
	// The series' last payment, and the IBAN it went to or came from.
	LastDate         string  `json:"lastDate"`
	CounterpartyIBAN *string `json:"counterpartyIban"`
	// Latest is the booked transaction of the last payment; nil when it is gone.
	Latest *LatestPayment `json:"latest"`
}

type LatestPayment struct {
	TransactionID    string  `db:"transaction_id" json:"transactionId"`
	AccountID        string  `db:"account_id" json:"accountId"`
	BookingDate      string  `db:"booking_date" json:"bookingDate"`
	Amount           int64   `db:"amount" json:"amount"`
	Currency         string  `db:"currency" json:"currency"`
	CounterpartyName *string `db:"counterparty_name" json:"counterpartyName"`
	CounterpartyIBAN *string `db:"counterparty_iban" json:"counterpartyIban"`
	Description      *string `db:"description" json:"description"`
	Reference        *string `db:"reference" json:"reference"`
	// Archived: that account is archived.
	Archived bool `db:"archived" json:"archived"`
}

const overdueGraceDays = 7

func toView(r model.RecurringSeries, today string, closed bool) View {
	next := OccurrenceAfter(r.LastDate, r.Cadence, 1)
	var cancelIn *int
	if r.CancelBy != nil {
		cancelIn = new(dates.Between(today, *r.CancelBy))
	}
	return View{
		ID: r.ID, Status: r.Status, Name: r.Name, CounterpartyIBAN: r.CounterpartyIBAN, Cadence: r.Cadence, Currency: r.Currency,
		Amount: r.Amount, AnnualCost: AnnualCost(r.Amount, r.Cadence), MonthlyCost: MonthlyCost(r.Amount, r.Cadence),
		FirstDate: r.FirstDate, LastDate: r.LastDate, LastAmount: r.LastAmount, Occurrences: r.Occurrences, NextExpected: next,
		Overdue: !closed && dates.AddDays(next, overdueGraceDays) < today, AccountClosed: closed,
		PriceChange: PriceChangeOf(r.LastAmount, r.PreviousAmount), CancelBy: r.CancelBy, CancelInDays: cancelIn,
	}
}

const maxSyncAttempts = 3

// detectedOver holds, per user, the transaction rows detection last ran over.
var detectedOver sync.Map

// detect is replaced by tests that change the rows while detection runs.
var detect = DetectSeries

func loadTransactions(ctx context.Context, userID string) ([]DetectInput, error) {
	return db.All[DetectInput](ctx, "SELECT "+db.Cols[DetectInput]("")+" FROM transactions WHERE user_id = ? AND source <> 'mirror'", userID)
}

// sourceFingerprint is a cheap summary of the rows detection reads. It changes
// when a transaction is added (count, newest seq), removed (count) or edited
// (newest updated_at). Replacing one row by another that carries the same
// timestamp still moves the newest seq. No sum is used: it can cancel out, and
// the three aggregates are the same on every database backend.
func sourceFingerprint(ctx context.Context, userID string) (string, error) {
	type summary struct {
		N       int64       `db:"n"`
		Updated *db.Instant `db:"updated"`
		Seq     int64       `db:"seq"`
	}
	row, err := db.Value[summary](ctx, `SELECT count(*) AS n, max(updated_at) AS updated, coalesce(max(seq), 0) AS seq
		FROM transactions WHERE user_id = ? AND source <> 'mirror'`, userID)
	if err != nil {
		return "", err
	}
	updated := int64(0)
	if row.Updated != nil {
		updated = row.Updated.Ms()
	}
	return fmt.Sprintf("%d:%d:%d", row.N, updated, row.Seq), nil
}

// SyncRecurring re-runs detection over the user's transactions and stores the
// result. New series start as "suggested"; the status of known ones and any
// hand-edited name, cadence or amount are kept, only their statistics are
// refreshed. Suggestions that no longer hold are removed.
//
// Detection is CPU-heavy, so it runs outside the transaction (the database stays
// available meanwhile). The transaction is short: it re-reads the stored series
// and the fingerprint of the source rows, and applies the diff only if the
// source did not change since detection ran; otherwise it detects again. That
// keeps two overlapping runs from both inserting a series or overwriting newer
// statistics with older ones. After the last attempt the detection is redone
// inside the transaction instead, over the rows that transaction sees, so a
// stale result is never applied.
func SyncRecurring(ctx context.Context, userID string) error {
	for attempt := 1; ; attempt++ {
		fingerprint, err := sourceFingerprint(ctx, userID)
		if err != nil {
			return err
		}
		rows, err := loadTransactions(ctx, userID)
		if err != nil {
			return err
		}
		detected := detect(rows)
		// Two overlapping syncs of one user must not both insert the same
		// series; under PostgreSQL only this lock keeps them apart.
		applied, err := db.TxValue(ctx, locks.Recurring(userID), func(ctx context.Context) (bool, error) {
			now, err := sourceFingerprint(ctx, userID)
			if err != nil {
				return false, err
			}
			if now == fingerprint {
				return true, applyDetected(ctx, userID, detected)
			}
			if attempt < maxSyncAttempts {
				return false, nil
			}
			// Writers kept changing the rows. The transaction now holds the
			// database, so what it reads is what it applies; detection is the
			// only work done under the lock, and it needs no further queries.
			fresh, err := loadTransactions(ctx, userID)
			if err != nil {
				return false, err
			}
			return true, applyDetected(ctx, userID, detect(fresh))
		})
		if err != nil {
			return err
		}
		if applied {
			detectedOver.Store(userID, fingerprint)
			return nil
		}
	}
}

// Detection over unchanged rows finds what it found before, so readers skip it.
func syncIfChanged(ctx context.Context, userID string) error {
	fingerprint, err := sourceFingerprint(ctx, userID)
	if err != nil {
		return err
	}
	if over, ok := detectedOver.Load(userID); ok && over == fingerprint {
		return nil
	}
	return SyncRecurring(ctx, userID)
}

func seriesRows(ctx context.Context, where string, args ...any) ([]model.RecurringSeries, error) {
	return db.All[model.RecurringSeries](ctx, "SELECT "+db.Cols[model.RecurringSeries]("")+" FROM recurring_series WHERE "+where, args...)
}

func applyDetected(ctx context.Context, userID string, detected []DetectedSeries) error {
	rows, err := seriesRows(ctx, "user_id = ?", userID)
	if err != nil {
		return err
	}
	existing := map[string]model.RecurringSeries{}
	for _, r := range rows {
		existing[r.Key] = r
	}
	for _, d := range detected {
		values := db.Values{
			"counterparty_iban": d.CounterpartyIBAN, "first_date": d.FirstDate, "last_date": d.LastDate,
			"last_amount": d.LastAmount, "previous_amount": d.PreviousAmount, "occurrences": d.Occurrences,
		}
		row, known := existing[d.Key]
		delete(existing, d.Key)
		if !known || !row.Edited {
			values["name"], values["cadence"], values["amount"] = d.Name, d.Cadence, d.Amount
		}
		if !known {
			values["user_id"], values["key"], values["currency"] = userID, d.Key, d.Currency
			_, err = db.Insert(ctx, "recurring_series", values)
		} else {
			_, err = db.Update(ctx, "recurring_series", values, "user_id = ? AND id = ?", userID, row.ID)
		}
		if err != nil {
			return err
		}
	}
	var stale []string
	today := clock.Today()
	for _, r := range rows {
		if _, left := existing[r.Key]; left && r.Status == Suggested && !r.Edited && (r.CancelBy == nil || *r.CancelBy < today) {
			stale = append(stale, r.ID)
		}
	}
	if len(stale) > 0 {
		// The date is asked for again: it may have been entered since the rows were read.
		_, err = db.Delete(ctx, "recurring_series", "user_id = ? AND id IN (?) AND (cancel_by IS NULL OR cancel_by < ?)", userID, stale, today)
	}
	return err
}

// latestPayments is the latest payment of each series, by series id; a series
// whose payment is on an archived account only is closed. Read from
// the payments each time, so restoring an account, or paying the same payee from
// another one, brings a series back. Of several alike, one on an account in use wins.
func latestPayments(ctx context.Context, userID string, rows []model.RecurringSeries) (map[string]*LatestPayment, error) {
	out := map[string]*LatestPayment{}
	if len(rows) == 0 {
		return out, nil
	}
	seen := map[string]bool{}
	var last []string
	for _, r := range rows {
		if !seen[r.LastDate] {
			seen[r.LastDate] = true
			last = append(last, r.LastDate)
		}
	}
	payments, err := db.All[LatestPayment](ctx, `SELECT t.id AS transaction_id, t.account_id, t.booking_date, t.amount, t.currency,
		t.counterparty_name, t.counterparty_iban, t.description, t.reference, a.archived
		FROM transactions t JOIN accounts a ON a.id = t.account_id
		WHERE t.user_id = ? AND t.source <> 'mirror' AND t.booking_date IN (?) ORDER BY t.id`, userID, last)
	if err != nil {
		return nil, err
	}
	found := map[string]*LatestPayment{}
	for _, p := range payments {
		series := SeriesKey(DetectInput{Amount: p.Amount, Currency: p.Currency, CounterpartyName: p.CounterpartyName,
			CounterpartyIBAN: p.CounterpartyIBAN, Description: p.Description})
		if series == nil {
			continue
		}
		key := fmt.Sprintf("%s|%s|%d", *series, p.BookingDate, p.Amount)
		if taken := found[key]; taken == nil || taken.Archived && !p.Archived {
			found[key] = &p
		}
	}
	for _, r := range rows {
		if p := found[fmt.Sprintf("%s|%s|%d", r.Key, r.LastDate, r.LastAmount)]; p != nil {
			out[r.ID] = p
		}
	}
	return out, nil
}

func closed(p *LatestPayment) bool { return p != nil && p.Archived }

// ListRecurring is the stored series by next expected date, those on archived
// accounts last. It does not run detection. An empty today means today.
func ListRecurring(ctx context.Context, userID, today string) ([]View, error) {
	if today == "" {
		today = clock.Today()
	}
	rows, err := seriesRows(ctx, "user_id = ?", userID)
	if err != nil {
		return nil, err
	}
	latest, err := latestPayments(ctx, userID, rows)
	if err != nil {
		return nil, err
	}
	out := make([]View, len(rows))
	for i, r := range rows {
		out[i] = toView(r, today, closed(latest[r.ID]))
	}
	rank := func(v View) int {
		if v.AccountClosed {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(out, func(a, b View) int {
		return cmp.Or(rank(a)-rank(b), js.Compare(a.NextExpected, b.NextExpected), js.Compare(a.Name, b.Name), js.Compare(a.ID, b.ID))
	})
	return out, nil
}

// RecurringTotals are the monthly and annual totals of confirmed series, one
// entry per currency (no conversion).
func RecurringTotals(series []View) []Totals {
	by := map[string]*Totals{}
	for _, s := range series {
		if s.Status != Confirmed || s.AccountClosed {
			continue
		}
		t := by[s.Currency]
		if t == nil {
			t = &Totals{Currency: s.Currency}
			by[s.Currency] = t
		}
		if s.Amount < 0 {
			t.OutflowMonthly -= s.MonthlyCost
			t.OutflowAnnual -= s.AnnualCost
		} else {
			t.InflowMonthly += s.MonthlyCost
			t.InflowAnnual += s.AnnualCost
		}
	}
	out := []Totals{}
	for _, t := range by {
		out = append(out, *t)
	}
	slices.SortFunc(out, func(a, b Totals) int { return js.Compare(a.Currency, b.Currency) })
	return out
}

func getSeries(ctx context.Context, userID, id string) (model.RecurringSeries, error) {
	rows, err := seriesRows(ctx, "user_id = ? AND id = ? LIMIT 1", userID, id)
	if err == nil && len(rows) == 0 {
		err = errs.NotFound("Recurring payment")
	}
	if err != nil {
		return model.RecurringSeries{}, err
	}
	return rows[0], nil
}

func setStatus(ctx context.Context, userID, id, status string) error {
	return db.Tx(ctx, func(ctx context.Context) error {
		row, err := getSeries(ctx, userID, id)
		if err != nil {
			return err
		}
		if _, err := db.Update(ctx, "recurring_series", db.Values{"status": status}, "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "recurring_series.update", EntityID: id, Summary: &row.Name},
			audit.Snapshot{"status": row.Status}, audit.Snapshot{"status": status})
	})
}

func ConfirmSeries(ctx context.Context, userID, id string) error {
	return setStatus(ctx, userID, id, Confirmed)
}

// DismissSeries keeps the series stored, so detection never suggests it again.
func DismissSeries(ctx context.Context, userID, id string) error {
	return setStatus(ctx, userID, id, Dismissed)
}

// RestoreSeries moves a dismissed or confirmed series back to "suggested".
func RestoreSeries(ctx context.Context, userID, id string) error {
	return setStatus(ctx, userID, id, Suggested)
}

// EditSeries reads the series in the transaction that edits it, so the sign and
// currency used are current.
func EditSeries(ctx context.Context, userID, id string, in SeriesEditInput) error {
	return db.Tx(ctx, func(ctx context.Context) error {
		row, err := getSeries(ctx, userID, id)
		if err != nil {
			return err
		}
		amount, problem := ParseEditedAmount(in.Amount, row.Currency)
		if problem != "" {
			return errs.ForField(errs.Invalid, problem, "amount")
		}
		if row.Amount < 0 {
			amount = -amount
		}
		cancelBy := row.CancelBy
		if in.CancelBy.Set {
			cancelBy = in.CancelBy.Value
		}
		// A date that has passed since stays, so the other fields can still be edited.
		kept := row.CancelBy != nil && cancelBy != nil && *row.CancelBy == *cancelBy
		if cancelBy != nil && !kept && *cancelBy < clock.Today() {
			return errs.ForField(errs.Invalid, "Choose a date that has not passed.", "cancelBy")
		}
		// A date alone does not stop detection from following a new price.
		onlyDate := in.CancelBy.Set && in.Name == row.Name && in.Cadence == row.Cadence && amount == row.Amount
		if _, err := db.Update(ctx, "recurring_series", db.Values{
			"name": in.Name, "cadence": in.Cadence, "amount": amount, "cancel_by": cancelBy, "edited": row.Edited || !onlyDate,
		}, "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "recurring_series.update", EntityID: id, Summary: &in.Name},
			audit.Snapshot{"name": row.Name, "cadence": row.Cadence, "amount": row.Amount, "currency": row.Currency, "cancelBy": row.CancelBy},
			audit.Snapshot{"name": in.Name, "cadence": in.Cadence, "amount": amount, "currency": row.Currency, "cancelBy": cancelBy},
			"currency")
	})
}

// ProjectRecurring is the expected occurrences of the confirmed series with a
// date in [from, to], by date, then name. Detection is refreshed first when the
// transactions changed. Only occurrences after a series' last payment are
// returned, signed, in the series' currency. A series is projected until the
// user dismisses it, even when a payment is overdue, except while its latest
// payment is on an archived account.
func ProjectRecurring(ctx context.Context, userID, from, to string) ([]ProjectedOccurrence, error) {
	if !form.IsDate(from) || !form.IsDate(to) {
		return nil, errs.New(errs.Invalid, "Enter dates as YYYY-MM-DD.")
	}
	out := []ProjectedOccurrence{}
	if from > to {
		return out, nil
	}
	if err := syncIfChanged(ctx, userID); err != nil {
		return nil, err
	}
	rows, err := seriesRows(ctx, "user_id = ? AND status = ?", userID, Confirmed)
	if err != nil {
		return nil, err
	}
	latest, err := latestPayments(ctx, userID, rows)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		payment := latest[r.ID]
		if closed(payment) {
			continue
		}
		for _, date := range ExpectedDates(r.LastDate, r.Cadence, from, to) {
			out = append(out, ProjectedOccurrence{
				SeriesID: r.ID, Name: r.Name, Date: date, Amount: r.Amount, Currency: r.Currency, Cadence: r.Cadence,
				LastDate: r.LastDate, CounterpartyIBAN: r.CounterpartyIBAN, Latest: payment,
			})
		}
	}
	slices.SortStableFunc(out, func(a, b ProjectedOccurrence) int {
		return cmp.Or(js.Compare(a.Date, b.Date), js.Compare(a.Name, b.Name), js.Compare(a.SeriesID, b.SeriesID))
	})
	return out, nil
}
