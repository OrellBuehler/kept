package qrbill

import (
	"context"
	"regexp"
	"slices"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/db"
)

// SlipValues are the values that tell one slip from another, on a slip and on a
// bill made from it.
type SlipValues struct {
	CreditorIBAN *string `db:"creditor_iban" json:"creditorIban"`
	Reference    *string `db:"reference" json:"reference"`
	Amount       *int64  `db:"amount" json:"amount"`
	Currency     string  `db:"currency" json:"currency"`
	Message      *string `db:"message" json:"message"`
}

// SlipBill is a bill made from a slip.
type SlipBill struct {
	ID string `db:"id" json:"id"`
	SlipValues
}

func SlipValuesOf(qr *Bill) SlipValues {
	v := SlipValues{CreditorIBAN: &qr.CreditorIBAN, Reference: qr.Reference, Currency: qr.Currency, Message: qr.Message}
	// A bill has no zero amount: it is left open.
	if qr.Amount != nil && *qr.Amount > 0 {
		v.Amount = qr.Amount
	}
	return v
}

func same[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func sameAccount(a, b SlipValues) bool {
	return same(a.CreditorIBAN, b.CreditorIBAN) && a.Currency == b.Currency
}

// SameReference: the same account, currency and reference, whatever the amount.
func SameReference(a, b SlipValues) bool {
	return sameAccount(a, b) && same(a.Reference, b.Reference)
}

func sameMessage(a, b SlipValues) bool {
	return sameAccount(a, b) && a.Message != nil && same(a.Message, b.Message)
}

func samePayment(a, b SlipValues) bool { return SameReference(a, b) && same(a.Amount, b.Amount) }

func identical(a, b SlipValues) bool { return samePayment(a, b) && same(a.Message, b.Message) }

// only is the index of the one slip that passes test, -1 when none or several do.
func only(slips []SlipValues, test func(slip SlipValues, i int) bool) int {
	found := -1
	for i, s := range slips {
		if test(s, i) {
			if found >= 0 {
				return -1
			}
			found = i
		}
	}
	return found
}

// BillsBySlip gives for each slip the id of the bill made from it, or nil. A bill
// takes one slip.
func BillsBySlip(slips []SlipValues, made []SlipBill) []*string {
	out := make([]*string, len(slips))
	rest := slices.Clone(made)
	for _, matches := range []func(a, b SlipValues) bool{identical, samePayment} {
		rest = slices.DeleteFunc(rest, func(bill SlipBill) bool {
			for n, slip := range slips {
				if out[n] == nil && matches(slip, bill.SlipValues) {
					out[n] = &bill.ID
					return true
				}
			}
			return false
		})
	}
	// A bill that was edited, such as the typed amount of an open slip, only
	// counts when one free slip and one free bill fit each other.
	for _, matches := range []func(a, b SlipValues) bool{SameReference, sameMessage} {
		var left []SlipBill
		for _, bill := range rest {
			i := only(slips, func(slip SlipValues, n int) bool { return out[n] == nil && matches(slip, bill.SlipValues) })
			fits := 0
			if i >= 0 {
				for _, b := range rest {
					if matches(slips[i], b.SlipValues) {
						fits++
					}
				}
			}
			if i < 0 || fits > 1 {
				left = append(left, bill)
				continue
			}
			out[i] = &bill.ID
		}
		rest = left
	}
	return out
}

// MatchingSlip is the slip these values were most likely taken from, also after
// some were edited; nil when that cannot be told.
func MatchingSlip(slips []SlipValues, values SlipValues) *int {
	for _, matches := range []func(a, b SlipValues) bool{identical, samePayment} {
		if i := slices.IndexFunc(slips, func(s SlipValues) bool { return matches(s, values) }); i >= 0 {
			return &i
		}
	}
	i := -1
	if values.Reference != nil {
		i = only(slips, func(s SlipValues, _ int) bool { return SameReference(s, values) })
	}
	if i < 0 {
		i = only(slips, func(s SlipValues, _ int) bool { return sameAccount(s, values) && same(s.Amount, values.Amount) })
	}
	if i < 0 {
		return nil
	}
	return &i
}

// BillsOfDocument lists the user's bills made from a document.
func BillsOfDocument(ctx context.Context, userID, documentID string) ([]SlipBill, error) {
	return db.All[SlipBill](ctx, `SELECT id, creditor_iban, reference, amount, currency, message FROM bills
		WHERE user_id = ? AND document_id = ? ORDER BY created_at, id`, userID, documentID)
}

var severalSlips = regexp.MustCompile(`^The PDF has (\d+) payment slips\.`)

// SlipsWarning is the warning of a PDF with several payment slips. It is stored
// with the bill, so it is also how a bill knows later that its PDF has more of them.
func SlipsWarning(count int) string {
	return "The PDF has " + strconv.Itoa(count) + " payment slips. Check that this bill is for the right one: they can be alternatives, such as one full payment or instalments."
}

func SlipCount(warnings []string) int {
	for _, w := range warnings {
		if m := severalSlips.FindStringSubmatch(w); m != nil {
			n, _ := strconv.Atoi(m[1])
			return n
		}
	}
	return 1
}
