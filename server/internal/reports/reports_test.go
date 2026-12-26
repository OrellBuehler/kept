package reports

import (
	"bytes"
	"compress/zlib"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/dashboard"
	"github.com/OrellBuehler/kept/server/internal/tax"
)

var (
	objectPattern   = regexp.MustCompile(`(?s)(\d+) 0 obj\n(.*?)\nendobj\n`)
	fontPattern     = regexp.MustCompile(`/F(\d) (\d+) 0 R`)
	unicodePattern  = regexp.MustCompile(`/ToUnicode (\d+) 0 R`)
	contentsPattern = regexp.MustCompile(`/Contents \[(\d+) 0 R (\d+) 0 R\]`)
	mappingPattern  = regexp.MustCompile(`<([0-9A-F]{4})> <([0-9A-F]+)>\n`)
	showPattern     = regexp.MustCompile(`BT /F(\d) .*? Td <([0-9A-F]*)> Tj ET`)
)

// textOf reads a report back the way a viewer does, through the fonts' Unicode
// maps: one line per piece of text, page after page.
func textOf(t *testing.T, pdf []byte) string {
	t.Helper()
	objects := map[string]string{}
	for _, m := range objectPattern.FindAllSubmatch(pdf, -1) {
		objects[string(m[1])] = string(m[2])
	}
	stream := func(id string) string {
		_, data, ok := strings.Cut(objects[id], "stream\n")
		r, err := zlib.NewReader(strings.NewReader(data))
		if !ok || err != nil {
			t.Fatalf("object %s: no stream: %v", id, err)
		}
		out, err := io.ReadAll(r)
		if err != nil {
			t.Fatalf("object %s: %v", id, err)
		}
		return string(out)
	}
	maps := map[string]map[string]string{}
	for _, m := range fontPattern.FindAllSubmatch(pdf, -1) {
		glyphs := map[string]string{}
		for _, pair := range mappingPattern.FindAllStringSubmatch(stream(unicodePattern.FindStringSubmatch(objects[string(m[2])])[1]), -1) {
			var units []uint16
			for i := 0; i+4 <= len(pair[2]); i += 4 {
				u, _ := strconv.ParseUint(pair[2][i:i+4], 16, 16)
				units = append(units, uint16(u))
			}
			glyphs[pair[1]] = string(utf16.Decode(units))
		}
		maps[string(m[1])] = glyphs
	}
	var out strings.Builder
	for _, page := range contentsPattern.FindAllSubmatch(pdf, -1) {
		for _, id := range page[1:] {
			for _, show := range showPattern.FindAllStringSubmatch(stream(string(id)), -1) {
				for i := 0; i+4 <= len(show[2]); i += 4 {
					out.WriteString(maps[show[1]][show[2][i:i+4]])
				}
				out.WriteByte('\n')
			}
		}
	}
	return out.String()
}

func expect(t *testing.T, pdf []byte, lines ...string) {
	t.Helper()
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatal("not a PDF")
	}
	text := textOf(t, pdf)
	if want := strings.Join(lines, "\n") + "\n"; text != want {
		t.Errorf("text:\n%s\nwant:\n%s", text, want)
	}
}

func TestStatementText(t *testing.T) {
	in := AccountStatementInput{
		Account: StatementAccount{Name: "Haushalt Zürich", InstitutionName: new("Example Institution"), Currency: "CHF"},
		From:    "2026-09-01", To: "2026-09-30", OpeningBalance: 100000, ClosingBalance: 98000, GeneratedOn: "2026-10-15",
		Transactions: []StatementTransaction{
			{BookingDate: "2026-09-03", CounterpartyName: new("Łukasz Żółć"), Description: new("Überweisung\nzweite Zeile"), Amount: -2500},
		},
	}
	pdf := AccountStatementReport(in)
	expect(t, pdf, "Haushalt Zürich", "Example Institution  ·  Currency CHF", "Statement from 2026-09-01 to 2026-09-30",
		"Opening balance", "CHF\u00a01'000.00", "Total in", "CHF\u00a00.00", "Total out", "CHF\u00a025.00",
		"Closing balance", "CHF\u00a0980.00", "Payments", "1", "Adjusted by balance snapshot: CHF\u00a05.00", "Payments",
		"Date", "Counterparty / description", "Amount",
		"2026-09-03", "Łukasz Żółć", "Überweisung", "zweite Zeile", "CHF-25.00",
		"Generated 2026-10-15", "Page 1 of 1")
	for _, part := range []string{"/Title <FEFF00410063", "/Creator (Kept)", "/CreationDate (D:20261015000000Z)", "+Roboto-Medium"} {
		if !bytes.Contains(pdf, []byte(part)) {
			t.Errorf("missing %s", part)
		}
	}
	if !bytes.Equal(pdf, AccountStatementReport(in)) {
		t.Error("the same input gave another file")
	}
}

func TestLongTableRepeatsItsHeader(t *testing.T) {
	in := AccountStatementInput{Account: StatementAccount{Name: "Cash", Currency: "CHF"}, From: "2026-09-01", To: "2026-09-30", GeneratedOn: "2026-10-15"}
	for range 120 {
		in.Transactions = append(in.Transactions, StatementTransaction{BookingDate: "2026-09-03", Description: new("Groceries"), Amount: -100})
	}
	text := textOf(t, AccountStatementReport(in))
	for part, want := range map[string]int{"Counterparty / description": 4, "Groceries": 120, "Page 4 of 4": 1, "Page 1 of 4": 1} {
		if got := strings.Count(text, part); got != want {
			t.Errorf("%q: %d times, want %d", part, got, want)
		}
	}
}

func TestBillsText(t *testing.T) {
	bill := bills.WithStatus{View: bills.View{ID: "a", Kind: "invoice", CreditorName: new("Café Crème"), Amount: new(int64(12050)),
		Currency: "CHF", DueDate: new("2026-10-01"), InvoiceNumber: new("7")}, Status: "open", Overdue: true, Remaining: new(int64(12050))}
	expect(t, BillsReport(BillsReportInput{Bills: []bills.WithStatus{bill}, AsOf: "2026-10-15"}),
		"Bills", "Status as of 2026-10-15", "Overdue (1)", "Bill", "Due", "Amount", "Still to pay",
		"Café Crème", "No. 7", "2026-10-01", "CHF\u00a0120.50", "CHF\u00a0120.50",
		"Totals", "Currency", "Still to pay", "Refund", "CHF", "CHF\u00a0120.50", "CHF\u00a00.00",
		"Generated 2026-10-15", "Page 1 of 1")
}

func TestNetWorthText(t *testing.T) {
	in := NetWorthReportInput{AsOf: "2026-10-15", Basis: "share",
		Balances: []NetWorthBalance{{AccountBalance: dashboard.AccountBalance{Name: "Card", Type: "credit_card", Currency: "EUR", ShareBps: 5000, ShareBalance: -150}}},
		Series:   []dashboard.NetWorthCurrencySeries{{Currency: "EUR", Points: []dashboard.NetWorthPoint{{Date: "2026-10-15", Amount: -150}}}},
	}
	expect(t, NetWorthReport(in),
		"Net worth, my share", "Balances as of 2026-10-15, each account counted at your ownership share", "Accounts in EUR",
		"Account", "Type", "Share", "Balance (share)", "Card", "credit card", "50%", "EUR-1.50", "Total", "EUR-1.50",
		"History (my share)", "Date", "EUR", "2026-10-15", "EUR-1.50", "Generated 2026-10-15", "Page 1 of 1")
}

func TestTaxText(t *testing.T) {
	mine := &tax.PaymentLine{Line: tax.Line{Date: "2025-03-01", Amount: 100000}}
	in := TaxReportInput{AsOf: "2026-10-15", Reconciliation: tax.Reconciliation{
		Year:               tax.YearView{Year: 2025, Currency: "CHF", Authority: new("Steueramt")},
		Rows:               []tax.Row{{Kind: "missing_office", Mine: mine, Difference: 100000}},
		Balance:            tax.Balance{Basis: "statement", Outcome: "unknown", PaidByMe: 100000, Difference: 100000},
		OtherCurrencyLines: 1,
	}}
	expect(t, TaxReport(in),
		"Tax 2025", "Steueramt - Status as of 2026-10-15", "No assessment entered yet.", "Summary",
		"Paid by you", "CHF\u00a01'000.00", "Counted by the tax office", "CHF\u00a00.00", "Difference", "CHF\u00a01'000.00",
		"Assessed total", "-", "Remaining by the tax office's figures", "-", "Remaining by your payments", "-",
		"Reconciliation", "Your payment", "Amount", "Tax office", "Amount", "Status",
		"2025-03-01", "CHF\u00a01'000.00", "-", "-", "Not counted by tax office (CHF\u00a01'000.00)",
		"1 tagged payment(s) in another currency than CHF are not counted.", "Generated 2026-10-15", "Page 1 of 1")
}

func TestDeductionsText(t *testing.T) {
	line := tax.DeductionLine{Date: "2025-03-01", Amount: 5000, Currency: "CHF"}
	in := TaxDeductionsReportInput{AsOf: "2026-10-15", Summary: tax.DeductionSummary{Year: 2025,
		Totals:   []tax.DeductionTotal{{Type: "donations", Currency: "CHF", Total: 5000, Lines: []tax.DeductionLine{line}}},
		Excluded: []tax.ExcludedLine{{DeductionLine: line, Type: "donations"}},
	}}
	expect(t, TaxDeductionsReport(in),
		"Tax deductions 2025", "Status as of 2026-10-15", "Totals", "Deduction", "Currency", "Total", "Donations", "CHF",
		"CHF\u00a050.00", "Donations (CHF)", "Date", "Counterparty", "Amount", "2025-03-01", "-", "CHF\u00a050.00",
		"1 payment(s) are excluded from these totals.", "Generated 2026-10-15", "Page 1 of 1")
}

func TestAWordWiderThanThePageIsCut(t *testing.T) {
	columns := table{widths: []float64{62, fill, auto}, size: 9, rows: [][]cell{{
		one(para{text: "2026-09-03"}), one(para{text: strings.Repeat("A", 500)}), amount(para{text: "CHF 1.00"}),
	}}}.columns()
	sum := 6 * cellPadding
	for _, width := range columns {
		sum += width
	}
	if sum > contentWidth+0.01 {
		t.Errorf("the table is %g wide, the page %g: %v", sum, contentWidth, columns)
	}
}
