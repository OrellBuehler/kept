package reports

import (
	"slices"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

type BillsReportInput struct {
	// Bills is every bill of the user with its status.
	Bills []bills.WithStatus `json:"bills"`
	// AsOf (YYYY-MM-DD) is also the PDF creation date.
	AsOf string `json:"asOf"`
}

func BillsReportTitle(in BillsReportInput) string { return "Bills " + in.AsOf }

func billLabel(b bills.WithStatus) cell {
	name := "Unnamed bill"
	if b.CreditorName != nil {
		name = *b.CreditorName
	}
	lines := []para{{text: name, face: bold}}
	if b.InvoiceNumber != nil && *b.InvoiceNumber != "" {
		lines = append(lines, para{text: "No. " + *b.InvoiceNumber, color: muted})
	}
	if b.Kind == "credit_note" {
		lines = append(lines, para{text: "Credit note", color: muted})
	}
	return stack(lines...)
}

func toPay(b bills.WithStatus) *int64 { return b.Remaining }

func toGetBack(b bills.WithStatus) *int64 {
	if b.Amount == nil {
		return nil
	}
	if b.Status == "overpaid" {
		return new(max(0, b.Settled-*b.Amount))
	}
	return b.Remaining
}

func sumBy(list []bills.WithStatus, amountOf func(bills.WithStatus) *int64, currencies jsonx.Set) map[string]int64 {
	sums := map[string]int64{}
	for _, b := range list {
		currencies.Add(b.Currency)
		if v := amountOf(b); v != nil {
			sums[b.Currency] += *v
		}
	}
	return sums
}

func (l *layout) billSection(title string, list []bills.WithStatus, amountOf func(bills.WithStatus) *int64, amountHeader string) {
	if len(list) == 0 {
		return
	}
	rows := [][]cell{{header("Bill"), header("Due"), headerRight("Amount"), headerRight(amountHeader)}}
	for _, b := range list {
		due, total, open := "-", "open amount", "-"
		if b.DueDate != nil {
			due = *b.DueDate
		}
		if b.Amount != nil {
			total = Money(*b.Amount, b.Currency)
		}
		if v := amountOf(b); v != nil {
			open = Money(*v, b.Currency)
		}
		rows = append(rows, []cell{billLabel(b), one(para{text: due, noWrap: true}), amount(para{text: total}),
			amount(para{text: open, face: bold})})
	}
	l.section(title + " (" + strconv.Itoa(len(list)) + ")")
	l.table(listing([]float64{fill, 62, auto, auto}, rows...))
}

func BillsReport(in BillsReportInput) []byte {
	groups := bills.Group(in.Bills, in.AsOf)
	unpaid := slices.Concat(groups.Overdue, groups.DueSoon, groups.OpenOther)
	currencies := jsonx.Set{}
	pay := sumBy(unpaid, toPay, currencies)
	refund := sumBy(groups.AwaitingRefund, toGetBack, currencies)

	return render(BillsReportTitle(in), in.AsOf, func(l *layout) {
		l.heading("Bills", "Status as of "+in.AsOf)
		l.billSection("Overdue", groups.Overdue, toPay, "Still to pay")
		l.billSection("Due within 14 days", groups.DueSoon, toPay, "Still to pay")
		l.billSection("Other open bills", groups.OpenOther, toPay, "Still to pay")
		l.billSection("Waiting for refund", groups.AwaitingRefund, toGetBack, "Refund")
		if len(unpaid)+len(groups.AwaitingRefund) == 0 {
			l.paragraph(para{text: "No open bills.", face: italic}, 16, 0)
			return
		}
		rows := [][]cell{{header("Currency"), headerRight("Still to pay"), headerRight("Refund")}}
		for _, c := range currencies.Sorted() {
			rows = append(rows, []cell{one(para{text: c}), one(para{text: Money(pay[c], c), face: bold}).rightAligned(),
				one(para{text: Money(refund[c], c), face: bold}).rightAligned()})
		}
		l.section("Totals")
		l.table(listing([]float64{fill, auto, auto}, rows...))
	})
}
