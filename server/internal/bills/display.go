package bills

import (
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/reference"
)

// TransactionDisplay is what the bill screens show of a payment. Amount is
// signed from the account holder's view: outgoing is negative.
type TransactionDisplay struct {
	ID               string  `db:"id" json:"id"`
	AccountID        string  `db:"account_id" json:"accountId"`
	AccountName      string  `db:"account_name" json:"accountName"`
	BookingDate      string  `db:"booking_date" json:"bookingDate"`
	Amount           int64   `db:"amount" json:"amount"`
	Currency         string  `db:"currency" json:"currency"`
	CounterpartyName *string `db:"counterparty_name" json:"counterpartyName"`
	Description      *string `db:"description" json:"description"`
	Reference        *string `db:"reference" json:"reference"`
}

// transactionDisplayColumns selects a TransactionDisplay from transactions t joined with accounts a.
const transactionDisplayColumns = "t.id, t.account_id, a.name AS account_name, t.booking_date, t.amount, t.currency, t.counterparty_name, t.description, t.reference"

func plural(n int64, unit string) string {
	s := strconv.FormatInt(n, 10) + " " + unit
	if n != 1 {
		s += "s"
	}
	return s
}

type DueState struct {
	DueInDays *int64 `json:"dueInDays"`
	Overdue   bool   `json:"overdue"`
	Status    string `json:"status"`
}

// DueHint says "3 days overdue" or "Due in 5 days"; nil when the hint would add nothing.
func DueHint(bill DueState) *string {
	if bill.DueInDays == nil {
		return nil
	}
	days := *bill.DueInDays
	switch {
	case bill.Overdue:
		return new(plural(-days, "day") + " overdue")
	case bill.Status != "open" && bill.Status != "partially_paid":
		return nil
	case days == 0:
		return new("Due today")
	case days == 1:
		return new("Due tomorrow")
	case days > 1:
		return new("Due in " + strconv.FormatInt(days, 10) + " days")
	}
	return nil
}

// FormValues is everything the bill form edits, as the strings typed into the inputs.
type FormValues struct {
	Kind              string `json:"kind"`
	CreditorName      string `json:"creditorName"`
	CreditorIBAN      string `json:"creditorIban"`
	Amount            string `json:"amount"`
	Currency          string `json:"currency"`
	IssueDate         string `json:"issueDate"`
	DueDate           string `json:"dueDate"`
	Reference         string `json:"reference"`
	ReferenceType     string `json:"referenceType"`
	Message           string `json:"message"`
	InvoiceNumber     string `json:"invoiceNumber"`
	ExpectedAccountID string `json:"expectedAccountId"`
	Notes             string `json:"notes"`
	TaxYear           string `json:"taxYear"`
}

type RereadOptions struct {
	Source         string `json:"source"`
	HasAllocations bool   `json:"hasAllocations"`
}

// MergeRereadDraft overlays the values read from a PDF onto the stored bill for
// review. Only fields the PDF actually yielded replace stored ones; kind is never
// changed, and currency only from a QR code (the text fallback defaults it)
// and only while no payments are linked.
func MergeRereadDraft(base FormValues, draft FormValues, opts RereadOptions) FormValues {
	out := base
	for _, f := range []struct {
		to   *string
		from string
	}{
		{&out.CreditorName, draft.CreditorName}, {&out.CreditorIBAN, draft.CreditorIBAN}, {&out.Amount, draft.Amount},
		{&out.IssueDate, draft.IssueDate}, {&out.DueDate, draft.DueDate}, {&out.Reference, draft.Reference},
		{&out.ReferenceType, draft.ReferenceType}, {&out.Message, draft.Message}, {&out.InvoiceNumber, draft.InvoiceNumber},
	} {
		if f.from != "" {
			*f.to = f.from
		}
	}
	if out.CreditorIBAN != "" {
		out.CreditorIBAN = iban.Format(out.CreditorIBAN)
	}
	if out.Reference != "" {
		out.Reference = reference.Format(out.Reference)
	}
	if opts.Source == "qr" && !opts.HasAllocations && draft.Currency != "" {
		out.Currency = draft.Currency
	}
	return out
}
