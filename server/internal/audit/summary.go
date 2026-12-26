package audit

import "github.com/OrellBuehler/kept/server/internal/js"

// TransactionSummary is the summary of a transaction: the counterparty, else
// the booking date. Never the description (it often carries amounts or IBANs)
// and never an amount.
func TransactionSummary(counterparty *string, bookingDate string) *string {
	name := ""
	if counterparty != nil {
		name = js.Trim(*counterparty)
	}
	if name == "" {
		name = "Payment of " + bookingDate
	} else if js.Len(name) > 80 {
		name = js.Head(name, 79) + "…"
	}
	return &name
}

// DatedSummary is the summary of an entry whose entity has a date but no name of its own.
func DatedSummary(name, date string) *string { s := name + ", " + date; return &s }
