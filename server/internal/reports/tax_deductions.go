package reports

import (
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/tax"
)

type TaxDeductionsReportInput struct {
	Summary tax.DeductionSummary `json:"summary"`
	// AsOf (YYYY-MM-DD) is also the PDF creation date.
	AsOf string `json:"asOf"`
}

func TaxDeductionsReportTitle(in TaxDeductionsReportInput) string {
	return "Tax " + strconv.Itoa(in.Summary.Year) + " deductions"
}

func TaxDeductionsReport(in TaxDeductionsReportInput) []byte {
	summary := in.Summary
	return render(TaxDeductionsReportTitle(in), in.AsOf, func(l *layout) {
		l.heading("Tax deductions "+strconv.Itoa(summary.Year), "Status as of "+in.AsOf)
		if len(summary.Totals) == 0 {
			l.paragraph(para{text: "No deductible payments for this year.", face: italic}, 10, 0)
		} else {
			rows := [][]cell{{header("Deduction"), header("Currency"), headerRight("Total")}}
			for _, t := range summary.Totals {
				rows = append(rows, []cell{one(para{text: tax.DeductionLabels[t.Type]}), one(para{text: t.Currency}),
					amount(para{text: Money(t.Total, t.Currency), face: bold})})
			}
			l.section("Totals")
			l.table(listing([]float64{fill, auto, auto}, rows...))
			for _, t := range summary.Totals {
				rows := [][]cell{{header("Date"), header("Counterparty"), headerRight("Amount")}}
				for _, line := range t.Lines {
					label := "-"
					if line.Label != nil {
						label = *line.Label
					}
					rows = append(rows, []cell{one(para{text: line.Date, noWrap: true}), one(para{text: label}),
						amount(para{text: Money(line.Amount, line.Currency)})})
				}
				l.section(tax.DeductionLabels[t.Type] + " (" + t.Currency + ")")
				l.table(listing([]float64{auto, fill, auto}, rows...))
			}
		}
		if len(summary.Excluded) > 0 {
			l.paragraph(para{text: strconv.Itoa(len(summary.Excluded)) + " payment(s) are excluded from these totals.", face: italic}, 10, 0)
		}
	})
}
