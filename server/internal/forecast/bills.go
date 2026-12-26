package forecast

import "github.com/OrellBuehler/kept/server/internal/bills"

const billSource = "bill"

func isPayable(b bills.WithStatus) bool {
	return b.Kind == "invoice" && (b.Status == "open" || b.Status == "partially_paid")
}

// BillsToItems is the outflows for unpaid invoices: the open amount (partial
// payments already deducted) on the due date, or on from when the due date has
// passed. Credit notes, open-amount bills and bills without a due date are not
// projected (see UnprojectedBills).
func BillsToItems(list []bills.WithStatus, from string) []ProjectedItem {
	items := []ProjectedItem{}
	for _, b := range list {
		if !isPayable(b) || b.DueDate == nil || b.Remaining == nil || *b.Remaining <= 0 {
			continue
		}
		label := "Bill"
		if b.CreditorName != nil {
			label = *b.CreditorName
		} else if b.InvoiceNumber != nil {
			label = *b.InvoiceNumber
		}
		items = append(items, ProjectedItem{Date: max(*b.DueDate, from), Amount: -*b.Remaining, Currency: b.Currency,
			AccountID: b.ExpectedAccountID, Source: billSource, Label: label, Ref: &b.ID})
	}
	return items
}

type Unprojected struct {
	NoDueDate int `json:"noDueDate"`
	NoAmount  int `json:"noAmount"`
}

// UnprojectedBills counts the unpaid invoices that could not be projected, by reason.
func UnprojectedBills(list []bills.WithStatus) Unprojected {
	var out Unprojected
	for _, b := range list {
		if !isPayable(b) {
			continue
		}
		if b.Amount == nil {
			out.NoAmount++
		} else if b.DueDate == nil {
			out.NoDueDate++
		}
	}
	return out
}
