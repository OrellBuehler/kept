package bills

import (
	"context"
	"log"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/visibility"
)

const MaxSuggestionTransactions = 5000

// A bill with only a due date accepts payments from due - defaultTermDays - daysBeforeIssue on.
var windowLeadDays = DefaultMatchOptions.DefaultTermDays + DefaultMatchOptions.DaysBeforeIssue

type SuggestedBill struct {
	ID            string  `json:"id"`
	Kind          string  `json:"kind"`
	CreditorName  *string `json:"creditorName"`
	InvoiceNumber *string `json:"invoiceNumber"`
	Amount        *int64  `json:"amount"`
	Currency      string  `json:"currency"`
	DueDate       *string `json:"dueDate"`
}

type SuggestionView struct {
	Suggestion
	// Why it is ambiguous, for the user to judge: how many other bills this
	// payment is suggested for, how many other payments are suggested for this
	// bill (dismissed pairs are not counted, pairs a restricted credential
	// cannot see are), and whether the reference matches but the payment went to
	// another account than the bill names. All empty on an ambiguous suggestion
	// means the pair it competed with was dismissed.
	OtherBills    int  `json:"otherBills"`
	OtherPayments int  `json:"otherPayments"`
	IBANMismatch  bool `json:"ibanMismatch"`
	// Auto: it may be confirmed without asking (exact reference, unambiguous).
	Auto        bool               `json:"auto"`
	Bill        SuggestedBill      `json:"bill"`
	Transaction TransactionDisplay `json:"transaction"`
}

type computed struct {
	suggestions []SuggestionView
	// truncated: the transaction window hit its row cap, so older payments were not considered.
	truncated bool
}

// isAuto: automatic confirmation needs an exact, unambiguous reference match that
// covers the bill's remaining amount exactly (or an open-amount bill). Partial
// payments stay suggestions, in case a creditor reuses a reference.
func isAuto(s Suggestion, remaining *int64) bool {
	return AutoConfirmable(s) && (remaining == nil || s.Amount == *remaining)
}

// matchState is what both a suggestion run and the check inside a write
// transaction start from.
type matchState struct {
	bills       []View
	matchBills  []MatchBill
	allocations []Allocation
	anyOpen     bool
	// since bounds the transaction window, "" for none.
	since     string
	remaining map[string]*int64
}

func loadMatchState(ctx context.Context, userID string) (matchState, error) {
	var s matchState
	list, err := List(ctx, userID)
	if err != nil {
		return s, err
	}
	s.bills = slices.DeleteFunc(list, func(b View) bool { return b.Cancelled })
	for _, b := range s.bills {
		s.matchBills = append(s.matchBills, ToMatchBill(b))
	}
	if s.allocations, err = LoadAllocations(ctx, userID); err != nil {
		return s, err
	}
	byBill := map[string][]Allocation{}
	for _, a := range s.allocations {
		byBill[a.BillID] = append(byBill[a.BillID], a)
	}
	s.remaining = map[string]*int64{}
	// Only bills that can still take a payment or refund bound the transaction window.
	lower, unbounded := "", false
	for _, b := range s.matchBills {
		r := ComputeStatus(b, byBill[b.ID])
		s.remaining[b.ID] = r.Remaining
		wantsMore := r.Status == "open" || r.Status == "partially_paid" || r.Status == "credit_due" ||
			r.Status == "overpaid" && b.Kind == "invoice"
		if !wantsMore {
			continue
		}
		s.anyOpen = true
		anchor := b.IssueDate
		if anchor == nil {
			anchor = b.DueDate
		}
		if anchor == nil {
			unbounded = true
		} else if lower == "" || *anchor < lower {
			lower = *anchor
		}
	}
	if !unbounded && lower != "" {
		s.since = dates.AddDays(lower, -windowLeadDays)
	}
	return s, nil
}

func windowRows(ctx context.Context, userID, since string) ([]MatchTransaction, error) {
	// A mirror is the counter-side of a transfer between own accounts, never a payment.
	q := "SELECT " + db.Cols[MatchTransaction]("") + " FROM transactions WHERE user_id = ? AND source <> 'mirror'"
	args := []any{userID}
	if since != "" {
		q += " AND booking_date >= ?"
		args = append(args, since)
	}
	return db.All[MatchTransaction](ctx, q+" ORDER BY booking_date DESC, id DESC LIMIT ?", append(args, MaxSuggestionTransactions)...)
}

func dismissedPairs(ctx context.Context, userID string) (map[pair]bool, error) {
	rows, err := db.All[struct {
		BillID        string `db:"bill_id"`
		TransactionID string `db:"transaction_id"`
	}](ctx, "SELECT bill_id, transaction_id FROM match_dismissals WHERE user_id = ?", userID)
	out := map[pair]bool{}
	for _, d := range rows {
		out[pair{d.BillID, d.TransactionID}] = true
	}
	return out, err
}

func compute(ctx context.Context, userID, onlyBillID string) (computed, error) {
	out := computed{suggestions: []SuggestionView{}}
	state, err := loadMatchState(ctx, userID)
	if err != nil || !state.anyOpen {
		return out, err
	}
	rows, err := windowRows(ctx, userID, state.since)
	if err != nil {
		return out, err
	}
	out.truncated = len(rows) >= MaxSuggestionTransactions
	if out.truncated {
		log.Print("suggestion window truncated")
	}

	// Dismissed pairs take part in the engine run, so ambiguity they cause stays
	// visible (and blocks auto-confirmation); they are only hidden from the result.
	dismissed, err := dismissedPairs(ctx, userID)
	if err != nil {
		return out, err
	}
	var shown []Suggestion
	perBill, perPayment := map[string]int{}, map[string]int{}
	for _, s := range SuggestMatches(state.matchBills, rows, state.allocations) {
		if !dismissed[pair{s.BillID, s.TransactionID}] {
			shown = append(shown, s)
			perBill[s.BillID]++
			perPayment[s.TransactionID]++
		}
	}
	var found []Suggestion
	ids := jsonx.Set{}
	for _, s := range shown {
		if onlyBillID == "" || s.BillID == onlyBillID {
			found = append(found, s)
			ids.Add(s.TransactionID)
		}
	}
	if len(found) == 0 {
		return out, nil
	}

	billByID := map[string]View{}
	for _, b := range state.bills {
		billByID[b.ID] = b
	}
	display := map[string]TransactionDisplay{}
	for _, chunk := range db.Chunks(ids.Sorted(), 500) {
		list, err := db.All[TransactionDisplay](ctx, "SELECT "+transactionDisplayColumns+
			" FROM transactions t JOIN accounts a ON a.id = t.account_id WHERE t.user_id = ? AND t.id IN (?)", userID, chunk)
		if err != nil {
			return out, err
		}
		for _, t := range list {
			display[t.ID] = t
		}
	}
	for _, s := range found {
		bill := billByID[s.BillID]
		out.suggestions = append(out.suggestions, SuggestionView{
			Suggestion:    s,
			OtherBills:    perPayment[s.TransactionID] - 1,
			OtherPayments: perBill[s.BillID] - 1,
			// The engine demotes a reference match to "high" for exactly this reason.
			IBANMismatch: s.Rule == "reference" && s.Confidence == "high",
			Auto:         isAuto(s, state.remaining[s.BillID]),
			Bill: SuggestedBill{ID: bill.ID, Kind: bill.Kind, CreditorName: bill.CreditorName, InvoiceNumber: bill.InvoiceNumber,
				Amount: bill.Amount, Currency: bill.Currency, DueDate: bill.DueDate},
			Transaction: display[s.TransactionID],
		})
	}
	return out, nil
}

type SuggestionOptions struct {
	BillID     string                 `json:"billId"`
	Visibility *visibility.Visibility `json:"visibility"`
}

// GetSuggestions is the suggested bill/payment pairs, without the ones the user
// dismissed. Nothing is written.
func GetSuggestions(ctx context.Context, userID string, options SuggestionOptions) ([]SuggestionView, error) {
	c, err := compute(ctx, userID, options.BillID)
	if err != nil {
		return nil, err
	}
	return onlyVisible(ctx, userID, options.Visibility, c.suggestions)
}

// onlyVisible is the suggestions whose payment a restricted credential may see.
// The pairs are still computed over all payments (a hidden payment can make a
// visible one ambiguous); only what is shown or acted on is narrowed.
func onlyVisible(ctx context.Context, userID string, v *visibility.Visibility, suggestions []SuggestionView) ([]SuggestionView, error) {
	if !v.Restricted() {
		return suggestions, nil
	}
	ids := make([]string, len(suggestions))
	for i, s := range suggestions {
		ids[i] = s.TransactionID
	}
	seen, err := v.TransactionIDs(ctx, userID, ids)
	if err != nil {
		return nil, err
	}
	out := []SuggestionView{}
	for _, s := range suggestions {
		if seen.Has(s.TransactionID) {
			out = append(out, s)
		}
	}
	return out, nil
}

type Preview struct {
	Suggestions []SuggestionView `json:"suggestions"`
	Truncated   bool             `json:"truncated"`
	AutoPending int              `json:"autoPending"`
}

// PreviewMatching is what automatic matching would do and what is left to decide,
// without writing anything. Use this where a page is merely viewed;
// RunAutoMatching writes.
func PreviewMatching(ctx context.Context, userID string) (Preview, error) {
	c, err := compute(ctx, userID, "")
	out := Preview{Suggestions: c.suggestions, Truncated: c.truncated}
	for _, s := range c.suggestions {
		if s.Auto {
			out.AutoPending++
		}
	}
	return out, err
}

// freshAutoPlan is the pairs that automatic matching would confirm on the current
// state, read inside the transaction: same rule as compute, minus dismissed
// pairs.
func freshAutoPlan(ctx context.Context, userID string) (map[pair]int64, error) {
	plan := map[pair]int64{}
	state, err := loadMatchState(ctx, userID)
	if err != nil || !state.anyOpen {
		return plan, err
	}
	rows, err := windowRows(ctx, userID, state.since)
	if err != nil {
		return nil, err
	}
	dismissed, err := dismissedPairs(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, s := range SuggestMatches(state.matchBills, rows, state.allocations) {
		key := pair{s.BillID, s.TransactionID}
		if !dismissed[key] && isAuto(s, state.remaining[s.BillID]) {
			plan[key] = s.Amount
		}
	}
	return plan, nil
}

type PlannedMatch struct {
	BillID        string `json:"billId"`
	TransactionID string `json:"transactionId"`
}

// WriteAutoMatches writes the planned automatic allocations in one transaction.
// The plan was computed outside of it, so every pair is re-checked on fresh state
// first: a pair that was dismissed, became ambiguous or is no longer an exact
// match is skipped (a dismissal is kept, never deleted). Returns the bills that
// changed.
func WriteAutoMatches(ctx context.Context, userID string, planned []PlannedMatch) ([]string, error) {
	return db.TxValue(ctx, locks.Bills(userID), func(ctx context.Context) ([]string, error) {
		// All row locks in one statement, before any read: taking them one by one
		// in suggestion order could invert against other multi-row writers.
		ids := make([]string, len(planned))
		for i, s := range planned {
			ids[i] = s.TransactionID
		}
		if err := locks.TransactionRows(ctx, userID, ids); err != nil {
			return nil, err
		}
		fresh, err := freshAutoPlan(ctx, userID)
		if err != nil {
			return nil, err
		}
		billIDs := []string{}
		for _, s := range planned {
			amount, ok := fresh[pair{s.BillID, s.TransactionID}]
			if !ok {
				log.Print("auto-match skipped stale")
				continue
			}
			// Each allocation also re-validates against the allocations of its
			// transaction, so a payment taken meanwhile is skipped, not double-booked.
			if _, err := AllocateInTx(ctx, userID, s.BillID, s.TransactionID, amount, "auto"); err != nil {
				refused := errs.As(err)
				if refused == nil {
					return nil, err
				}
				log.Printf("auto-match skipped %s", refused.Code)
				continue
			}
			billIDs = append(billIDs, s.BillID)
		}
		return billIDs, nil
	})
}

type AutoMatchResult struct {
	// Matched is the allocations created by this run.
	Matched int `json:"matched"`
	// Suggestions is what is left to decide, after the automatic matches.
	Suggestions []SuggestionView `json:"suggestions"`
	Truncated   bool             `json:"truncated"`
}

// RunAutoMatching confirms every exact, unambiguous reference match that covers
// the bill's remaining amount as an `auto` allocation. Idempotent: confirmed
// pairs are never suggested again. Also returns the remaining suggestions, so
// callers match once. v is nil for the owner.
func RunAutoMatching(ctx context.Context, userID string, v *visibility.Visibility) (AutoMatchResult, error) {
	var none AutoMatchResult
	initial, err := compute(ctx, userID, "")
	if err != nil {
		return none, err
	}
	shown, err := onlyVisible(ctx, userID, v, initial.suggestions)
	if err != nil {
		return none, err
	}
	var todo []PlannedMatch
	for _, s := range shown {
		if s.Auto {
			todo = append(todo, PlannedMatch{s.BillID, s.TransactionID})
		}
	}
	if len(todo) == 0 {
		return AutoMatchResult{Suggestions: shown, Truncated: initial.truncated}, nil
	}
	allocated, err := WriteAutoMatches(ctx, userID, todo)
	if err != nil {
		return none, err
	}
	// Announced after the commit, so listeners see the allocations.
	for _, billID := range allocated {
		announce(ctx, userID, billID)
	}
	after, err := compute(ctx, userID, "")
	if err != nil {
		return none, err
	}
	left, err := onlyVisible(ctx, userID, v, after.suggestions)
	return AutoMatchResult{Matched: len(allocated), Suggestions: left, Truncated: after.truncated}, err
}

// RemovedAllocation is what RemoveAllocationInTx took away and whether it dismissed the pair.
type RemovedAllocation struct {
	ID            string `json:"id"`
	BillID        string `json:"billId"`
	TransactionID string `json:"transactionId"`
	Amount        int64  `json:"amount"`
	Origin        string `json:"origin"`
	CreatedAt     int64  `json:"createdAt"`
	Dismissed     bool   `json:"dismissed"`
}

// RemoveAllocationInTx removes an allocation inside a transaction that was
// started with the bills lock; announcing the change is the caller's job. The
// pair is dismissed only if automatic matching would otherwise put it straight
// back. Does not write the change log.
func RemoveAllocationInTx(ctx context.Context, userID, allocationID string) (RemovedAllocation, error) {
	var none RemovedAllocation
	rows, err := db.All[struct {
		ID            string     `db:"id"`
		BillID        string     `db:"bill_id"`
		TransactionID string     `db:"transaction_id"`
		Amount        int64      `db:"amount"`
		Origin        string     `db:"origin"`
		CreatedAt     db.Instant `db:"created_at"`
	}](ctx, "DELETE FROM bill_allocations WHERE user_id = ? AND id = ? RETURNING id, bill_id, transaction_id, amount, origin, created_at", userID, allocationID)
	if err != nil {
		return none, err
	}
	if len(rows) == 0 {
		return none, errs.NotFound("Allocation")
	}
	r := rows[0]
	plan, err := freshAutoPlan(ctx, userID)
	if err != nil {
		return none, err
	}
	_, dismissed := plan[pair{r.BillID, r.TransactionID}]
	if dismissed {
		_, err := db.InsertOn(ctx, "match_dismissals", db.Values{"user_id": userID, "bill_id": r.BillID, "transaction_id": r.TransactionID},
			"ON CONFLICT DO NOTHING")
		if err != nil {
			return none, err
		}
	}
	return RemovedAllocation{r.ID, r.BillID, r.TransactionID, r.Amount, r.Origin, r.CreatedAt.Ms(), dismissed}, nil
}

// RemoveAllocation removes an allocation. The pair is dismissed only if
// automatic matching would otherwise put it straight back.
func RemoveAllocation(ctx context.Context, userID, allocationID string) error {
	// Delete, check and dismissal must not interleave with an automatic run, or it
	// re-creates the allocation in between. Same lock as every allocation write.
	return db.TxLock(ctx, locks.Bills(userID), func(ctx context.Context) error {
		removed, err := RemoveAllocationInTx(ctx, userID, allocationID)
		if err != nil {
			return err
		}
		bill, err := Get(ctx, userID, removed.BillID)
		if err != nil {
			return err
		}
		entry := audit.Entry{UserID: userID, Action: "allocation.delete", EntityID: removed.ID, Summary: Summary(bill),
			Before: AllocationSnapshot(AllocationData{BillID: removed.BillID, TransactionID: removed.TransactionID,
				Amount: removed.Amount, Origin: removed.Origin, CreatedAt: &removed.CreatedAt})}
		if removed.Dismissed {
			entry.After = audit.Snapshot{"dismissedPair": true}
		}
		if _, err := audit.Record(ctx, entry); err != nil {
			return err
		}
		announce(ctx, userID, removed.BillID)
		return nil
	})
}

// UndismissSuggestion brings a dismissed pair back as a suggestion. Idempotent.
func UndismissSuggestion(ctx context.Context, userID, billID, transactionID string) error {
	bill, err := Get(ctx, userID, billID)
	if err != nil {
		return err
	}
	return db.Tx(ctx, func(ctx context.Context) error {
		removed, err := db.All[string](ctx, "DELETE FROM match_dismissals WHERE user_id = ? AND bill_id = ? AND transaction_id = ? RETURNING id", userID, billID, transactionID)
		if err != nil {
			return err
		}
		for _, id := range removed {
			if _, err := audit.Record(ctx, audit.Entry{UserID: userID, Action: "match_dismissal.delete", EntityID: id,
				Summary: Summary(bill), Before: DismissalSnapshot(billID, transactionID)}); err != nil {
				return err
			}
		}
		return nil
	})
}

// ListDismissed is the transactions dismissed for this bill, newest first.
func ListDismissed(ctx context.Context, userID, billID string) ([]TransactionDisplay, error) {
	if _, err := Get(ctx, userID, billID); err != nil {
		return nil, err
	}
	return db.All[TransactionDisplay](ctx, "SELECT "+transactionDisplayColumns+
		" FROM match_dismissals d JOIN transactions t ON t.id = d.transaction_id JOIN accounts a ON a.id = t.account_id "+
		"WHERE d.user_id = ? AND t.user_id = ? AND d.bill_id = ? ORDER BY t.booking_date DESC, t.id DESC", userID, userID, billID)
}

// DismissSuggestion hides a suggested pair. The bill and transaction ownership
// checks and the insert share one transaction.
func DismissSuggestion(ctx context.Context, userID, billID, transactionID string) error {
	return db.Tx(ctx, func(ctx context.Context) error {
		bill, err := Get(ctx, userID, billID)
		if err != nil {
			return err
		}
		found, err := db.First[string](ctx, "SELECT id FROM transactions WHERE user_id = ? AND id = ? LIMIT 1", userID, transactionID)
		if err != nil {
			return err
		}
		if found == nil {
			return errs.NotFound("Transaction")
		}
		id := db.ID()
		n, err := db.InsertOn(ctx, "match_dismissals", db.Values{"id": id, "user_id": userID, "bill_id": billID, "transaction_id": transactionID},
			"ON CONFLICT DO NOTHING")
		// Dismissing a pair that was already dismissed changes nothing.
		if err != nil || n == 0 {
			return err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "match_dismissal.create", EntityID: id,
			Summary: Summary(bill), After: DismissalSnapshot(billID, transactionID)})
		return err
	})
}
