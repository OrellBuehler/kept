package imports

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/balances"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/importers"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/manualmatch"
	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/transfers"
)

// The statuses of a row. replaces_mirror is a new row that takes over a mirrored
// transaction created from a transfer on another account (same amount, within
// five days); it is imported like a new row. replaces_manual is a payment the
// user already added by hand; the import updates that payment instead of adding
// a second one.
const (
	StatusNew             = "new"
	StatusReplacesMirror  = "replaces_mirror"
	StatusReplacesManual  = "replaces_manual"
	StatusDuplicate       = "duplicate"
	StatusDuplicateInFile = "duplicate_in_file"
)

// IsImported tells the statuses that are imported.
func IsImported(status string) bool {
	return status == StatusNew || status == StatusReplacesMirror || status == StatusReplacesManual
}

type PreviewRow struct {
	// Index is the 1-based position in the file's transaction list.
	Index  int    `json:"index"`
	Status string `json:"status"`
	// MatchedBy says why a duplicate row counts as imported: its current id
	// ("id"), or only an id earlier versions derived ("legacy_id").
	MatchedBy *string `json:"matchedBy"`
	// MirrorID is the mirrored transaction a replaces_mirror row takes over.
	MirrorID *string `json:"mirrorId"`
	// ManualID is the payment added by hand of a replaces_manual row.
	ManualID *string `json:"manualId"`
	// Tx points into the parsed statement, which is shared and never changed.
	Tx *importers.NormalizedTransaction `json:"tx"`
}

// ManualMatch is a row of the file next to the payment the user added by hand for it.
type ManualMatch struct {
	Index  int                              `json:"index"`
	Tx     *importers.NormalizedTransaction `json:"tx"`
	Manual ManualPayment                    `json:"manual"`
}

type StatementSummary struct {
	AccountIban    *string                      `json:"accountIban"`
	Currency       string                       `json:"currency"`
	FromDate       *string                      `json:"fromDate"`
	ToDate         *string                      `json:"toDate"`
	OpeningBalance *importers.NormalizedBalance `json:"openingBalance"`
	ClosingBalance *importers.NormalizedBalance `json:"closingBalance"`
}

type PreviewAccount struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Currency string  `json:"currency"`
	IBAN     *string `json:"iban"`
}

// Counts: New counts every row that will be imported, replacements included.
type Counts struct {
	New            int `json:"new"`
	ReplacesMirror int `json:"replacesMirror"`
	ReplacesManual int `json:"replacesManual"`
	Duplicate      int `json:"duplicate"`
	Total          int `json:"total"`
}

type BalanceWarning struct {
	// Code is opening_mismatch or closing_mismatch.
	Code         string `json:"code"`
	Date         string `json:"date"`
	FileAmount   int64  `json:"fileAmount"`
	LedgerAmount int64  `json:"ledgerAmount"`
	Currency     string `json:"currency"`
}

type Preview struct {
	PendingID string            `json:"pendingId"`
	Account   PreviewAccount    `json:"account"`
	Format    string            `json:"format"`
	FileName  string            `json:"fileName"`
	Statement *StatementSummary `json:"statement"`
	Rows      []PreviewRow      `json:"rows"`
	// ManualMatches is every replaces_manual row, for the user to check.
	ManualMatches []ManualMatch `json:"manualMatches"`
	Counts        Counts        `json:"counts"`
	Warnings      []string      `json:"warnings"`
	// BalanceWarnings keep their amounts so display preferences apply.
	BalanceWarnings []BalanceWarning `json:"balanceWarnings"`
	Errors          []string         `json:"errors"`
	// AlreadyImportedAt is when this exact file was last imported into this account.
	AlreadyImportedAt *int64 `json:"alreadyImportedAt"`
}

const (
	TradesMoveCashMessage = "Turn off 'Trades move cash' for this account before importing statements: the statement already contains the trade bookings."
	MappingRequired       = "mapping_required"
)

type PreviewOptions struct {
	// Profile overrides the account's saved mapping (csv and xlsx only).
	Profile *importers.CsvMappingProfile `json:"profile"`
}

// statementPeriod is the declared period, or the first and last booking date
// when the file declares none.
func statementPeriod(s *importers.NormalizedStatement) (from, to *string) {
	from, to = s.FromDate, s.ToDate
	if len(s.Transactions) == 0 {
		return from, to
	}
	first, last := s.Transactions[0].BookingDate, s.Transactions[0].BookingDate
	for _, t := range s.Transactions {
		first, last = min(first, t.BookingDate), max(last, t.BookingDate)
	}
	if from == nil {
		from = &first
	}
	if to == nil {
		to = &last
	}
	return from, to
}

func mergeStatements(list []importers.NormalizedStatement) *importers.NormalizedStatement {
	merged := list[0]
	if len(list) == 1 {
		return &merged
	}
	var opening, closing *importers.NormalizedBalance
	var from, to *string
	total := 0
	for i := range list {
		s := &list[i]
		total += len(s.Transactions)
		if o := s.OpeningBalance; o != nil && (opening == nil || o.Date < opening.Date) {
			opening = o
		}
		// On the same date the statement later in the file closes the period (multi-page MT940).
		if c := s.ClosingBalance; c != nil && (closing == nil || c.Date >= closing.Date) {
			closing = c
		}
		if s.FromDate != nil && (from == nil || *s.FromDate < *from) {
			from = s.FromDate
		}
		if s.ToDate != nil && (to == nil || *s.ToDate > *to) {
			to = s.ToDate
		}
	}
	merged.FromDate, merged.ToDate = from, to
	merged.OpeningBalance, merged.ClosingBalance = opening, closing
	merged.Transactions = make([]importers.NormalizedTransaction, 0, total)
	for _, s := range list {
		merged.Transactions = append(merged.Transactions, s.Transactions...)
	}
	return &merged
}

type selection struct {
	statement *importers.NormalizedStatement
	warnings  []string
	errors    []string
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func selectStatement(statements []importers.NormalizedStatement, account *ledger.AccountView) selection {
	accountIban := iban.Normalize(text(account.IBAN))
	var matching []importers.NormalizedStatement
	for _, s := range statements {
		if accountIban != "" && text(s.AccountIban) != "" && iban.Normalize(*s.AccountIban) == accountIban {
			matching = append(matching, s)
		}
	}
	if len(matching) > 0 {
		return selection{statement: mergeStatements(matching)}
	}
	// One account in the whole file (all pages share an IBAN, or a local account
	// number when there is no IBAN): merge its statements.
	identities := jsonx.Set{}
	for _, s := range statements {
		if text(s.AccountIban) != "" {
			identities.Add(iban.Normalize(*s.AccountIban))
		} else {
			identities.Add("other:" + text(s.AccountOtherID))
		}
	}
	if len(identities) == 1 {
		only := mergeStatements(statements)
		if text(only.AccountIban) != "" && accountIban != "" {
			return selection{errors: []string{fmt.Sprintf("The statement is for a different IBAN (%s) than this account (%s).",
				iban.Mask(*only.AccountIban), iban.Mask(accountIban))}}
		}
		warning := "This account has no IBAN, so the statement's account could not be verified."
		if text(only.AccountIban) == "" {
			warning = "The statement does not name an account IBAN, so it cannot be checked against this account."
		}
		return selection{statement: only, warnings: []string{warning}}
	}
	listed := make([]string, len(statements))
	for i, s := range statements {
		listed[i] = "unknown account"
		if text(s.AccountIban) != "" {
			listed[i] = iban.Mask(*s.AccountIban)
		}
	}
	return selection{errors: []string{fmt.Sprintf("None of the %d statements in this file belongs to this account. The file contains: %s.",
		len(statements), strings.Join(listed, ", "))}}
}

func loadLedger(ctx context.Context, userID, accountID string, excluded jsonx.Set) (balances.Input, error) {
	in, err := balances.LoadInput(ctx, userID, accountID, "", false)
	if err != nil || len(excluded) == 0 {
		return in, err
	}
	type entry struct {
		ID          string `db:"id"`
		BookingDate string `db:"booking_date"`
		Amount      int64  `db:"amount"`
	}
	rows, err := db.All[entry](ctx, "SELECT id, booking_date, amount FROM transactions WHERE user_id = ? AND account_id = ?", userID, accountID)
	if err != nil {
		return in, err
	}
	in.Transactions = make([]balances.Move, 0, len(rows))
	for _, r := range rows {
		if !excluded.Has(r.ID) {
			in.Transactions = append(in.Transactions, balances.Move{Date: r.BookingDate, Amount: r.Amount})
		}
	}
	return in, nil
}

func hasDataBefore(in balances.Input, date string) bool {
	return (in.OpeningDate != nil && *in.OpeningDate < date) ||
		slices.ContainsFunc(in.Snapshots, func(s balances.Snapshot) bool { return s.Date < date }) ||
		slices.ContainsFunc(balances.LedgerMoves(in), func(m balances.Move) bool { return m.Date < date })
}

// AnchoredBalanceAt is the end-of-day ledger balance for a continuity check, or
// nil when nothing anchors the ledger yet (only un-anchored transactions). With
// a snapshot or opening balance on or before date this is the regular ledger
// balance; otherwise it is derived backwards from the earliest later snapshot,
// which is how a file that starts after an earlier import is compared.
func AnchoredBalanceAt(in balances.Input, date string) *int64 {
	anchored := (in.OpeningDate != nil && *in.OpeningDate <= date) ||
		slices.ContainsFunc(in.Snapshots, func(s balances.Snapshot) bool { return s.Date <= date })
	if anchored {
		v := balances.CashAt(in, date)
		return &v
	}
	var later *balances.Snapshot
	for i := range in.Snapshots {
		s := &in.Snapshots[i]
		if s.Date <= date {
			continue
		}
		if later == nil || s.Date < later.Date || (s.Date == later.Date && s.Source == "manual" && later.Source != "manual") {
			later = s
		}
	}
	if later == nil {
		return nil
	}
	v := later.Amount
	for _, m := range balances.LedgerMoves(in) {
		if m.Date > date && m.Date <= later.Date {
			v -= m.Amount
		}
	}
	return &v
}

// BalanceWarningText is the plain-text form, for the import history.
func BalanceWarningText(w BalanceWarning) string {
	const tail = "This usually means a gap between imports or missing payments."
	file, books := money.Format(w.FileAmount, w.Currency), money.Format(w.LedgerAmount, w.Currency)
	if w.Code == "opening_mismatch" {
		return "The file's opening balance (" + file + " on " + w.Date + ") does not match the ledger balance at the end of the previous day (" + books + "). " + tail
	}
	return "After this import the ledger balance on " + w.Date + " would be " + books + ", but the file's closing balance is " + file + ". " + tail
}

func continuityWarnings(in balances.Input, statement *importers.NormalizedStatement, newRows []*importers.NormalizedTransaction, currency string) []BalanceWarning {
	warnings := []BalanceWarning{}
	if opening := statement.OpeningBalance; opening != nil && hasDataBefore(in, opening.Date) {
		if books := AnchoredBalanceAt(in, transfers.ShiftDate(opening.Date, -1)); books != nil && *books != opening.Amount {
			warnings = append(warnings, BalanceWarning{"opening_mismatch", opening.Date, opening.Amount, *books, currency})
		}
	}
	if closing := statement.ClosingBalance; closing != nil {
		after := in
		after.Transactions = slices.Clip(in.Transactions)
		for _, t := range newRows {
			after.Transactions = append(after.Transactions, balances.Move{Date: t.BookingDate, Amount: t.Amount})
		}
		if books := AnchoredBalanceAt(after, closing.Date); books != nil && *books != closing.Amount {
			warnings = append(warnings, BalanceWarning{"closing_mismatch", closing.Date, closing.Amount, *books, currency})
		}
	}
	return warnings
}

func pendingBytes(ctx context.Context, meta PendingMeta) ([]byte, error) {
	file, err := ReadPending(ctx, meta.UserID, meta.ID)
	return file.Bytes, err
}

func parsedStatements(ctx context.Context, meta PendingMeta) ([]importers.NormalizedStatement, error) {
	return Cached(meta, meta.Format, func() ([]importers.NormalizedStatement, error) {
		data, err := pendingBytes(ctx, meta)
		if err != nil {
			return nil, err
		}
		return ParseStatementFile(meta.Format, data)
	})
}

func readTabular(ctx context.Context, meta PendingMeta, profile *importers.CsvMappingProfile) ([][]string, error) {
	variant := "csv:" + profile.Delimiter + ":" + profile.Encoding
	if meta.Format == "xlsx" {
		variant = "xlsx:" + profile.DecimalSeparator
	}
	return Cached(meta, variant, func() ([][]string, error) {
		data, err := pendingBytes(ctx, meta)
		if err != nil {
			return nil, err
		}
		return readRows(meta.Format, data, profile)
	})
}

func parseFile(ctx context.Context, meta PendingMeta, profile *importers.CsvMappingProfile, account *ledger.AccountView) (selection, error) {
	var out selection
	var err error
	switch {
	case IsStatementFormat(meta.Format):
		var statements []importers.NormalizedStatement
		if statements, err = parsedStatements(ctx, meta); err == nil {
			out = selectStatement(statements, account)
		}
	case profile == nil:
		out.errors = []string{MappingRequired}
	default:
		var rows [][]string
		if rows, err = readTabular(ctx, meta, profile); err == nil {
			var statement importers.NormalizedStatement
			if statement, err = importers.ParseTabular(rows, *profile); err == nil {
				out.statement = &statement
			}
		}
	}
	// Importer messages name rows and columns, never cell values.
	var format *importers.FormatError
	if errors.As(err, &format) {
		return selection{errors: []string{format.Message}}, nil
	}
	return out, err
}

func existingExternalIDs(ctx context.Context, userID, accountID string, ids []string) (jsonx.Set, error) {
	found := jsonx.Set{}
	for _, chunk := range db.Chunks(ids, 500) {
		rows, err := db.All[string](ctx, "SELECT external_id FROM transactions WHERE user_id = ? AND account_id = ? AND external_id IN (?)",
			userID, accountID, chunk)
		if err != nil {
			return nil, err
		}
		for _, id := range rows {
			found.Add(id)
		}
	}
	return found, nil
}

// BuildPreview reads the stored file and says what importing it would do.
func BuildPreview(ctx context.Context, userID, pendingID string, options PreviewOptions) (*Preview, error) {
	meta, err := GetPendingMeta(ctx, userID, pendingID)
	if err != nil {
		return nil, err
	}
	account, err := ledger.GetAccount(ctx, userID, meta.AccountID, "")
	if err != nil {
		return nil, err
	}
	out := &Preview{
		PendingID: meta.ID,
		Account:   PreviewAccount{account.ID, account.Name, account.Currency, account.IBAN},
		Format:    meta.Format,
		FileName:  meta.FileName,
	}

	already, err := db.First[db.Instant](ctx, "SELECT created_at FROM imports WHERE user_id = ? AND account_id = ? AND file_sha256 = ? ORDER BY created_at DESC LIMIT 1",
		userID, account.ID, meta.Sha256)
	if err != nil {
		return nil, err
	}
	if already != nil {
		ms := already.Ms()
		out.AlreadyImportedAt = &ms
	}

	var profile *importers.CsvMappingProfile
	if !IsStatementFormat(meta.Format) {
		if profile = options.Profile; profile == nil {
			saved, err := GetCsvProfile(ctx, userID, account.ID)
			if err != nil {
				return nil, err
			}
			if saved != nil {
				profile = &saved.Profile
			}
		}
	}
	selected, err := parseFile(ctx, meta, profile, account)
	if err != nil {
		return nil, err
	}
	out.Warnings = append([]string{}, selected.warnings...)
	out.Errors = append([]string{}, selected.errors...)
	statement := selected.statement
	if statement == nil || len(out.Errors) > 0 {
		return out, nil
	}

	if account.TradesMoveCash {
		out.Errors = append(out.Errors, TradesMoveCashMessage)
	}
	if statement.Currency != "XXX" && statement.Currency != account.Currency {
		out.Errors = append(out.Errors, fmt.Sprintf("The file is in %s, but this account is in %s.", statement.Currency, account.Currency))
	} else if slices.ContainsFunc(statement.Transactions, func(t importers.NormalizedTransaction) bool { return t.Currency != account.Currency }) {
		out.Errors = append(out.Errors, fmt.Sprintf("Some payments are not in the account currency (%s).", account.Currency))
	}

	ids := make([]string, 0, len(statement.Transactions))
	for _, t := range statement.Transactions {
		ids = append(append(ids, t.ExternalID), t.LegacyExternalIDs...)
	}
	existing, err := existingExternalIDs(ctx, userID, account.ID, ids)
	if err != nil {
		return nil, err
	}
	seen := jsonx.Set{}
	rows := make([]PreviewRow, len(statement.Transactions))
	for i := range statement.Transactions {
		t := &statement.Transactions[i]
		row := PreviewRow{Index: i + 1, Status: StatusNew, Tx: t}
		switch {
		case existing.Has(t.ExternalID):
			row.Status, row.MatchedBy = StatusDuplicate, new("id")
		case slices.ContainsFunc(t.LegacyExternalIDs, existing.Has):
			row.Status, row.MatchedBy = StatusDuplicate, new("legacy_id")
		case seen.Has(t.ExternalID):
			row.Status = StatusDuplicateInFile
		}
		seen.Add(t.ExternalID)
		rows[i] = row
	}

	// New rows that take over a mirror: the mirror goes, so it leaves the continuity check.
	var incoming []transfers.IncomingRow
	for _, r := range rows {
		if r.Status == StatusNew {
			incoming = append(incoming, transfers.IncomingRow{
				Key: strconv.Itoa(r.Index), BookingDate: r.Tx.BookingDate, Amount: r.Tx.Amount,
				CounterpartyIBAN: r.Tx.CounterpartyIban, Reference: r.Tx.Reference, Description: r.Tx.Description,
			})
		}
	}
	replacements, err := transfers.FindReplacements(ctx, userID, account.ID, incoming)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		if id, ok := replacements[strconv.Itoa(rows[i].Index)]; ok {
			rows[i].Status, rows[i].MirrorID = StatusReplacesMirror, &id
		}
	}
	// The same for payments the user already added by hand.
	var unmatched []manualmatch.Row
	for _, r := range rows {
		if r.Status == StatusNew {
			unmatched = append(unmatched, statementRow(strconv.Itoa(r.Index), r.Tx))
		}
	}
	manual, err := findManualMatches(ctx, userID, account.ID, unmatched)
	if err != nil {
		return nil, err
	}
	var newRows []*importers.NormalizedTransaction
	for i := range rows {
		r := &rows[i]
		if match, ok := manual[strconv.Itoa(r.Index)]; ok {
			r.Status, r.ManualID = StatusReplacesManual, &match.ID
			out.ManualMatches = append(out.ManualMatches, ManualMatch{r.Index, r.Tx, match})
		}
		if IsImported(r.Status) {
			newRows = append(newRows, r.Tx)
		}
	}
	if len(statement.Transactions) == 0 {
		out.Warnings = append(out.Warnings, "The file contains no payments.")
	}
	if len(out.Errors) == 0 {
		excluded := jsonx.Set{}
		for _, id := range replacements {
			excluded.Add(id)
		}
		for _, m := range out.ManualMatches {
			excluded.Add(m.Manual.ID)
		}
		books, err := loadLedger(ctx, userID, account.ID, excluded)
		if err != nil {
			return nil, err
		}
		out.BalanceWarnings = continuityWarnings(books, statement, newRows, account.Currency)
	}

	from, to := statementPeriod(statement)
	out.Statement = &StatementSummary{statement.AccountIban, statement.Currency, from, to, statement.OpeningBalance, statement.ClosingBalance}
	out.Rows = rows
	out.Counts = Counts{
		New:            len(newRows),
		ReplacesMirror: len(replacements),
		ReplacesManual: len(out.ManualMatches),
		Duplicate:      len(rows) - len(newRows),
		Total:          len(rows),
	}
	return out, nil
}
