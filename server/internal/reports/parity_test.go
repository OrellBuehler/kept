package reports

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"reports.buildReport":                          BuildReport,
		"reports/bills-report.billsReport":             BillsReport,
		"reports/loaders.loadAccountStatement":         LoadAccountStatement,
		"reports/loaders.loadBillsReport":              LoadBillsReport,
		"reports/loaders.loadNetWorthReport":           LoadNetWorthReport,
		"reports/net-worth-report.netWorthReport":      NetWorthReport,
		"reports/net-worth-report.netWorthReportTitle": NetWorthReportTitle,
		"reports/pdf.money":                            Money,
		"reports/statement.accountStatementReport":     AccountStatementReport,
	}, nil)
}
