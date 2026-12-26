package bills

import (
	"cmp"
	"regexp"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/reference"
)

// MatchBill is what matching reads of a bill. Amount nil is an open-amount bill; it is positive when set.
type MatchBill struct {
	ID            string  `json:"id"`
	Kind          string  `json:"kind"`
	Currency      string  `json:"currency"`
	Amount        *int64  `json:"amount"`
	IssueDate     *string `json:"issueDate"`
	DueDate       *string `json:"dueDate"`
	Reference     *string `json:"reference"`
	ReferenceType *string `json:"referenceType"`
	CreditorIBAN  *string `json:"creditorIban"`
	CreditorName  *string `json:"creditorName"`
	Cancelled     bool    `json:"cancelled"`
}

// MatchTransaction is a payment as matching reads it, signed from the account
// holder's view: outgoing is negative.
type MatchTransaction struct {
	ID               string  `db:"id" json:"id"`
	BookingDate      string  `db:"booking_date" json:"bookingDate"`
	Amount           int64   `db:"amount" json:"amount"`
	Currency         string  `db:"currency" json:"currency"`
	Reference        *string `db:"reference" json:"reference"`
	CounterpartyIBAN *string `db:"counterparty_iban" json:"counterpartyIban"`
	CounterpartyName *string `db:"counterparty_name" json:"counterpartyName"`
}

// Allocation is signed in the bill's direction: positive settles the bill, negative undoes.
type Allocation struct {
	BillID        string `db:"bill_id" json:"billId"`
	TransactionID string `db:"transaction_id" json:"transactionId"`
	Amount        int64  `db:"amount" json:"amount"`
}

// StatusResult: Remaining is nil for open-amount bills, otherwise max(0, amount - settled).
type StatusResult struct {
	Status    string `json:"status"`
	Settled   int64  `json:"settled"`
	Remaining *int64 `json:"remaining"`
}

// Suggestion is a suggested pair; Amount is signed in the bill's direction
// (negative for refunds of an overpayment).
type Suggestion struct {
	BillID        string `json:"billId"`
	TransactionID string `json:"transactionId"`
	Rule          string `json:"rule"`
	Confidence    string `json:"confidence"`
	Amount        int64  `json:"amount"`
	Ambiguous     bool   `json:"ambiguous"`
}

type MatchOptions struct {
	// DaysBeforeIssue a payment is still accepted.
	DaysBeforeIssue int `json:"daysBeforeIssue"`
	// DefaultTermDays is the assumed payment term when only one of issue and due date is known.
	DefaultTermDays int `json:"defaultTermDays"`
	// DaysAfterDue a payment is still accepted.
	DaysAfterDue int `json:"daysAfterDue"`
}

var DefaultMatchOptions = MatchOptions{DaysBeforeIssue: 5, DefaultTermDays: 60, DaysAfterDue: 45}

var isoDatePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func isISODate(v string) bool {
	return isoDatePattern.MatchString(v) && dates.Format(dates.Parse(v)) == v
}

func sameCurrency(a, b string) bool { return js.Upper(a) == js.Upper(b) }

func abs(v int64) int64 { return max(v, -v) }

// DirectionAmount is the allocation amount a transaction contributes to a bill (currency is not checked).
func DirectionAmount(bill MatchBill, tx MatchTransaction) int64 {
	if bill.Kind == "invoice" {
		return -tx.Amount
	}
	return tx.Amount
}

func ComputeStatus(bill MatchBill, allocations []Allocation) StatusResult {
	var settled int64
	for _, a := range allocations {
		if a.BillID == bill.ID {
			settled += a.Amount
		}
	}
	out := StatusResult{Settled: settled}
	if bill.Amount != nil {
		out.Remaining = new(max(0, *bill.Amount-settled))
	}
	switch {
	case bill.Cancelled:
		out.Status = "cancelled"
	case bill.Amount == nil:
		switch {
		case settled > 0:
			out.Status = "paid"
		case bill.Kind == "invoice":
			out.Status = "open"
		default:
			out.Status = "credit_due"
		}
	case bill.Kind == "invoice" && settled <= 0:
		out.Status = "open"
	case settled < *bill.Amount:
		if bill.Kind == "invoice" {
			out.Status = "partially_paid"
		} else {
			out.Status = "credit_due"
		}
	case settled == *bill.Amount:
		out.Status = "paid"
	default:
		out.Status = "overpaid"
	}
	return out
}

// IsOverdue is a property of the screens: due strictly before today and still unpaid.
func IsOverdue(dueDate *string, status, today string) bool {
	return dueDate != nil && *dueDate < today && (status == "open" || status == "partially_paid")
}

// UnallocatedAmount is the part of a transaction not yet allocated, carrying the
// transaction's own sign (outgoing negative). Every valid allocation consumes
// |allocation| of |transaction|.
func UnallocatedAmount(tx MatchTransaction, allocations []Allocation) int64 {
	var used int64
	for _, a := range allocations {
		if a.TransactionID == tx.ID {
			used += abs(a.Amount)
		}
	}
	free := max(0, abs(tx.Amount)-used)
	if tx.Amount < 0 {
		return -free
	}
	return free
}

// ValidateAllocation says why the amount cannot be allocated, "" when it can.
func ValidateAllocation(bill MatchBill, tx MatchTransaction, amount int64, allocations []Allocation) string {
	if bill.Cancelled {
		return "Bill is cancelled"
	}
	if !sameCurrency(bill.Currency, tx.Currency) {
		return "Currency of bill and payment differ"
	}
	if amount == 0 {
		return "Amount must not be zero"
	}
	direction := cmp.Compare(DirectionAmount(bill, tx), 0)
	if direction == 0 || cmp.Compare(amount, 0) != direction {
		if bill.Kind == "invoice" {
			return "Invoices are settled by outgoing payments; a refund must be negative"
		}
		return "Credit notes are settled by incoming payments; a reversal must be negative"
	}
	if abs(amount) > abs(UnallocatedAmount(tx, allocations)) {
		return "Amount is more than what is left of the payment"
	}
	if amount < 0 && ComputeStatus(bill, allocations).Settled+amount < 0 {
		return "Refund exceeds the amount settled on the bill"
	}
	return ""
}

func paymentWindow(bill MatchBill, o MatchOptions) (from, to string, ok bool) {
	issue, due := bill.IssueDate, bill.DueDate
	if issue == nil && due == nil || issue != nil && !isISODate(*issue) || due != nil && !isISODate(*due) {
		return "", "", false
	}
	var start, end string
	if issue != nil {
		start = *issue
	} else {
		start = dates.AddDays(*due, -o.DefaultTermDays)
	}
	if due != nil {
		end = *due
	} else {
		end = dates.AddDays(*issue, o.DefaultTermDays)
	}
	return dates.AddDays(start, -o.DaysBeforeIssue), dates.AddDays(end, o.DaysAfterDue), true
}

type pair struct{ bill, tx string }

func markAmbiguous(list []Suggestion) {
	byBill, byTx := map[string]int{}, map[string]int{}
	for _, s := range list {
		byBill[s.BillID]++
		byTx[s.TransactionID]++
	}
	for i := range list {
		if byBill[list[i].BillID] > 1 || byTx[list[i].TransactionID] > 1 {
			list[i].Ambiguous = true
		}
	}
}

func normalizedIBAN(v *string) string {
	if v == nil {
		return ""
	}
	return iban.Normalize(*v)
}

// SuggestMatches suggests bill/transaction pairs. Nothing is written; the caller decides.
//
// Instalments paid under one reference are flagged ambiguous on purpose: several
// transactions carrying the same reference for one bill need the user's
// confirmation rather than automatic allocation. Ambiguity is also raised when a
// bill has both a reference and an IBAN+amount suggestion.
func SuggestMatches(bills []MatchBill, transactions []MatchTransaction, allocations []Allocation, options ...MatchOptions) []Suggestion {
	o := DefaultMatchOptions
	if len(options) > 0 {
		o = options[0]
	}

	allocated := map[pair]bool{}
	used := map[string]int64{}
	for _, a := range allocations {
		allocated[pair{a.BillID, a.TransactionID}] = true
		used[a.TransactionID] += abs(a.Amount)
	}

	type freeTx struct {
		tx   MatchTransaction
		free int64
	}
	var free []freeTx
	for _, tx := range transactions {
		left := max(0, abs(tx.Amount)-used[tx.ID])
		if tx.Amount < 0 {
			left = -left
		}
		if left != 0 {
			free = append(free, freeTx{tx, left})
		}
	}

	byBillID := map[string][]Allocation{}
	for _, a := range allocations {
		byBillID[a.BillID] = append(byBillID[a.BillID], a)
	}
	type openBill struct {
		bill                    MatchBill
		settled                 int64
		remaining               *int64
		overpaid, wantsIncoming bool
	}
	var open []openBill
	for _, bill := range bills {
		r := ComputeStatus(bill, byBillID[bill.ID])
		overpaid := r.Status == "overpaid" && bill.Kind == "invoice"
		if overpaid || r.Status == "open" || r.Status == "partially_paid" || r.Status == "credit_due" {
			open = append(open, openBill{bill, r.Settled, r.Remaining, overpaid, overpaid || bill.Kind == "credit_note"})
		}
	}

	rule1, rule2 := []Suggestion{}, []Suggestion{}

	// Pass 1: structured references.
	consumed := map[string]int64{}
	referenced := map[pair]bool{}
	for _, b := range open {
		bill := b.bill
		if b.overpaid || bill.Reference == nil || bill.ReferenceType == nil ||
			*bill.ReferenceType != "QRR" && *bill.ReferenceType != "SCOR" {
			continue
		}
		billRef := reference.Normalize(*bill.Reference)
		if billRef == "" {
			continue
		}
		for _, f := range free {
			tx := f.tx
			key := pair{bill.ID, tx.ID}
			if allocated[key] || !sameCurrency(bill.Currency, tx.Currency) || (f.free > 0) != b.wantsIncoming {
				continue
			}
			if tx.Reference == nil || reference.Normalize(*tx.Reference) != billRef {
				continue
			}
			amount := abs(f.free)
			if b.remaining != nil {
				amount = min(*b.remaining, amount)
			}
			// A matching reference paid to a different account is only a suggestion.
			billIBAN, txIBAN := normalizedIBAN(bill.CreditorIBAN), normalizedIBAN(tx.CounterpartyIBAN)
			conflict := billIBAN != "" && txIBAN != "" && billIBAN != txIBAN
			confidence := "exact"
			if conflict {
				confidence = "high"
			}
			rule1 = append(rule1, Suggestion{bill.ID, tx.ID, "reference", confidence, amount, conflict})
			referenced[key] = true
			// A demoted match is only a suggestion; it must not block other bills.
			if !conflict {
				consumed[tx.ID] = max(consumed[tx.ID], amount)
			}
		}
	}

	// Pass 2: creditor IBAN + amount, evaluated against what a reference match leaves over.
	for _, b := range open {
		bill := b.bill
		billIBAN := normalizedIBAN(bill.CreditorIBAN)
		if billIBAN == "" || bill.Amount == nil {
			continue
		}
		from, to, hasWindow := paymentWindow(bill, o)
		for _, f := range free {
			tx := f.tx
			key := pair{bill.ID, tx.ID}
			// The pair is already suggested by its reference, whatever is left of the payment.
			if allocated[key] || referenced[key] || !sameCurrency(bill.Currency, tx.Currency) || (f.free > 0) != b.wantsIncoming {
				continue
			}
			if tx.CounterpartyIBAN == nil || iban.Normalize(*tx.CounterpartyIBAN) != billIBAN {
				continue
			}
			left := abs(f.free) - consumed[tx.ID]
			if left <= 0 {
				continue
			}
			amount := left
			if b.overpaid {
				// Refund of an overpayment: no date window, the exact surplus is specific enough.
				if left != b.settled-*bill.Amount {
					continue
				}
				amount = -left
			} else {
				if b.remaining == nil || left != *b.remaining || !hasWindow {
					continue
				}
				if tx.BookingDate < from || tx.BookingDate > to {
					continue
				}
			}
			rule2 = append(rule2, Suggestion{bill.ID, tx.ID, "iban_amount", "high", amount, false})
		}
	}

	markAmbiguous(rule1)
	markAmbiguous(rule2)

	// A bill suggested by both rules needs the user's decision. The reference
	// suggestions stay unambiguous only if both together fit into the remaining amount.
	rule1Bills, rule2Bills := map[string]bool{}, map[string]bool{}
	totals := map[string]int64{}
	for _, s := range rule1 {
		rule1Bills[s.BillID] = true
		totals[s.BillID] += abs(s.Amount)
	}
	for _, s := range rule2 {
		rule2Bills[s.BillID] = true
		totals[s.BillID] += abs(s.Amount)
	}
	remaining := map[string]int64{}
	for _, x := range open {
		if x.remaining != nil {
			remaining[x.bill.ID] = *x.remaining
		} else {
			delete(remaining, x.bill.ID)
		}
	}
	for i := range rule2 {
		if rule1Bills[rule2[i].BillID] {
			rule2[i].Ambiguous = true
		}
	}
	for i := range rule1 {
		id := rule1[i].BillID
		if rule2Bills[id] && totals[id] > remaining[id] {
			rule1[i].Ambiguous = true
		}
	}

	dueDates := map[string]*string{}
	for _, b := range bills {
		dueDates[b.ID] = b.DueDate
	}
	bookingDates := map[string]string{}
	for _, t := range transactions {
		bookingDates[t.ID] = t.BookingDate
	}
	out := append(rule1, rule2...)
	slices.SortStableFunc(out, func(a, b Suggestion) int {
		if c := compareDue(dueDates[a.BillID], dueDates[b.BillID]); c != 0 {
			return c
		}
		return cmp.Or(
			cmp.Compare(a.BillID, b.BillID),
			cmp.Compare(bookingDates[a.TransactionID], bookingDates[b.TransactionID]),
			cmp.Compare(a.TransactionID, b.TransactionID),
		)
	})
	return out
}

// compareDue orders by due date, bills without one last.
func compareDue(a, b *string) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}
	return cmp.Compare(*a, *b)
}

func AutoConfirmable(s Suggestion) bool { return s.Rule == "reference" && !s.Ambiguous }
