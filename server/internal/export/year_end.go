package export

import (
	"context"
	"io"
	"log"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/pillar3a"
	"github.com/OrellBuehler/kept/server/internal/preferences"
	"github.com/OrellBuehler/kept/server/internal/reports"
	"github.com/OrellBuehler/kept/server/internal/tax"
)

// MaxFolderDocumentBytes: documents beyond this stay out, to keep the archive
// below 4 GB.
const MaxFolderDocumentBytes = 1 << 30

var accountTypeLabels = map[string]string{
	"current": "Current", "savings": "Savings", "credit_card": "Credit card", "investment": "Investment",
	"pension": "Pension", "pillar_3a": "Pillar 3a", "cash": "Cash", "property": "Property", "mortgage": "Mortgage",
	"loan": "Loan", "other": "Other",
}

// balancesCsv is the balance of every account at the end of date. An archived
// account counts until the day it was archived, as in net worth.
func balancesCsv(ctx context.Context, userID, date, locale string) (string, error) {
	type archived struct {
		ID string      `db:"id"`
		At *db.Instant `db:"archived_at"`
	}
	accounts, err := db.All[archived](ctx, "SELECT id, archived_at FROM accounts WHERE user_id = ?", userID)
	if err != nil {
		return "", err
	}
	archivedAt := map[string]*db.Instant{}
	for _, a := range accounts {
		archivedAt[a.ID] = a.At
	}
	snapshots, err := db.All[string](ctx, "SELECT DISTINCT account_id FROM balance_snapshots WHERE user_id = ? AND date <= ?", userID, date)
	if err != nil {
		return "", err
	}
	withSnapshot := jsonx.NewSet(snapshots...)
	payments, err := db.All[string](ctx, "SELECT DISTINCT account_id FROM transactions WHERE user_id = ? AND booking_date <= ?", userID, date)
	if err != nil {
		return "", err
	}
	withPayment := jsonx.NewSet(payments...)
	list, err := ledger.ListAccounts(ctx, userID, date)
	if err != nil {
		return "", err
	}
	var rows [][]any
	for _, a := range list {
		if at := archivedAt[a.ID]; a.Archived && (at == nil || dates.Format(at.Time()) <= date) {
			continue
		}
		// Without anything recorded by then, 0.00 would be a claim Kept cannot make.
		// The opening balance also holds on the evening before its date.
		unknown := !withSnapshot.Has(a.ID) && a.Holdings == nil && a.Balance == a.CashBalance
		if a.OpeningDate == nil {
			unknown = unknown && a.OpeningBalance == 0 && !withPayment.Has(a.ID)
		} else {
			unknown = unknown && *a.OpeningDate > dates.AddDays(date, 1)
		}
		var institution *string
		if a.Institution != nil {
			institution = &a.Institution.Name
		}
		var balance, shareBalance, note any
		switch {
		case unknown:
			note = "No balance recorded for this date"
		default:
			balance, shareBalance = CsvAmount(a.Balance, a.Currency), CsvAmount(a.ShareBalance, a.Currency)
			if a.Holdings != nil && a.Holdings.Estimated {
				note = "Estimated: an exchange rate is missing"
			}
		}
		rows = append(rows, []any{date, a.Name, institution, accountTypeLabels[a.Type], a.IBAN, balance, a.Currency,
			CsvNumber{money.ShareToInput(a.ShareBps)}, shareBalance, note})
	}
	return ToCsv([]string{"Date", "Account", "Bank or provider", "Type", "IBAN", "Balance", "Currency", "Your share (%)",
		"Your share of the balance", "Note"}, rows, locale), nil
}

func deductionsCsv(ctx context.Context, userID string, summary *tax.DeductionSummary, accountNames map[string]string, locale string) (string, error) {
	categories, err := ledger.ListCategories(ctx, userID)
	if err != nil {
		return "", err
	}
	categoryNames := map[string]string{}
	for _, c := range categories {
		categoryNames[c.ID] = c.Name
	}
	var lines []tax.ExcludedLine
	for _, t := range summary.Totals {
		for _, line := range t.Lines {
			lines = append(lines, tax.ExcludedLine{DeductionLine: line, Type: t.Type})
		}
	}
	lines = append(lines, summary.Excluded...)
	slices.SortStableFunc(lines, func(a, b tax.ExcludedLine) int { return js.Compare(a.Date, b.Date) })
	rows := make([][]any, len(lines))
	for i, line := range lines {
		var account, category any
		if name, ok := accountNames[line.AccountID]; ok {
			account = name
		}
		if line.CategoryID != nil {
			if name, ok := categoryNames[*line.CategoryID]; ok {
				category = name
			}
		}
		rows[i] = []any{line.Date, tax.DeductionLabels[line.Type], line.Label, account, category,
			CsvAmount(line.Amount, line.Currency), line.Currency, yesNo(!line.Excluded)}
	}
	return ToCsv([]string{"Date", "Deduction", "Payee", "Account", "Category", "Amount", "Currency", "Counted"}, rows, locale), nil
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

func pillar3aCsv(ctx context.Context, userID string, summary *tax.DeductionSummary, accountNames map[string]string, locale string) (string, error) {
	contributions, err := pillar3a.ListContributions(ctx, userID, pillar3a.ListOptions{Year: &summary.Year})
	if err != nil {
		return "", err
	}
	leftOut := jsonx.Set{}
	for _, line := range summary.Excluded {
		leftOut.Add(line.Key)
	}
	var rows [][]any
	for _, c := range slices.Backward(contributions) {
		var account, paidFrom any
		if name, ok := accountNames[c.AccountID]; ok {
			account = name
		}
		if c.PaidFromAccountID != nil {
			if name, ok := accountNames[*c.PaidFromAccountID]; ok {
				paidFrom = name
			}
		}
		kind := "Ordinary"
		if c.Kind == "buy_in" {
			kind = "Buy-in"
		}
		gaps := make([]string, len(c.GapYears))
		for i, y := range c.GapYears {
			gaps[i] = strconv.Itoa(y)
		}
		rows = append(rows, []any{c.Date, c.PortfolioName, account, paidFrom, kind, strings.Join(gaps, ", "),
			CsvAmount(c.Amount, pillar3a.Currency), pillar3a.Currency, c.Note, yesNo(!leftOut.Has(c.Key))})
	}
	return ToCsv([]string{"Date", "Portfolio", "Account", "Paid from", "Kind", "Buy-in for", "Amount", "Currency", "Note",
		"Counted"}, rows, locale), nil
}

// report is a report as the Taxes page offers it; nil when the year has nothing
// for it.
func report(ctx context.Context, userID, kind string, year int, today string) ([]byte, error) {
	built, err := reports.BuildReport(ctx, userID, kind, reports.Params{Year: new(strconv.Itoa(year))}, today)
	if errs.Is(err, errs.NotFoundCode) {
		return nil, nil
	}
	return built.Bytes, err
}

func section(title string, lines []string) []string {
	if len(lines) == 0 {
		return nil
	}
	out := []string{"", title}
	for _, line := range lines {
		out = append(out, "- "+line)
	}
	return out
}

type YearEndOptions struct {
	// Today is "" for the current date.
	Today string
	// MaxDocumentBytes is 0 for MaxFolderDocumentBytes.
	MaxDocumentBytes int64
}

type YearEnd struct {
	FileName string
	// Write streams the ZIP.
	Write func(w io.Writer) error
}

// YearEndFolder is everything of one tax year in a ZIP. Reports and tables are
// built up front; the documents are read one by one while the download runs, and
// README.txt comes last so that it can name the ones that could not be read.
func YearEndFolder(ctx context.Context, userID string, year int, options YearEndOptions) (*YearEnd, error) {
	today := options.Today
	if today == "" {
		today = clock.Today()
	}
	maxBytes := options.MaxDocumentBytes
	if maxBytes == 0 {
		maxBytes = MaxFolderDocumentBytes
	}
	y := strconv.Itoa(year)
	end := y + "-12-31"
	balanceDate := min(today, end)
	prefs, err := preferences.Get(ctx, userID)
	if err != nil {
		return nil, err
	}
	summary, err := tax.Deductions(ctx, userID, year)
	if err != nil {
		return nil, err
	}
	names, err := ledger.ListAccountNames(ctx, userID)
	if err != nil {
		return nil, err
	}
	accountNames := map[string]string{}
	for _, a := range names {
		accountNames[a.ID] = a.Name
	}

	type file struct {
		name string
		data []byte
	}
	var files []file
	var contents, notes []string
	add := func(name, about string, data []byte) {
		files = append(files, file{name, data})
		contents = append(contents, name+": "+about)
	}

	taxPayments, err := report(ctx, userID, "tax", year, today)
	if err != nil {
		return nil, err
	}
	if taxPayments != nil {
		add("tax-payments-"+y+".pdf", "tax payments and what the tax office counted", taxPayments)
	} else {
		notes = append(notes, "There is no tax payments report: nothing is recorded for "+y+".")
	}
	deductions, err := report(ctx, userID, "tax-deductions", year, today)
	if err != nil {
		return nil, err
	}
	add("deductions-"+y+".pdf", "deductions by type", deductions)
	table, err := deductionsCsv(ctx, userID, summary, accountNames, prefs.Locale)
	if err != nil {
		return nil, err
	}
	add("deductions-"+y+".csv", "the deductions, one row per payment or part of a split payment", []byte(table))
	if table, err = balancesCsv(ctx, userID, balanceDate, prefs.Locale); err != nil {
		return nil, err
	}
	add("balances-"+balanceDate+".csv", "the balance of each account on "+balanceDate, []byte(table))
	if table, err = pillar3aCsv(ctx, userID, summary, accountNames, prefs.Locale); err != nil {
		return nil, err
	}
	add("pillar-3a-"+y+".csv", "contributions to pillar 3a", []byte(table))
	if today <= end {
		notes = append(notes, y+" is not over: balances are as of "+balanceDate+".")
	}

	deductible := jsonx.Set{}
	for _, t := range summary.Totals {
		for _, line := range t.Lines {
			if line.TransactionID != nil {
				deductible.Add(*line.TransactionID)
			}
		}
	}
	found, err := YearDocuments(ctx, userID, int64(year), deductible)
	if err != nil {
		return nil, err
	}
	paymentLines, err := tax.PaymentLines(ctx, userID, int64(year))
	if err != nil {
		return nil, err
	}
	payments := maps.Clone(deductible)
	for _, line := range paymentLines {
		payments.Add(line.ID)
	}
	filed := jsonx.Set{}
	for _, d := range found.Documents {
		filed.Add(d.DocumentID)
	}
	receipts, err := YearReceipts(ctx, userID, payments.Sorted(), filed)
	if err != nil {
		return nil, err
	}

	var included []YearDocument
	var tooMuch []string
	var size int64
	for _, document := range append(slices.Clone(found.Documents), receipts...) {
		if size+document.Size > maxBytes {
			tooMuch = append(tooMuch, document.Path)
			continue
		}
		size += document.Size
		included = append(included, document)
	}

	write := func(w io.Writer) error {
		archive := newZip(w)
		for _, f := range files {
			if err := archive.add(f.name, f.data, false); err != nil {
				return err
			}
		}
		var unreadable []string
		for _, document := range included {
			read, err := bills.ReadDocument(ctx, userID, document.DocumentID)
			if err != nil {
				log.Printf("year-end folder: a document could not be read: %s", errs.Describe(err))
				unreadable = append(unreadable, document.Path)
				continue
			}
			if err := archive.add(document.Path, read.Bytes, true); err != nil {
				return err
			}
		}
		readme := []string{"Year-end folder " + y, "Made by Kept on " + today + "."}
		read := func(folder string) (n int) {
			for _, d := range included {
				if strings.HasPrefix(d.Path, folder) && !slices.Contains(unreadable, d.Path) {
					n++
				}
			}
			return n
		}
		listed := append(slices.Clone(contents), "documents: "+strconv.Itoa(read("documents/"))+" from bills for tax payments or deductions")
		if n := read("receipts/"); n > 0 {
			listed = append(listed, "receipts: "+strconv.Itoa(n)+" attached to those payments")
		}
		readme = append(readme, section("In this folder", listed)...)
		readme = append(readme, section("Notes", notes)...)
		readme = append(readme, section("Missing: these documents could not be read", unreadable)...)
		megabytes := strconv.FormatInt(int64(js.Round(float64(maxBytes)/(1<<20))), 10)
		readme = append(readme, section("Missing: the folder holds at most "+megabytes+" MB of documents", tooMuch)...)
		readme = append(readme, section("Bills without a document in Kept", found.WithoutDocument)...)
		if err := archive.add("README.txt", []byte(strings.Join(readme, "\r\n")+"\r\n"), false); err != nil {
			return err
		}
		return archive.close()
	}
	return &YearEnd{FileName: "kept-year-end-" + y + "-" + today + ".zip", Write: write}, nil
}
