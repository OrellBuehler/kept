package reports

import (
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/tax"
)

type TaxReportInput struct {
	Reconciliation tax.Reconciliation `json:"reconciliation"`
	// AsOf (YYYY-MM-DD) is also the PDF creation date.
	AsOf string `json:"asOf"`
}

func TaxReportTitle(in TaxReportInput) string {
	return "Tax " + strconv.FormatInt(in.Reconciliation.Year.Year, 10) + " reconciliation"
}

var taxStatus = map[string]para{
	"matched":         {text: "Matched", color: green},
	"amount_mismatch": {text: "Amount differs", color: red},
	"missing_office":  {text: "Not counted by tax office", color: red},
	"missing_mine":    {text: "Not in your payments", color: red},
}

const byPaymentsNote = "Based on your payments. The tax office's statement is not entered yet."

func outcomeText(r tax.Reconciliation) string {
	balance, currency := r.Balance, r.Year.Currency
	byPayments := balance.Basis == "payments"
	switch balance.Outcome {
	case "unknown":
		return "No assessment entered yet."
	case "settled":
		if byPayments {
			return "Your payments cover the assessed total."
		}
		return "Settled: nothing is open."
	}
	by := ""
	if byPayments {
		by = " by your payments"
	}
	if balance.Outcome == "due" {
		return "Still due" + by + ": " + Money(balance.AmountDue, currency)
	}
	return "Refund to expect" + by + ": " + Money(balance.RefundExpected, currency)
}

func taxSummary(r tax.Reconciliation) table {
	balance, currency := r.Balance, r.Year.Currency
	row := func(label, value string, face int) []cell {
		return []cell{one(para{text: label}), one(para{text: value, face: face}).rightAligned()}
	}
	optional := func(value *int64) string {
		if value == nil {
			return "-"
		}
		return Money(*value, currency)
	}
	paid := row("Paid by you", Money(balance.PaidByMe, currency), regular)
	assessed := row("Assessed total", optional(balance.AssessedTotal), regular)
	byMe := optional(balance.RemainingByMe)
	rows := [][]cell{{header("Summary"), headerRight("")}, paid}
	if balance.Basis == "payments" {
		rows = append(rows, assessed, row("Remaining by your payments", byMe, bold))
	} else {
		difference := regular
		if balance.Difference != 0 {
			difference = bold
		}
		rows = append(rows,
			row("Counted by the tax office", Money(balance.CreditedByOffice, currency), regular),
			row("Difference", Money(balance.Difference, currency), difference),
			assessed,
			row("Remaining by the tax office's figures", optional(balance.Remaining), bold),
			row("Remaining by your payments", byMe, regular))
	}
	return listing([]float64{fill, auto}, rows...)
}

// side is one side of a reconciliation row: date with reference, and amount.
func side(line *tax.Line, currency string) []cell {
	if line == nil {
		return []cell{one(para{text: "-", color: muted}), one(para{text: "-"}).rightAligned()}
	}
	lines := []para{{text: line.Date, noWrap: true}}
	if line.Reference != nil && *line.Reference != "" {
		lines = append(lines, para{text: *line.Reference, color: muted, size: 8})
	}
	return []cell{stack(lines...), amount(para{text: Money(line.Amount, currency)})}
}

func mineSide(p *tax.PaymentLine, currency string) []cell {
	if p == nil {
		return side(nil, currency)
	}
	return side(&p.Line, currency)
}

func officeSide(c *tax.CreditLine, currency string) []cell {
	if c == nil {
		return side(nil, currency)
	}
	return side(&c.Line, currency)
}

func TaxReport(in TaxReportInput) []byte {
	r := in.Reconciliation
	currency := r.Year.Currency
	subtitle := "Status as of " + in.AsOf
	if r.Year.Authority != nil && *r.Year.Authority != "" {
		subtitle = *r.Year.Authority + " - " + subtitle
	}
	byPayments := r.Balance.Basis == "payments"

	return render(TaxReportTitle(in), in.AsOf, func(l *layout) {
		l.heading("Tax "+strconv.FormatInt(r.Year.Year, 10), subtitle)
		outcome := para{text: outcomeText(r), face: bold}
		if byPayments {
			l.paragraph(outcome, 10, 2)
			l.paragraph(para{text: byPaymentsNote}, 0, 10)
		} else {
			l.paragraph(outcome, 10, 10)
		}
		l.table(taxSummary(r))
		if byPayments {
			l.section("Your payments")
		} else {
			l.section("Reconciliation")
		}

		switch {
		case len(r.Rows) == 0:
			text := "No payments or statement lines yet."
			if byPayments {
				text = "No payments yet."
			}
			l.paragraph(para{text: text, face: italic}, 0, 0)
		case byPayments:
			rows := [][]cell{{header("Your payment"), headerRight("Amount")}}
			for _, row := range r.Rows {
				rows = append(rows, mineSide(row.Mine, currency))
			}
			l.table(listing([]float64{fill, auto}, rows...))
		default:
			rows := [][]cell{{header("Your payment"), headerRight("Amount"), header("Tax office"), headerRight("Amount"), header("Status")}}
			for _, row := range r.Rows {
				status := taxStatus[row.Kind]
				if row.Kind != "matched" {
					status.text += " (" + Money(row.Difference, currency) + ")"
					status.face = bold
				}
				cells := append(mineSide(row.Mine, currency), officeSide(row.Office, currency)...)
				rows = append(rows, append(cells, one(status)))
			}
			l.table(listing([]float64{auto, auto, auto, auto, fill}, rows...))
		}
		if r.OtherCurrencyLines > 0 {
			l.paragraph(para{text: strconv.Itoa(r.OtherCurrencyLines) + " tagged payment(s) in another currency than " +
				currency + " are not counted.", face: italic}, 10, 0)
		}
	})
}
