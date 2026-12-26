package paymentfiles

import (
	"fmt"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/form"
)

const maxBills = 200

// Input says what goes into a file.
type Input struct {
	AccountID string   `json:"accountId"`
	BillIDs   []string `json:"billIds"`
	// RepeatBillIDs are bills the user agreed to pay although they are in a file already.
	RepeatBillIDs []string `json:"repeatBillIds"`
	DebtorName    string   `json:"debtorName"`
	// When is "due" (each bill on its due date) or "date".
	When string  `json:"when"`
	Date *string `json:"date"`
}

func parseIDs(p *form.Parser, name string, values []string) []string {
	out := []string{}
	for _, v := range values {
		if id := p.Text(name, v).Trim().Min(1, "Required.").Get(); !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// ParseBillIDs reads the chosen bills, each once.
func ParseBillIDs(p *form.Parser, values []string) []string {
	before := len(p.Issues())
	ids := parseIDs(p, "billIds", values)
	switch {
	case len(p.Issues()) > before:
	case len(ids) == 0:
		p.Fail("billIds", "Choose at least one bill.")
	case len(ids) > maxBills:
		p.Fail("billIds", fmt.Sprintf("Choose at most %d bills.", maxBills))
	}
	return ids
}

// Parse reads what goes into a file.
func Parse(f *form.Form) (Input, *form.Parser) {
	p := form.Parse(f)
	in := Input{
		AccountID:     p.Text("accountId", f.Value("accountId")).Trim().Min(1, "Required.").Get(),
		BillIDs:       ParseBillIDs(p, f.All("billIds")),
		RepeatBillIDs: parseIDs(p, "repeatBillIds", f.All("repeatBillIds")),
		DebtorName: p.Text("debtorName", f.Value("debtorName")).Trim().Min(1, "Enter your name.").
			Max(70, "Your name must be at most 70 characters.").
			Refine(func(v string) bool { return v == "" || PaymentText(&v, 70) != "" }, "Banks only accept Latin letters. Write your name with those.").Get(),
		When: p.Str("when").OneOf([]string{"due", "date"}).Get(),
		Date: form.OptionalDate(p, "date"),
	}
	if p.Refinable() && in.When == "date" && in.Date == nil && !p.Failed("date") {
		p.Fail("date", "Choose a date.")
	}
	return in, p
}

// NewAddress is an address typed in for a bill.
type NewAddress struct {
	BillID string
	// CreditorIBAN is the one the page showed; the address belongs to no other.
	CreditorIBAN string
	bills.Address
}

func ParseNewAddress(p *form.Parser) NewAddress {
	in := NewAddress{BillID: form.ID(p, "billId"), CreditorIBAN: p.Maybe("creditorIban").Default("").Get(), Address: bills.ParseAddress(p)}
	if in.CreditorTown == nil && !p.Failed("creditorTown") {
		p.Fail("creditorTown", "Enter the town.")
	}
	if in.CreditorCountry == nil && !p.Failed("creditorCountry") {
		p.Fail("creditorCountry", "Enter the country.")
	}
	return in
}
