package imports

import (
	"context"
	"log"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/importers"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/manualmatch"
	"github.com/OrellBuehler/kept/server/internal/transfers"
)

// ErrPreviewStale: the account changed between building the preview and writing
// it; a fresh preview may succeed.
var ErrPreviewStale = errs.New(errs.Conflict, "The account changed since the preview was built. Please review the upload again.")

// ImportTransfers are the transfers between the user's own accounts that an import linked.
type ImportTransfers struct {
	// Paired: both sides existed, two real rows linked.
	Paired int `json:"paired"`
	// Mirrored: a counter-transaction was created on another account.
	Mirrored int `json:"mirrored"`
	// Replaced: new rows that took over a mirrored transaction.
	Replaced int `json:"replaced"`
	// NeedsAmount: FX transfers waiting for the received amount.
	NeedsAmount int `json:"needsAmount"`
}

type ConfirmResult struct {
	ImportID       string `json:"importId"`
	AccountID      string `json:"accountId"`
	NewCount       int    `json:"newCount"`
	DuplicateCount int    `json:"duplicateCount"`
	// ReplacedManual, part of NewCount: payments added by hand that the import confirmed.
	ReplacedManual int             `json:"replacedManual"`
	Transfers      ImportTransfers `json:"transfers"`
}

type ConfirmOptions struct {
	Profile *importers.CsvMappingProfile `json:"profile"`
	// Separate holds the payments added by hand that the user said are not the
	// matching row of the file: both are kept.
	Separate []string `json:"separate"`
	// AccountID is that of the preview the user confirmed, "" when unknown; the
	// import is refused when the upload has moved since.
	AccountID string `json:"accountId"`
}

const insertChunk = 500

func categorize(rules []ledger.CategoryRule, t *importers.NormalizedTransaction) *string {
	return ledger.Categorize(rules, ledger.RuleSubject{
		Amount: t.Amount, CounterpartyName: t.CounterpartyName, CounterpartyIBAN: t.CounterpartyIban, Description: t.Description,
	})
}

// insertNew adds the rows whose external id the account does not hold yet, and
// returns the ids of those written by external id and in file order.
func insertNew(ctx context.Context, userID, accountID, importID string, rows []*importers.NormalizedTransaction, rules []ledger.CategoryRule) (map[string]string, []string, error) {
	idOf := map[string]string{}
	var written []string
	for chunk := range slices.Chunk(rows, insertChunk) {
		values := make([]db.Values, len(chunk))
		ids := make([]string, len(chunk))
		for i, t := range chunk {
			ids[i] = db.ID()
			values[i] = db.Values{
				"id": ids[i], "user_id": userID, "account_id": accountID, "import_id": importID, "source": "import",
				"external_id": t.ExternalID, "booking_date": t.BookingDate, "value_date": t.ValueDate,
				"amount": t.Amount, "currency": t.Currency,
				"original_amount": t.OriginalAmount, "original_currency": t.OriginalCurrency,
				"counterparty_name": t.CounterpartyName, "counterparty_iban": t.CounterpartyIban,
				"description": t.Description, "reference": t.Reference, "reference_type": t.ReferenceType,
				"reversal": t.Reversal, "category_id": categorize(rules, t),
			}
		}
		if err := db.InsertAll(ctx, "transactions", values, "ON CONFLICT (account_id, external_id) DO NOTHING"); err != nil {
			return nil, nil, err
		}
		stored, err := db.All[string](ctx, "SELECT id FROM transactions WHERE id IN (?)", ids)
		if err != nil {
			return nil, nil, err
		}
		kept := jsonx.NewSet(stored...)
		for i, t := range chunk {
			if kept.Has(ids[i]) {
				idOf[t.ExternalID] = ids[i]
				written = append(written, ids[i])
			}
		}
	}
	return idOf, written, nil
}

// ConfirmImport imports a pending upload in one database transaction. The preview
// is rebuilt from the stored file, so nothing the client sends (counts, rows) is
// trusted; rows that appeared in the ledger meanwhile are skipped by the
// (account, external id) unique index. The pending file is removed afterwards.
func ConfirmImport(ctx context.Context, userID, pendingID string, options ConfirmOptions) (*ConfirmResult, error) {
	preview, err := BuildPreview(ctx, userID, pendingID, PreviewOptions{Profile: options.Profile})
	if err != nil {
		return nil, err
	}
	if options.AccountID != "" && options.AccountID != preview.Account.ID {
		return nil, ErrPreviewStale
	}
	if len(preview.Errors) > 0 {
		return nil, errs.New(errs.Invalid, strings.Join(preview.Errors, " "))
	}
	statement := preview.Statement
	if statement == nil {
		return nil, errs.New(errs.Invalid, "Nothing to import.")
	}

	meta, err := GetPendingMeta(ctx, userID, pendingID)
	if err != nil {
		return nil, err
	}
	accountID := preview.Account.ID
	var newRows []*importers.NormalizedTransaction
	for _, r := range preview.Rows {
		if IsImported(r.Status) {
			newRows = append(newRows, r.Tx)
		}
	}
	rules, err := ledger.LoadRules(ctx, userID)
	if err != nil {
		return nil, err
	}
	separate := jsonx.NewSet(options.Separate...)
	warnings := append([]string{}, preview.Warnings...)
	for _, w := range preview.BalanceWarnings {
		warnings = append(warnings, BalanceWarningText(w))
	}

	result, err := db.TxValue(ctx, locks.Ledger(userID), func(ctx context.Context) (*ConfirmResult, error) {
		// Claiming the upload first makes a concurrent second confirm fail and roll back.
		claimed, err := DeletePendingRowReturningAccount(ctx, userID, pendingID)
		if err != nil {
			return nil, err
		}
		if claimed == nil {
			return nil, errs.NotFound("Upload")
		}
		if *claimed != accountID {
			return nil, ErrPreviewStale
		}
		// Read under the ledger lock, which archiving and deleting the account
		// also take, so neither can commit between this check and the rows below.
		type state struct {
			Archived       bool    `db:"archived"`
			Currency       string  `db:"currency"`
			IBAN           *string `db:"iban"`
			TradesMoveCash bool    `db:"trades_move_cash"`
		}
		account, err := db.First[state](ctx, "SELECT archived, currency, iban, trades_move_cash FROM accounts WHERE user_id = ? AND id = ? LIMIT 1", userID, accountID)
		if err != nil {
			return nil, err
		}
		if account == nil {
			return nil, errs.NotFound("Account")
		}
		if account.Archived {
			return nil, errs.New(errs.Invalid, "This account is archived; unarchive it to import into it.")
		}
		if account.TradesMoveCash {
			return nil, errs.New(errs.Invalid, TradesMoveCashMessage)
		}
		// The preview was built outside the lock; what it validated must still hold.
		// Only statement files (camt, MT940) are checked against the account IBAN.
		if account.Currency != preview.Account.Currency ||
			(IsStatementFormat(preview.Format) && !equalText(account.IBAN, preview.Account.IBAN)) {
			return nil, ErrPreviewStale
		}
		var openingBalance, closingBalance *int64
		var openingDate, closingDate *string
		if o := statement.OpeningBalance; o != nil {
			openingBalance, openingDate = &o.Amount, &o.Date
		}
		closing := statement.ClosingBalance
		if closing != nil {
			closingBalance, closingDate = &closing.Amount, &closing.Date
		}
		importID, err := db.Insert(ctx, "imports", db.Values{
			"user_id": userID, "account_id": accountID, "format": preview.Format, "file_name": preview.FileName,
			"file_sha256": meta.Sha256, "statement_from": statement.FromDate, "statement_to": statement.ToDate,
			"opening_balance": openingBalance, "opening_balance_date": openingDate,
			"closing_balance": closingBalance, "closing_balance_date": closingDate,
			"new_count": len(newRows), "duplicate_count": preview.Counts.Duplicate,
			"warnings": jsonx.MarshalString(warnings),
		})
		if err != nil {
			return nil, err
		}

		// Mirrors and payments added by hand are matched again under the lock: one
		// may have appeared (or gone) since the preview, as may the rows themselves.
		externalIDs := make([]string, len(newRows))
		for i, t := range newRows {
			externalIDs[i] = t.ExternalID
		}
		present, err := existingExternalIDs(ctx, userID, accountID, externalIDs)
		if err != nil {
			return nil, err
		}
		var incoming []*importers.NormalizedTransaction
		var candidates []transfers.IncomingRow
		for _, t := range newRows {
			if present.Has(t.ExternalID) {
				continue
			}
			incoming = append(incoming, t)
			candidates = append(candidates, transfers.IncomingRow{
				Key: t.ExternalID, BookingDate: t.BookingDate, Amount: t.Amount,
				CounterpartyIBAN: t.CounterpartyIban, Reference: t.Reference, Description: t.Description,
			})
		}
		mirrors, err := transfers.FindReplacements(ctx, userID, accountID, candidates)
		if err != nil {
			return nil, err
		}
		var unmirrored []manualmatch.Row
		for _, t := range incoming {
			if _, ok := mirrors[t.ExternalID]; !ok {
				unmirrored = append(unmirrored, statementRow(t.ExternalID, t))
			}
		}
		manual, err := findManualMatches(ctx, userID, accountID, unmirrored)
		if err != nil {
			return nil, err
		}
		var matched []string
		for _, m := range manual {
			matched = append(matched, m.ID)
		}
		if err := locks.TransactionRows(ctx, userID, matched); err != nil {
			return nil, err
		}
		takenOver := jsonx.Set{}
		var moved []transfers.MovedPayment
		for _, t := range incoming {
			match, ok := manual[t.ExternalID]
			if !ok || separate.Has(match.ID) {
				continue
			}
			done, err := takeOverManual(ctx, userID, match.ID, importID, t, rules)
			if err != nil {
				return nil, err
			}
			if done != nil {
				takenOver.Add(t.ExternalID)
				moved = append(moved, *done)
			}
		}
		var toInsert []*importers.NormalizedTransaction
		for _, t := range incoming {
			if !takenOver.Has(t.ExternalID) {
				toInsert = append(toInsert, t)
			}
		}

		idOf, written, err := insertNew(ctx, userID, accountID, importID, toInsert, rules)
		if err != nil {
			return nil, err
		}
		inserted := len(written) + len(moved)
		duplicateCount := preview.Counts.Total - inserted
		if inserted != len(newRows) {
			if _, err := db.Update(ctx, "imports", db.Values{"new_count": inserted, "duplicate_count": duplicateCount}, "id = ?", importID); err != nil {
				return nil, err
			}
		}

		if closing != nil {
			// An unchanged amount keeps pointing at the import that first wrote it.
			_, err := db.InsertOn(ctx, "balance_snapshots", db.Values{
				"user_id": userID, "account_id": accountID, "import_id": importID, "source": "import",
				"date": closing.Date, "amount": closing.Amount, "updated_at": clock.Now(),
			}, "ON CONFLICT (account_id, date, source) DO UPDATE SET amount = excluded.amount, import_id = excluded.import_id, "+
				"updated_at = excluded.updated_at WHERE balance_snapshots.amount != excluded.amount")
			if err != nil {
				return nil, err
			}
		}

		// Real rows take over the mirrors they match, then everything new is linked.
		replaced := 0
		for _, t := range toInsert {
			mirrorID, mirrored := mirrors[t.ExternalID]
			id, ok := idOf[t.ExternalID]
			if !mirrored || !ok {
				continue
			}
			done, err := transfers.TakeOverMirror(ctx, userID, mirrorID, id)
			if err != nil {
				return nil, err
			}
			if done {
				replaced++
			}
		}
		linkIDs := slices.Clone(written)
		for _, m := range moved {
			linkIDs = append(linkIDs, m.ID)
		}
		var linkDates []string
		for _, t := range incoming {
			if _, ok := idOf[t.ExternalID]; ok || takenOver.Has(t.ExternalID) {
				linkDates = append(linkDates, t.BookingDate)
			}
		}
		linked, err := transfers.LinkAfterWrite(ctx, userID, accountID, linkIDs, linkDates)
		if err != nil {
			return nil, err
		}
		// An existing mirror follows its source's new date and text.
		again, err := transfers.ResyncMoved(ctx, userID, moved)
		if err != nil {
			return nil, err
		}
		// One entry for the whole import; its rows are undone with UndoImport.
		after := audit.Snapshot{
			"accountId": accountID, "format": preview.Format, "fileName": preview.FileName,
			"statementFrom": statement.FromDate, "statementTo": statement.ToDate,
			"newCount": inserted, "duplicateCount": duplicateCount,
		}
		if len(moved) > 0 {
			after["replacedManual"] = len(moved)
		}
		if _, err := audit.Record(ctx, audit.Entry{
			UserID: userID, Action: "import.confirm", EntityID: importID, Summary: new(preview.Format + " import"), After: after,
		}); err != nil {
			return nil, err
		}
		return &ConfirmResult{
			ImportID:       importID,
			AccountID:      accountID,
			NewCount:       inserted,
			DuplicateCount: duplicateCount,
			ReplacedManual: len(moved),
			Transfers: ImportTransfers{
				Paired:      linked.Paired + again.Paired,
				Mirrored:    linked.Mirrored + again.Mirrored,
				Replaced:    replaced,
				NeedsAmount: linked.NeedsAmount,
			},
		}, nil
	})
	if err != nil {
		return nil, err
	}

	if err := DeletePendingBlob(ctx, userID, pendingID); err != nil {
		// The import is committed; the orphan sweep removes a leftover file.
		log.Printf("could not delete pending import file %s: %s", pendingID, errs.Describe(err))
	}
	return result, nil
}
