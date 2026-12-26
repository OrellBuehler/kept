package imports

import (
	"context"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/importers"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/manualmatch"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/transfers"
)

// ManualPayment is what the preview shows of a payment added by hand.
type ManualPayment struct {
	ID               string  `json:"id"`
	BookingDate      string  `json:"bookingDate"`
	Amount           int64   `json:"amount"`
	Currency         string  `json:"currency"`
	CounterpartyName *string `json:"counterpartyName"`
	Description      *string `json:"description"`
}

// manualOriginal is what a payment added by hand held before a statement row
// took its place.
type manualOriginal struct {
	ExternalID       string  `json:"externalId"`
	BookingDate      string  `json:"bookingDate"`
	ValueDate        *string `json:"valueDate"`
	CounterpartyName *string `json:"counterpartyName"`
	CounterpartyIban *string `json:"counterpartyIban"`
	Description      *string `json:"description"`
	Reference        *string `json:"reference"`
	ReferenceType    *string `json:"referenceType"`
	Note             *string `json:"note"`
	// MergedNote is the note the row got when it was taken over; a later one is
	// the user's and stays.
	MergedNote *string `json:"mergedNote"`
}

const noteMax = 1000

func statementRow(key string, t *importers.NormalizedTransaction) manualmatch.Row {
	return manualmatch.Row{Key: key, ValueDate: t.ValueDate, Payment: manualmatch.Payment{
		BookingDate: t.BookingDate, Amount: t.Amount, CounterpartyName: t.CounterpartyName,
		CounterpartyIBAN: t.CounterpartyIban, Description: t.Description, Reference: t.Reference,
	}}
}

// findManualMatches tells which rows of an incoming statement for accountID the
// user already added by hand: row key -> that payment (see manualmatch.Match).
func findManualMatches(ctx context.Context, userID, accountID string, rows []manualmatch.Row) (map[string]ManualPayment, error) {
	out := map[string]ManualPayment{}
	if len(rows) == 0 {
		return out, nil
	}
	first, last := rows[0].BookingDate, rows[0].BookingDate
	for _, r := range rows {
		value := r.BookingDate
		if r.ValueDate != nil {
			value = *r.ValueDate
		}
		first, last = min(first, r.BookingDate, value), max(last, r.BookingDate, value)
	}
	type candidate struct {
		ID               string  `db:"id"`
		BookingDate      string  `db:"booking_date"`
		Amount           int64   `db:"amount"`
		Currency         string  `db:"currency"`
		CounterpartyName *string `db:"counterparty_name"`
		CounterpartyIban *string `db:"counterparty_iban"`
		Description      *string `db:"description"`
		Reference        *string `db:"reference"`
	}
	candidates, err := db.All[candidate](ctx, `SELECT id, booking_date, amount, currency, counterparty_name, counterparty_iban, description, reference
		FROM transactions WHERE user_id = ? AND account_id = ? AND source = 'manual' AND booking_date >= ? AND booking_date <= ?`,
		userID, accountID, transfers.ShiftDate(first, -transfers.LinkWindowDays), transfers.ShiftDate(last, transfers.LinkWindowDays))
	if err != nil {
		return nil, err
	}
	manuals := make([]manualmatch.Manual, len(candidates))
	byID := make(map[string]ManualPayment, len(candidates))
	for i, c := range candidates {
		manuals[i] = manualmatch.Manual{ID: c.ID, Payment: manualmatch.Payment{
			BookingDate: c.BookingDate, Amount: c.Amount, CounterpartyName: c.CounterpartyName,
			CounterpartyIBAN: c.CounterpartyIban, Description: c.Description, Reference: c.Reference,
		}}
		byID[c.ID] = ManualPayment{c.ID, c.BookingDate, c.Amount, c.Currency, c.CounterpartyName, c.Description}
	}
	for key, id := range manualmatch.Match(rows, manuals) {
		out[key] = byID[id]
	}
	return out, nil
}

// mergedNote is the note of a payment whose typed text gives way to the bank's:
// the typed note, else what the bank's text does not say (who it really was,
// what for).
func mergedNote(typed *model.Transaction, bank *importers.NormalizedTransaction) *string {
	if typed.Note != nil {
		return typed.Note
	}
	printed := manualmatch.NameWords(bank.CounterpartyName, bank.Description)
	var kept []string
	if typed.CounterpartyName != nil && bank.CounterpartyName != nil {
		words := manualmatch.NameWords(typed.CounterpartyName)
		if len(words) > 0 && manualmatch.SharedWords(words, printed) == 0 {
			kept = append(kept, *typed.CounterpartyName)
		}
	}
	if typed.Description != nil && bank.Description != nil {
		words := manualmatch.NameWords(typed.Description)
		if manualmatch.SharedWords(words, printed) < len(words) {
			kept = append(kept, *typed.Description)
		}
	}
	note := js.Head(strings.Join(kept, " · "), noteMax)
	if note == "" {
		return nil
	}
	return &note
}

func or(a, b *string) *string {
	if a != nil {
		return a
	}
	return b
}

// takeOverManual lets a statement row take the place of a payment added by hand.
// The payment keeps its id, and with it its bill links, transfer, tax years and
// category; date and text become the bank's, and what the file leaves empty
// stays as typed. What was typed is stored on the row for restoreManual. Nil
// when the payment is gone.
func takeOverManual(ctx context.Context, userID, manualID, importID string, bank *importers.NormalizedTransaction, rules []ledger.CategoryRule) (*transfers.MovedPayment, error) {
	const own = "user_id = ? AND id = ? AND source = 'manual'"
	typed, err := db.First[model.Transaction](ctx, "SELECT "+db.Cols[model.Transaction]("")+" FROM transactions WHERE "+own+" LIMIT 1", userID, manualID)
	if err != nil || typed == nil {
		return nil, err
	}
	note := mergedNote(typed, bank)
	original := manualOriginal{
		ExternalID:       typed.ExternalID,
		BookingDate:      typed.BookingDate,
		ValueDate:        typed.ValueDate,
		CounterpartyName: typed.CounterpartyName,
		CounterpartyIban: typed.CounterpartyIBAN,
		Description:      typed.Description,
		Reference:        typed.Reference,
		ReferenceType:    typed.ReferenceType,
		Note:             typed.Note,
		MergedNote:       note,
	}
	ref, refType := bank.Reference, bank.ReferenceType
	if ref == nil {
		ref, refType = typed.Reference, typed.ReferenceType
	}
	category := typed.CategoryID
	if category == nil {
		category = categorize(rules, bank)
	}
	_, err = db.Update(ctx, "transactions", db.Values{
		"source":            "import",
		"import_id":         importID,
		"external_id":       bank.ExternalID,
		"manual_original":   db.ToJSON(original),
		"booking_date":      bank.BookingDate,
		"value_date":        bank.ValueDate,
		"original_amount":   bank.OriginalAmount,
		"original_currency": bank.OriginalCurrency,
		"counterparty_name": or(bank.CounterpartyName, typed.CounterpartyName),
		"counterparty_iban": or(bank.CounterpartyIban, typed.CounterpartyIBAN),
		"description":       or(bank.Description, typed.Description),
		"reference":         ref,
		"reference_type":    refType,
		"reversal":          bank.Reversal,
		"note":              note,
		"category_id":       category,
	}, own, userID, manualID)
	if err != nil {
		return nil, err
	}
	return &transfers.MovedPayment{ID: manualID, PreviousIBAN: typed.CounterpartyIBAN, PreviousDate: typed.BookingDate}, nil
}

// restoreManual runs before an import is deleted: the payments it had taken over
// from the user are added by hand again, with the date and text they had. What
// the user changed since (category, note, tax years, links) stays.
func restoreManual(ctx context.Context, userID, importID string) ([]transfers.MovedPayment, error) {
	const where = "user_id = ? AND import_id = ? AND manual_original IS NOT NULL"
	ids, err := db.All[string](ctx, "SELECT id FROM transactions WHERE "+where, userID, importID)
	if err != nil {
		return nil, err
	}
	if err := locks.TransactionRows(ctx, userID, ids); err != nil {
		return nil, err
	}
	rows, err := db.All[model.Transaction](ctx, "SELECT "+db.Cols[model.Transaction]("")+" FROM transactions WHERE "+where+" ORDER BY id", userID, importID)
	if err != nil {
		return nil, err
	}
	moved := []transfers.MovedPayment{}
	for _, row := range rows {
		var typed manualOriginal
		if err := row.ManualOriginal.Into(&typed); err != nil {
			return nil, err
		}
		note := row.Note
		if equalText(row.Note, typed.MergedNote) {
			note = typed.Note
		}
		_, err := db.Update(ctx, "transactions", db.Values{
			"external_id":       typed.ExternalID,
			"booking_date":      typed.BookingDate,
			"value_date":        typed.ValueDate,
			"counterparty_name": typed.CounterpartyName,
			"counterparty_iban": typed.CounterpartyIban,
			"description":       typed.Description,
			"reference":         typed.Reference,
			"reference_type":    typed.ReferenceType,
			"source":            "manual",
			"import_id":         nil,
			"manual_original":   nil,
			"original_amount":   nil,
			"original_currency": nil,
			"reversal":          false,
			"note":              note,
		}, "user_id = ? AND id = ?", userID, row.ID)
		if err != nil {
			return nil, err
		}
		moved = append(moved, transfers.MovedPayment{ID: row.ID, PreviousIBAN: row.CounterpartyIBAN, PreviousDate: row.BookingDate})
	}
	return moved, nil
}

func equalText(a, b *string) bool { return a == b || a != nil && b != nil && *a == *b }
