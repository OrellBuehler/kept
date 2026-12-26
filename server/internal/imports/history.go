package imports

import (
	"context"
	"encoding/json"
	"log"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/transfers"
)

// View is an import of the history.
type View struct {
	ID                 string  `db:"id" json:"id"`
	AccountID          string  `db:"account_id" json:"accountId"`
	AccountName        string  `db:"account_name" json:"accountName"`
	Currency           string  `db:"currency" json:"currency"`
	Format             string  `db:"format" json:"format"`
	FileName           string  `db:"file_name" json:"fileName"`
	StatementFrom      *string `db:"statement_from" json:"statementFrom"`
	StatementTo        *string `db:"statement_to" json:"statementTo"`
	OpeningBalance     *int64  `db:"opening_balance" json:"openingBalance"`
	OpeningBalanceDate *string `db:"opening_balance_date" json:"openingBalanceDate"`
	ClosingBalance     *int64  `db:"closing_balance" json:"closingBalance"`
	ClosingBalanceDate *string `db:"closing_balance_date" json:"closingBalanceDate"`
	NewCount           int64   `db:"new_count" json:"newCount"`
	DuplicateCount     int64   `db:"duplicate_count" json:"duplicateCount"`
	// Warnings of the import, stored as a JSON list.
	Warnings  []string `json:"warnings"`
	CreatedAt int64    `json:"createdAt"`
}

func selectViews(ctx context.Context, rest string, args ...any) ([]View, error) {
	type row struct {
		View
		Stored  string     `db:"warnings"`
		Created db.Instant `db:"created_at"`
	}
	rows, err := db.All[row](ctx, `SELECT i.id, i.account_id, a.name AS account_name, a.currency, i.format, i.file_name, i.statement_from,
		i.statement_to, i.opening_balance, i.opening_balance_date, i.closing_balance, i.closing_balance_date, i.new_count,
		i.duplicate_count, i.warnings, i.created_at FROM imports i JOIN accounts a ON a.id = i.account_id WHERE `+rest, args...)
	if err != nil {
		return nil, err
	}
	out := make([]View, len(rows))
	for i, r := range rows {
		v := r.View
		v.CreatedAt = r.Created.Ms()
		var parsed any
		if err := json.Unmarshal([]byte(r.Stored), &parsed); err != nil {
			log.Printf("import %s has unreadable warnings", v.ID)
		}
		list, _ := parsed.([]any)
		for _, w := range list {
			if s, ok := w.(string); ok {
				v.Warnings = append(v.Warnings, s)
			}
		}
		out[i] = v
	}
	return out, nil
}

// ListImports are the imports of one account, newest first.
func ListImports(ctx context.Context, userID, accountID string) ([]View, error) {
	if _, err := ledger.GetAccount(ctx, userID, accountID, ""); err != nil {
		return nil, err
	}
	return selectViews(ctx, "i.user_id = ? AND i.account_id = ? ORDER BY i.created_at DESC, i.id DESC", userID, accountID)
}

// ListRecentImports are the latest imports across all of the user's accounts,
// newest first; limit 0 means 10.
func ListRecentImports(ctx context.Context, userID string, limit int) ([]View, error) {
	if limit == 0 {
		limit = 10
	}
	return selectViews(ctx, "i.user_id = ? ORDER BY i.created_at DESC, i.id DESC LIMIT ?", userID, limit)
}

// Impact is what undoing an import would touch.
type Impact struct {
	Transactions    int `json:"transactions"`
	Categorized     int `json:"categorized"`
	Notes           int `json:"notes"`
	TaxYears        int `json:"taxYears"`
	DeductionYears  int `json:"deductionYears"`
	BillAllocations int `json:"billAllocations"`
	Pillar3a        int `json:"pillar3a"`
	TransferLinks   int `json:"transferLinks"`
	Mirrors         int `json:"mirrors"`
	// Restored are payments added by hand that the import confirmed: they stay,
	// as they were added.
	Restored     int `json:"restored"`
	WithReceipts int `json:"withReceipts"`
}

// HasImportImpact tells whether undoing loses more than the payments themselves.
func HasImportImpact(i Impact) bool {
	return max(i.Categorized, i.Notes, i.TaxYears, i.DeductionYears, i.BillAllocations, i.Pillar3a, i.TransferLinks, i.Mirrors, i.WithReceipts) > 0
}

// GetImportImpacts tells what undoing each of the user's imports would touch, in
// a constant number of grouped queries. Ids that are not the user's own imports
// are left out of the result.
func GetImportImpacts(ctx context.Context, userID string, importIDs []string) (map[string]*Impact, error) {
	result := map[string]*Impact{}
	if len(importIDs) == 0 {
		return result, nil
	}
	ids, err := db.All[string](ctx, "SELECT id FROM imports WHERE user_id = ? AND id IN (?)", userID, importIDs)
	if err != nil || len(ids) == 0 {
		return result, err
	}
	for _, id := range ids {
		result[id] = &Impact{}
	}

	const imported = "t.user_id = ? AND t.import_id IN (?)"
	// Payments added by hand survive the undo with everything on them.
	const mine = imported + " AND t.manual_original IS NULL"

	type counted struct {
		ImportID string `db:"import_id"`
		N        int    `db:"n"`
	}
	count := func(set func(*Impact, int), query string, args ...any) error {
		rows, err := db.All[counted](ctx, query+" GROUP BY t.import_id", args...)
		for _, r := range rows {
			set(result[r.ImportID], r.N)
		}
		return err
	}

	if err := count(func(i *Impact, n int) { i.Restored = n },
		"SELECT t.import_id, count(*) AS n FROM transactions t WHERE "+imported+" AND t.manual_original IS NOT NULL", userID, ids); err != nil {
		return nil, err
	}

	type own struct {
		ImportID       string `db:"import_id"`
		Transactions   int    `db:"transactions"`
		Categorized    int    `db:"categorized"`
		Notes          int    `db:"notes"`
		TaxYears       int    `db:"tax_years"`
		DeductionYears int    `db:"deduction_years"`
	}
	rows, err := db.All[own](ctx, `SELECT t.import_id, count(*) AS transactions, count(t.category_id) AS categorized,
		count(CASE WHEN trim(coalesce(t.note, '')) <> '' THEN 1 END) AS notes, count(t.tax_year) AS tax_years,
		count(t.deduction_year) AS deduction_years FROM transactions t WHERE `+mine+" GROUP BY t.import_id", userID, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		i := result[r.ImportID]
		i.Transactions, i.Categorized, i.Notes, i.TaxYears, i.DeductionYears = r.Transactions, r.Categorized, r.Notes, r.TaxYears, r.DeductionYears
	}

	// A payment filed only through its parts counts as categorized too.
	if err := count(func(i *Impact, n int) { i.Categorized += n },
		`SELECT t.import_id, count(DISTINCT x.transaction_id) AS n FROM transaction_splits x
			JOIN transactions t ON t.id = x.transaction_id WHERE x.user_id = ? AND `+mine+" AND t.category_id IS NULL AND x.category_id IS NOT NULL", userID, userID, ids); err != nil {
		return nil, err
	}
	if err := count(func(i *Impact, n int) { i.BillAllocations = n },
		`SELECT t.import_id, count(DISTINCT x.transaction_id) AS n FROM bill_allocations x
			JOIN transactions t ON t.id = x.transaction_id WHERE x.user_id = ? AND `+mine, userID, userID, ids); err != nil {
		return nil, err
	}
	if err := count(func(i *Impact, n int) { i.Pillar3a = n },
		`SELECT t.import_id, count(DISTINCT x.transaction_id) AS n FROM pillar_3a_contributions x
			JOIN transactions t ON t.id = x.transaction_id WHERE x.user_id = ? AND `+mine, userID, userID, ids); err != nil {
		return nil, err
	}
	if err := count(func(i *Impact, n int) { i.WithReceipts = n },
		`SELECT t.import_id, count(DISTINCT x.transaction_id) AS n FROM transaction_documents x
			JOIN transactions t ON t.id = x.transaction_id WHERE x.user_id = ? AND `+mine, userID, userID, ids); err != nil {
		return nil, err
	}
	if err := count(func(i *Impact, n int) { i.TransferLinks = n },
		`SELECT t.import_id, count(DISTINCT x.id) AS n FROM transfers x
			JOIN transactions t ON t.id = x.out_transaction_id OR t.id = x.in_transaction_id WHERE x.user_id = ? AND `+mine, userID, userID, ids); err != nil {
		return nil, err
	}
	if err := count(func(i *Impact, n int) { i.Mirrors = n },
		`SELECT t.import_id, count(*) AS n FROM transactions m
			JOIN transactions t ON t.id = m.mirror_of_id WHERE m.user_id = ? AND `+mine, userID, userID, ids); err != nil {
		return nil, err
	}
	return result, nil
}

func GetImportImpact(ctx context.Context, userID, importID string) (*Impact, error) {
	impacts, err := GetImportImpacts(ctx, userID, []string{importID})
	if err != nil {
		return nil, err
	}
	if impacts[importID] == nil {
		return nil, errs.NotFound("Import")
	}
	return impacts[importID], nil
}

type UndoResult struct {
	AccountID           string `json:"accountId"`
	RemovedTransactions int    `json:"removedTransactions"`
	RestoredManual      int    `json:"restoredManual"`
}

// UndoImport removes an import. Transactions belong to the import that first
// inserted them (later files that contained them only counted them as
// duplicates), so undoing that import removes them even if a newer import also
// covered them. Snapshots still pointing at the import go with it (foreign key
// cascade); snapshots that a newer import re-pointed to itself stay. When the
// removed import's closing snapshot disappears, it is restored from the latest
// remaining import of the account with the same closing date, so balance anchors
// survive. Bill allocations that reference the removed transactions cascade as
// well, and their bills are announced. Mirrors created from the removed rows go
// with them; mirrors that the removed rows had replaced come back when the
// account is filled from transfers. Payments the import had taken over from the
// user are added by hand again, with their links. accountID, unless "", must be
// the import's account.
func UndoImport(ctx context.Context, userID, importID, accountID string) (*UndoResult, error) {
	return db.TxValue(ctx, locks.Ledger(userID), func(ctx context.Context) (*UndoResult, error) {
		type imported struct {
			AccountID   string  `db:"account_id"`
			NewCount    int     `db:"new_count"`
			ClosingDate *string `db:"closing_balance_date"`
		}
		found, err := db.First[imported](ctx, "SELECT account_id, new_count, closing_balance_date FROM imports WHERE id = ? AND user_id = ? LIMIT 1", importID, userID)
		if err != nil {
			return nil, err
		}
		if found == nil || (accountID != "" && found.AccountID != accountID) {
			return nil, errs.NotFound("Import")
		}
		restored, err := restoreManual(ctx, userID, importID)
		if err != nil {
			return nil, err
		}
		// The removed rows take their bill allocations with them (cascade).
		billIDs, err := ledger.BillsAllocatedIn(ctx, userID, "t.import_id = ?", importID)
		if err != nil {
			return nil, err
		}
		if _, err := db.Delete(ctx, "imports", "id = ? AND user_id = ?", importID, userID); err != nil {
			return nil, err
		}
		ledger.AnnounceBills(ctx, userID, billIDs)

		if found.ClosingDate != nil {
			if err := restoreSnapshot(ctx, userID, found.AccountID, *found.ClosingDate); err != nil {
				return nil, err
			}
		}
		if _, err := transfers.ResyncMoved(ctx, userID, restored); err != nil {
			return nil, err
		}
		// Real rows that had replaced mirrors are gone: the transfers they stood for are mirrored again.
		ids := make([]string, len(restored))
		for i, r := range restored {
			ids[i] = r.ID
		}
		if _, err := transfers.LinkTransfersInTx(ctx, userID, transfers.LinkScope{TargetAccountID: found.AccountID, TransactionIDs: ids}); err != nil {
			return nil, err
		}
		removed := found.NewCount - len(restored)
		before := audit.Snapshot{"accountId": found.AccountID, "removedTransactions": removed}
		if len(restored) > 0 {
			before["restoredManual"] = len(restored)
		}
		if _, err := audit.Record(ctx, audit.Entry{
			UserID: userID, Action: "import.undo", EntityID: importID, Summary: new("Import undone"), Before: before,
		}); err != nil {
			return nil, err
		}
		return &UndoResult{found.AccountID, removed, len(restored)}, nil
	})
}

// restoreSnapshot gives a date its closing balance back from the latest remaining
// import that states one.
func restoreSnapshot(ctx context.Context, userID, accountID, date string) error {
	present, err := db.First[string](ctx, "SELECT id FROM balance_snapshots WHERE account_id = ? AND date = ? AND source = 'import' LIMIT 1", accountID, date)
	if err != nil || present != nil {
		return err
	}
	type heir struct {
		ID     string `db:"id"`
		Amount int64  `db:"closing_balance"`
	}
	next, err := db.First[heir](ctx, `SELECT id, closing_balance FROM imports WHERE user_id = ? AND account_id = ? AND closing_balance_date = ?
		AND closing_balance IS NOT NULL ORDER BY created_at DESC, id DESC LIMIT 1`, userID, accountID, date)
	if err != nil || next == nil {
		return err
	}
	// A snapshot another writer just made is the state we want.
	_, err = db.InsertOn(ctx, "balance_snapshots", db.Values{
		"user_id": userID, "account_id": accountID, "import_id": next.ID, "source": "import", "date": date, "amount": next.Amount,
	}, "ON CONFLICT DO NOTHING")
	return err
}
