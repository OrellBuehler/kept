package ledger

import (
	"context"
	"fmt"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/transfers"
)

// Parts a payment can be split into, besides what stays under its own category.
const (
	MaxSplitParts = 20
	MaxSplitNote  = 100
)

type SplitView struct {
	ID           string  `db:"id" json:"id"`
	CategoryID   *string `db:"category_id" json:"categoryId"`
	CategoryName *string `db:"category_name" json:"categoryName"`
	// Amount has the sign of the payment.
	Amount int64   `db:"amount" json:"amount"`
	Note   *string `db:"note" json:"note"`
}

// CategoryPart is an amount of one payment under one category: a part, or (SplitID nil) the rest.
type CategoryPart struct {
	CategoryID *string `json:"categoryId"`
	Amount     int64   `json:"amount"`
	SplitID    *string `json:"splitId"`
}

// LoadSplits is the parts of the user's payments, by payment id and in the order
// they were entered. where is a condition on transactions t; without it, every part.
func LoadSplits(ctx context.Context, userID, where string, args ...any) (map[string][]SplitView, error) {
	type row struct {
		SplitView
		TransactionID string `db:"transaction_id"`
	}
	q := "SELECT s.transaction_id, s.id, s.category_id, c.name AS category_name, s.amount, s.note FROM transaction_splits s" +
		" INNER JOIN transactions t ON t.id = s.transaction_id AND t.user_id = ?" +
		" LEFT JOIN categories c ON c.id = s.category_id AND c.user_id = ? WHERE s.user_id = ?"
	if where != "" {
		q += " AND " + where
	}
	rows, err := db.All[row](ctx, q+" ORDER BY s.seq, s.id", append([]any{userID, userID, userID}, args...)...)
	if err != nil {
		return nil, err
	}
	out := map[string][]SplitView{}
	for _, r := range rows {
		out[r.TransactionID] = append(out[r.TransactionID], r.SplitView)
	}
	return out, nil
}

// SplitsOf is LoadSplits for a set of payments.
func SplitsOf(ctx context.Context, userID string, transactionIDs []string) (map[string][]SplitView, error) {
	out := map[string][]SplitView{}
	for _, chunk := range db.Chunks(transactionIDs, 500) {
		found, err := LoadSplits(ctx, userID, "t.id IN (?)", chunk)
		if err != nil {
			return nil, err
		}
		for id, list := range found {
			out[id] = list
		}
	}
	return out, nil
}

// HasSplit is whether the payment t of the surrounding query has a part s matching condition.
func HasSplit(userID, condition string, args ...any) (string, []any) {
	return "EXISTS (SELECT 1 FROM transaction_splits s WHERE s.transaction_id = t.id AND s.user_id = ? AND " + condition + ")",
		append([]any{userID}, args...)
}

// CategoryParts is a payment by category: the rest under its own category first,
// then the parts. Everything that adds up amounts by category goes through this.
func CategoryParts(amount int64, categoryID *string, splits []SplitView) []CategoryPart {
	out := make([]CategoryPart, 1, len(splits)+1)
	rest := amount
	for _, s := range splits {
		rest -= s.Amount
		out = append(out, CategoryPart{s.CategoryID, s.Amount, &s.ID})
	}
	out[0] = CategoryPart{CategoryID: categoryID, Amount: rest}
	return out
}

// ShareParts scales the parts to an ownership share. Each is rounded on its own;
// the last takes the difference, so that they add up to the share of the whole
// payment.
func ShareParts(parts []CategoryPart, total, shareBps int64) []CategoryPart {
	left := money.ShareOf(total, shareBps)
	out := slices.Clone(parts)
	for i := range out {
		amount := left
		if i < len(out)-1 {
			amount = money.ShareOf(out[i].Amount, shareBps)
		}
		left -= amount
		out[i].Amount = amount
	}
	return out
}

type SplitInput struct {
	CategoryID string `json:"categoryId"`
	// Amount is without sign: the part gets the payment's.
	Amount int64   `json:"amount"`
	Note   *string `json:"note"`
}

// SplitState is what the change log keeps of a part.
type SplitState struct {
	// ID stays the same when an undo writes the part again: undoing a deleted category finds it by this.
	ID         string  `db:"id" json:"id"`
	CategoryID *string `db:"category_id" json:"categoryId"`
	Amount     int64   `db:"amount" json:"amount"`
	Note       *string `db:"note" json:"note"`
}

// ParseSplitParts reads the parts of a payment from three repeated fields in the
// same order: `partCategoryId`, `partAmount` (without sign, in the account's
// currency) and `partNote`. Rows with all three blank are ignored.
func ParseSplitParts(p *form.Parser, f *form.Form, currency string) []SplitInput {
	categories, amounts, notes := f.All("partCategoryId"), f.All("partAmount"), f.All("partNote")
	at := func(list []string, i int) string {
		if i < len(list) {
			return js.Trim(list[i])
		}
		return ""
	}
	parts := []SplitInput{}
	for i := range max(len(categories), len(amounts)) {
		categoryID, raw, note := at(categories, i), at(amounts, i), at(notes, i)
		if categoryID == "" && raw == "" && note == "" {
			continue
		}
		if categoryID == "" {
			p.Fail("partCategoryId", "Choose a category.")
		}
		if js.Len(note) > MaxSplitNote {
			p.Fail("partNote", fmt.Sprintf("Note must be at most %d characters.", MaxSplitNote))
		}
		amount, problem := form.ParseMoney(raw, currency)
		switch {
		case problem != "":
			p.Fail("partAmount", problem)
		case amount <= 0:
			p.Fail("partAmount", "Enter an amount above zero.")
		default:
			parts = append(parts, SplitInput{categoryID, amount, given(note)})
		}
	}
	if len(parts) > MaxSplitParts {
		p.Fail("form", fmt.Sprintf("A payment can have at most %d parts.", MaxSplitParts))
	}
	return parts
}

func sign(v int64) int64 { return min(1, max(-1, v)) }

// PartsFit is whether parts of these signed amounts still leave something of
// amount for its own category.
func PartsFit(amount int64, parts []SplitState) bool {
	if len(parts) == 0 {
		return true
	}
	var sum int64
	for _, p := range parts {
		if sign(p.Amount) != sign(amount) {
			return false
		}
		sum += p.Amount
	}
	return max(sum, -sum) < max(amount, -amount)
}

// SplitStates is a payment's parts as the change log keeps them.
func SplitStates(ctx context.Context, userID, transactionID string) ([]SplitState, error) {
	return db.All[SplitState](ctx, "SELECT s.id, s.category_id, s.amount, s.note FROM transaction_splits s"+
		" INNER JOIN transactions t ON t.id = s.transaction_id AND t.user_id = ?"+
		" WHERE s.user_id = ? AND s.transaction_id = ? ORDER BY s.seq, s.id", userID, userID, transactionID)
}

// LockCategoryRows takes the write lock of categories a payment's parts are
// about to use, so that on PostgreSQL deleting one waits and then sees the parts
// (its lock is another one than the ledger's). Before the payment's own row
// lock: the delete locks in this order too.
func LockCategoryRows(ctx context.Context, userID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := db.Exec(ctx, "UPDATE categories SET updated_at = updated_at WHERE user_id = ? AND id IN (?)", userID, ids)
	return err
}

// WriteSplits writes parts as the payment's parts, in this order, in place of what it had.
func WriteSplits(ctx context.Context, userID, transactionID string, parts []SplitState) error {
	if _, err := db.Delete(ctx, "transaction_splits", "user_id = ? AND transaction_id = ?", userID, transactionID); err != nil {
		return err
	}
	for _, p := range parts {
		if _, err := db.Insert(ctx, "transaction_splits", db.Values{"id": p.ID, "user_id": userID, "transaction_id": transactionID,
			"category_id": p.CategoryID, "amount": p.Amount, "note": p.Note}); err != nil {
			return err
		}
	}
	// The parts are part of the payment: a sync that asks what changed must see it.
	_, err := db.Update(ctx, "transactions", db.Values{}, "user_id = ? AND id = ?", userID, transactionID)
	return err
}

func isOwnTransfer(ctx context.Context, userID string, row *TransactionRow) (bool, error) {
	if row.Source == "mirror" {
		return true, nil
	}
	link, err := db.First[string](ctx, "SELECT id FROM transfers WHERE user_id = ? AND status IN ('linked', 'needs_amount')"+
		" AND (out_transaction_id = ? OR in_transaction_id = ?) LIMIT 1", userID, row.ID, row.ID)
	if err != nil || link != nil {
		return link != nil, err
	}
	exclusion, err := transfers.LoadTransferExclusion(ctx, userID)
	if err != nil {
		return false, err
	}
	return exclusion.IsTransfer(row.TransferRow()), nil
}

// TransferRow is what deciding on whether the payment is a transfer takes.
func (t TransactionView) TransferRow() transfers.TransferRow {
	return transfers.TransferRow{ID: t.ID, AccountID: t.AccountID, Amount: t.Amount, Currency: t.Currency,
		Reference: t.Reference, CounterpartyIBAN: t.CounterpartyIBAN, Source: t.Source}
}

// SetSplits replaces all parts of a payment; an empty list means it is no longer
// split. The payment's own category keeps the rest.
func SetSplits(ctx context.Context, userID, transactionID string, input []SplitInput) error {
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		categoryIDs := make([]string, len(input))
		for i, p := range input {
			categoryIDs[i] = p.CategoryID
		}
		if err := LockCategoryRows(ctx, userID, categoryIDs); err != nil {
			return err
		}
		if err := locks.TransactionRow(ctx, userID, transactionID); err != nil {
			return err
		}
		row, err := GetTransactionRow(ctx, userID, transactionID)
		if err != nil {
			return err
		}
		previous, err := SplitStates(ctx, userID, transactionID)
		if err != nil {
			return err
		}
		parts := make([]SplitState, len(input))
		for i, p := range input {
			id := ""
			for _, b := range previous {
				if b.CategoryID != nil && *b.CategoryID == p.CategoryID {
					id = b.ID
					break
				}
			}
			if id == "" {
				id = db.ID()
			}
			parts[i] = SplitState{id, &p.CategoryID, sign(row.Amount) * max(p.Amount, -p.Amount), p.Note}
		}
		if len(parts) > 0 {
			transfer, err := isOwnTransfer(ctx, userID, row)
			if err != nil {
				return err
			}
			if transfer {
				return errs.New(errs.Conflict, "A transfer between your own accounts cannot be split.")
			}
			if err := assertParts(ctx, userID, row, parts); err != nil {
				return err
			}
		}
		if audit.Equal(previous, parts) {
			return nil
		}
		if err := WriteSplits(ctx, userID, transactionID, parts); err != nil {
			return err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "transaction.split", EntityID: transactionID,
			Summary: audit.TransactionSummary(row.CounterpartyName, row.BookingDate),
			Before:  audit.Snapshot{"parts": previous, "ofAmount": row.Amount, "currency": row.Currency},
			After:   audit.Snapshot{"parts": parts, "ofAmount": row.Amount, "currency": row.Currency}})
		return err
	})
}

func assertParts(ctx context.Context, userID string, row *TransactionRow, parts []SplitState) error {
	if len(parts) > MaxSplitParts {
		return errs.ForField(errs.Invalid, fmt.Sprintf("A payment can have at most %d parts.", MaxSplitParts), "form")
	}
	if slices.ContainsFunc(parts, func(p SplitState) bool { return p.Amount == 0 }) {
		return errs.ForField(errs.Invalid, "Enter an amount above zero.", "partAmount")
	}
	if !PartsFit(row.Amount, parts) {
		return errs.ForField(errs.Invalid, "The parts must add up to less than the payment.", "partAmount")
	}
	used := map[string]bool{str(row.CategoryID): true}
	var ids []string
	for _, p := range parts {
		if used[str(p.CategoryID)] {
			return errs.ForField(errs.Invalid, "Choose another category.", "partCategoryId")
		}
		used[str(p.CategoryID)] = true
		if p.CategoryID != nil {
			ids = append(ids, *p.CategoryID)
		}
	}
	own, err := db.All[string](ctx, "SELECT id FROM categories WHERE user_id = ? AND id IN (?)", userID, ids)
	if err != nil {
		return err
	}
	if len(own) != len(ids) {
		return errs.ForField(errs.Invalid, "Choose a category.", "partCategoryId")
	}
	return nil
}

// assertCoversParts: a split payment must keep something for its own category,
// and its parts its direction.
func assertCoversParts(ctx context.Context, userID, transactionID string, amount int64) error {
	parts, err := SplitStates(ctx, userID, transactionID)
	if err != nil {
		return err
	}
	if !PartsFit(amount, parts) {
		return errs.ForField(errs.Conflict, "The parts add up to more than that. Change the parts first.", "amount")
	}
	return nil
}
