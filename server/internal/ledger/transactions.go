package ledger

import (
	"context"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/manualmatch"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/transfers"
)

type TransactionView struct {
	ID               string  `db:"id" json:"id"`
	AccountID        string  `db:"account_id" json:"accountId"`
	ImportID         *string `db:"import_id" json:"importId"`
	Source           string  `db:"source" json:"source"`
	ExternalID       string  `db:"external_id" json:"externalId"`
	BookingDate      string  `db:"booking_date" json:"bookingDate"`
	ValueDate        *string `db:"value_date" json:"valueDate"`
	Amount           int64   `db:"amount" json:"amount"`
	Currency         string  `db:"currency" json:"currency"`
	OriginalAmount   *int64  `db:"original_amount" json:"originalAmount"`
	OriginalCurrency *string `db:"original_currency" json:"originalCurrency"`
	CounterpartyName *string `db:"counterparty_name" json:"counterpartyName"`
	CounterpartyIBAN *string `db:"counterparty_iban" json:"counterpartyIban"`
	Description      *string `db:"description" json:"description"`
	Reference        *string `db:"reference" json:"reference"`
	ReferenceType    *string `db:"reference_type" json:"referenceType"`
	Reversal         bool    `db:"reversal" json:"reversal"`
	Note             *string `db:"note" json:"note"`
	CategoryID       *string `db:"category_id" json:"categoryId"`
	TaxYear          *int64  `db:"tax_year" json:"taxYear"`
	DeductionYear    *int64  `db:"deduction_year" json:"deductionYear"`
	CreatedAt        int64   `json:"createdAt"`
	// MirrorOf, of mirrors only, is the transaction on another account this row was created from.
	MirrorOf *transfers.MirrorRef `json:"mirrorOf"`
	// Transfer is the one between two of the user's accounts this row belongs to (not when dismissed).
	Transfer *transfers.TransferRef `json:"transfer"`
	// Splits are parts filed under other categories; CategoryID covers the rest. Empty when not split.
	Splits []SplitView `json:"splits"`
}

type TransactionPage struct {
	Items     []TransactionView `json:"items"`
	Total     int               `json:"total"`
	Page      int               `json:"page"`
	PageSize  int               `json:"pageSize"`
	PageCount int               `json:"pageCount"`
}

// TransactionRow is a transaction as TransactionColumns selects it, without the
// parts and the transfer and mirror references Decorate adds.
type TransactionRow struct {
	TransactionView
	Created    db.Instant `db:"created_at" json:"-"`
	MirrorOfID *string    `db:"mirror_of_id" json:"-"`
}

// TransactionColumns are the columns of a TransactionRow of the table aliased alias.
func TransactionColumns(alias string) string { return db.Cols[TransactionRow](alias) }

// View is the row without references.
func (r TransactionRow) View() TransactionView {
	v := r.TransactionView
	v.CreatedAt = int64(r.Created)
	return v
}

// Decorate adds the parts and the transfer and mirror references.
func Decorate(ctx context.Context, userID string, rows []TransactionRow) ([]TransactionView, error) {
	ids := make([]string, len(rows))
	var mirrors []transfers.MirrorSource
	for i, r := range rows {
		ids[i] = r.ID
		if r.Source == "mirror" {
			mirrors = append(mirrors, transfers.MirrorSource{ID: r.ID, MirrorOfID: r.MirrorOfID})
		}
	}
	splits, err := SplitsOf(ctx, userID, ids)
	if err != nil {
		return nil, err
	}
	transfer, err := transfers.TransferRefs(ctx, userID, ids)
	if err != nil {
		return nil, err
	}
	mirror, err := transfers.MirrorRefs(ctx, userID, mirrors)
	if err != nil {
		return nil, err
	}
	out := make([]TransactionView, len(rows))
	for i, r := range rows {
		v := r.View()
		v.Splits = append([]SplitView{}, splits[r.ID]...)
		if m, ok := mirror[r.ID]; ok {
			v.MirrorOf = &m
		}
		if t, ok := transfer[r.ID]; ok {
			v.Transfer = &t
		}
		out[i] = v
	}
	return out, nil
}

// MinIdentifierSearch: shorter fragments such as "ch" or "000" would match
// almost every IBAN or reference.
const MinIdentifierSearch = 4

// TextCondition is the free-text search over a payment. References and IBANs
// are stored compact but often typed in groups, so they are matched with the
// spaces removed too. The token surfaces have their own search, which never
// covers these two: no token is shown them.
func TextCondition(alias, q string) (string, []any) {
	parts := []string{db.LikeContains(alias + ".description"), db.LikeContains(alias + ".counterparty_name"), db.LikeContains(alias + ".note")}
	args := []any{db.ContainsArg(q), db.ContainsArg(q), db.ContainsArg(q)}
	if compact := js.StripSpace(q); js.Len(compact) >= MinIdentifierSearch {
		terms := []string{q}
		if compact != q {
			terms = append(terms, compact)
		}
		for _, term := range terms {
			parts = append(parts, db.LikeContains(alias+".reference"), db.LikeContains(alias+".counterparty_iban"))
			args = append(args, db.ContainsArg(term), db.ContainsArg(term))
		}
	}
	return "(" + strings.Join(parts, " OR ") + ")", args
}

// conditions collects the parts of a WHERE clause.
type conditions struct {
	parts []string
	args  []any
}

func (c *conditions) add(part string, args ...any) {
	c.parts = append(c.parts, part)
	c.args = append(c.args, args...)
}

func (c *conditions) sql() string { return strings.Join(c.parts, " AND ") }

// absolute bounds the size of a payment, money in or out.
func (c *conditions) absolute(alias string, atLeast, atMost *int64) {
	if atLeast != nil {
		c.add("("+alias+".amount >= ? OR "+alias+".amount <= ?)", *atLeast, -*atLeast)
	}
	if atMost != nil {
		c.add("("+alias+".amount >= ? AND "+alias+".amount <= ?)", -*atMost, *atMost)
	}
}

// filters are the date, amount and text filters both payment lists share.
func (c *conditions) filters(alias string, f TransactionFilters) {
	if str(f.From) != "" {
		c.add(alias+".booking_date >= ?", *f.From)
	}
	if str(f.To) != "" {
		c.add(alias+".booking_date <= ?", *f.To)
	}
	if f.MinAmount != nil {
		c.add(alias+".amount >= ?", *f.MinAmount)
	}
	if f.MaxAmount != nil {
		c.add(alias+".amount <= ?", *f.MaxAmount)
	}
	c.absolute(alias, f.AtLeast, f.AtMost)
	if str(f.Q) != "" {
		cond, args := TextCondition(alias, *f.Q)
		c.add(cond, args...)
	}
}

type ListOptions struct {
	Filters TransactionFilters `json:"filters"`
	Page    int                `json:"page"`
	// PageSize 0 is DefaultPageSize.
	PageSize int `json:"pageSize"`
}

// pageOf clamps a requested page to what there is.
func pageOf(total, page, pageSize int) (int, int) {
	pageCount := max(1, (total+pageSize-1)/pageSize)
	return min(max(1, page), pageCount), pageCount
}

// ListTransactions is an account's payments, newest first. Text search ignores
// case (ASCII only on SQLite, Unicode on PostgreSQL).
func ListTransactions(ctx context.Context, userID, accountID string, opts ListOptions) (*TransactionPage, error) {
	if _, err := findAccountRow(ctx, userID, accountID); err != nil {
		return nil, err
	}
	pageSize := opts.PageSize
	if pageSize == 0 {
		pageSize = DefaultPageSize
	}
	pageSize = max(1, pageSize)
	var where conditions
	where.add("t.user_id = ?", userID)
	where.add("t.account_id = ?", accountID)
	where.filters("t", opts.Filters)
	total, err := db.Value[int](ctx, "SELECT count(*) FROM transactions t WHERE "+where.sql(), where.args...)
	if err != nil {
		return nil, err
	}
	page, pageCount := pageOf(total, opts.Page, pageSize)
	rows, err := db.All[TransactionRow](ctx, "SELECT "+TransactionColumns("t")+" FROM transactions t WHERE "+where.sql()+
		" ORDER BY t.booking_date DESC, t.seq DESC, t.id DESC LIMIT ? OFFSET ?", append(where.args, pageSize, (page-1)*pageSize)...)
	if err != nil {
		return nil, err
	}
	items, err := Decorate(ctx, userID, rows)
	if err != nil {
		return nil, err
	}
	return &TransactionPage{items, total, page, pageSize, pageCount}, nil
}

// GetTransactionRow is a transaction without the transfer and mirror references.
func GetTransactionRow(ctx context.Context, userID, id string) (*TransactionRow, error) {
	row, err := db.First[TransactionRow](ctx, "SELECT "+TransactionColumns("t")+" FROM transactions t WHERE t.user_id = ? AND t.id = ? LIMIT 1", userID, id)
	if err == nil && row == nil {
		err = errs.NotFound("Transaction")
	}
	return row, err
}

func GetTransaction(ctx context.Context, userID, id string) (*TransactionView, error) {
	row, err := GetTransactionRow(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	views, err := Decorate(ctx, userID, []TransactionRow{*row})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// editableFields are the ones the change log shows for a manual edit.
func editableFields(t TransactionInput) audit.Snapshot {
	return audit.Snapshot{"bookingDate": t.BookingDate, "valueDate": t.ValueDate, "amount": t.Amount,
		"counterpartyName": t.CounterpartyName, "counterpartyIban": t.CounterpartyIBAN, "description": t.Description,
		"reference": t.Reference, "note": t.Note}
}

func (t TransactionView) input() TransactionInput {
	return TransactionInput{t.BookingDate, t.ValueDate, t.Amount, t.CounterpartyName, t.CounterpartyIBAN, t.Description, t.Reference, t.Note}
}

// TransactionFields is a whole row in the change log, for a create or delete.
func TransactionFields(t TransactionView) audit.Snapshot {
	s := editableFields(t.input())
	s["accountId"], s["source"], s["currency"] = t.AccountID, t.Source, t.Currency
	s["categoryId"], s["taxYear"], s["deductionYear"], s["createdAt"] = t.CategoryID, t.TaxYear, t.DeductionYear, t.CreatedAt
	return s
}

func (t TransactionInput) values() db.Values {
	return db.Values{"booking_date": t.BookingDate, "value_date": t.ValueDate, "amount": t.Amount,
		"counterparty_name": t.CounterpartyName, "counterparty_iban": t.CounterpartyIBAN, "description": t.Description,
		"reference": t.Reference, "note": t.Note}
}

func assertNotBeforeOpening(account *model.Account, bookingDate string) error {
	if account.OpeningDate != nil && bookingDate < *account.OpeningDate {
		return errs.ForField(errs.Invalid, "The booking date cannot be before the account's opening date ("+*account.OpeningDate+").", "bookingDate")
	}
	return nil
}

// assertCoversAllocations: a payment cannot shrink below, or change direction
// under, what bills have claimed of it.
func assertCoversAllocations(ctx context.Context, userID string, previous *TransactionRow, amount int64) error {
	claims, err := db.All[int64](ctx, "SELECT amount FROM bill_allocations WHERE user_id = ? AND transaction_id = ?", userID, previous.ID)
	if err != nil || len(claims) == 0 {
		return err
	}
	abs := func(v int64) int64 { return max(v, -v) }
	sign := func(v int64) int { return int(min(1, max(-1, v))) }
	var allocated int64
	for _, c := range claims {
		allocated += abs(c)
	}
	if sign(amount) != sign(previous.Amount) || allocated > abs(amount) {
		return errs.ForField(errs.Conflict, "This payment is linked to bills. Remove or reduce the links before changing its amount.", "amount")
	}
	return nil
}

// assertStillManual: an import may have taken the payment over between the
// caller's check and the lock.
func assertStillManual(row *TransactionRow) error {
	if row.Source != "manual" {
		return errs.New(errs.Conflict, "A statement that contains this payment was imported meanwhile. Reload the page.")
	}
	return nil
}

// alreadySaved is for a payment a phone sends late or a second time: the row that
// already stands for it, "" when there is none. That is what an earlier call saved
// under externalID (an import that has taken it over keeps that id in
// manual_original), or a row of a statement imported before the phone got through.
// Of a payment typed just now only the first counts: one like it in a statement is another.
func alreadySaved(ctx context.Context, userID, accountID, externalID string, in TransactionInput, typedNow bool) (string, error) {
	type saved struct {
		ID               string  `db:"id"`
		ExternalID       string  `db:"external_id"`
		ManualOriginal   db.JSON `db:"manual_original"`
		Source           string  `db:"source"`
		BookingDate      string  `db:"booking_date"`
		ValueDate        *string `db:"value_date"`
		Amount           int64   `db:"amount"`
		CounterpartyName *string `db:"counterparty_name"`
		CounterpartyIBAN *string `db:"counterparty_iban"`
		Description      *string `db:"description"`
		Reference        *string `db:"reference"`
	}
	rows, err := db.All[saved](ctx, "SELECT "+db.Cols[saved]("")+` FROM transactions
		WHERE user_id = ? AND account_id = ? AND (external_id = ? OR booking_date >= ?)`,
		userID, accountID, externalID, transfers.ShiftDate(in.BookingDate, -transfers.LinkWindowDays))
	if err != nil {
		return "", err
	}
	var booked []manualmatch.Row
	for _, r := range rows {
		typed := struct {
			ExternalID string `json:"externalId"`
		}{r.ExternalID}
		if err := r.ManualOriginal.Into(&typed); err != nil {
			return "", err
		}
		if typed.ExternalID == externalID {
			return r.ID, nil
		}
		// A bank does not book a card payment before the day it was made.
		if !typedNow && r.Source == "import" && r.ManualOriginal == nil && r.BookingDate >= in.BookingDate {
			booked = append(booked, manualmatch.Row{Key: r.ID, ValueDate: r.ValueDate, Payment: manualmatch.Payment{
				BookingDate: r.BookingDate, Amount: r.Amount, CounterpartyName: r.CounterpartyName,
				CounterpartyIBAN: r.CounterpartyIBAN, Description: r.Description, Reference: r.Reference,
			}})
		}
	}
	for id := range manualmatch.Match(booked, []manualmatch.Manual{{ID: externalID, Payment: manualmatch.Payment{
		BookingDate: in.BookingDate, Amount: in.Amount, CounterpartyName: in.CounterpartyName,
		CounterpartyIBAN: in.CounterpartyIBAN, Description: in.Description, Reference: in.Reference,
	}}}) {
		return id, nil
	}
	return "", nil
}

// CreateManualTransaction adds a payment by hand. Without chosenCategoryID the
// user's rules pick the category, as they do for imports. With a requestID a
// payment that is there already is not saved again (alreadySaved).
func CreateManualTransaction(ctx context.Context, userID, accountID string, in TransactionInput, chosenCategoryID, requestID *string, typedNow bool) (*TransactionView, error) {
	externalID := "manual:" + db.ID()
	if requestID != nil {
		externalID = "manual:" + *requestID
	}
	id, err := db.TxValue(ctx, locks.Ledger(userID), func(ctx context.Context) (string, error) {
		account, err := findAccountRow(ctx, userID, accountID)
		if err != nil {
			return "", err
		}
		if requestID != nil {
			if saved, err := alreadySaved(ctx, userID, accountID, externalID, in, typedNow); err != nil || saved != "" {
				return saved, err
			}
		}
		if err := assertNotBeforeOpening(account, in.BookingDate); err != nil {
			return "", err
		}
		categoryID := chosenCategoryID
		if chosenCategoryID != nil {
			if err := assertCategory(ctx, userID, *chosenCategoryID); err != nil {
				return "", err
			}
		} else {
			rules, err := LoadRules(ctx, userID)
			if err != nil {
				return "", err
			}
			categoryID = Categorize(rules, RuleSubject{Amount: in.Amount, CounterpartyName: in.CounterpartyName,
				CounterpartyIBAN: in.CounterpartyIBAN, Description: in.Description})
		}
		v := in.values()
		v["category_id"], v["user_id"], v["account_id"], v["currency"] = categoryID, userID, accountID, account.Currency
		v["source"], v["external_id"], v["reversal"] = "manual", externalID, false
		id, err := db.Insert(ctx, "transactions", v)
		if err != nil {
			return "", err
		}
		// Like an imported row, a manual one takes over the mirror it stands for.
		replaced, err := transfers.FindReplacements(ctx, userID, accountID, []transfers.IncomingRow{{Key: id, BookingDate: in.BookingDate,
			Amount: in.Amount, CounterpartyIBAN: in.CounterpartyIBAN, Reference: in.Reference, Description: in.Description}})
		if err != nil {
			return "", err
		}
		if mirrorID, ok := replaced[id]; ok {
			if _, err := transfers.TakeOverMirror(ctx, userID, mirrorID, id); err != nil {
				return "", err
			}
			// The mirror's category moves along; one chosen just now wins over it.
			if chosenCategoryID != nil {
				if _, err := db.Update(ctx, "transactions", db.Values{"category_id": chosenCategoryID}, "user_id = ? AND id = ?", userID, id); err != nil {
					return "", err
				}
			}
		}
		after := editableFields(in)
		after["accountId"], after["source"], after["currency"] = accountID, "manual", account.Currency
		if categoryID != nil {
			after["categoryId"] = categoryID
		}
		if _, err := audit.Record(ctx, audit.Entry{UserID: userID, Action: "transaction.create", EntityID: id,
			Summary: audit.TransactionSummary(in.CounterpartyName, in.BookingDate), After: after}); err != nil {
			return "", err
		}
		_, err = transfers.LinkAfterWrite(ctx, userID, accountID, []string{id}, []string{in.BookingDate})
		return id, err
	})
	if err != nil {
		return nil, err
	}
	return GetTransaction(ctx, userID, id)
}

func setNote(ctx context.Context, userID, id string, note *string) error {
	previous, err := GetTransactionRow(ctx, userID, id)
	if err != nil {
		return err
	}
	if _, err := db.Update(ctx, "transactions", db.Values{"note": note}, "user_id = ? AND id = ?", userID, id); err != nil {
		return err
	}
	return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "transaction.update", EntityID: id,
		Summary: audit.TransactionSummary(previous.CounterpartyName, previous.BookingDate)},
		audit.Snapshot{"note": previous.Note}, audit.Snapshot{"note": note})
}

// UpdateTransaction: manual rows take all fields; imported rows and mirrors only
// accept a note.
func UpdateTransaction(ctx context.Context, userID, id string, in TransactionInput) (*TransactionView, error) {
	current, err := GetTransaction(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	if current.Source != "manual" {
		err = db.Tx(ctx, func(ctx context.Context) error {
			// The row's write lock first, so the note recorded as "before" is the committed one.
			if err := locks.TransactionRow(ctx, userID, id); err != nil {
				return err
			}
			return setNote(ctx, userID, id, in.Note)
		})
	} else {
		if in.BookingDate == "" {
			return nil, errs.New(errs.Invalid, "Missing payment fields.")
		}
		err = db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
			if err := locks.TransactionRow(ctx, userID, id); err != nil {
				return err
			}
			// Read again inside the transaction: the previous IBAN decides which links survive.
			previous, err := GetTransactionRow(ctx, userID, id)
			if err != nil {
				return err
			}
			if err := assertStillManual(previous); err != nil {
				return err
			}
			// Only a changed amount can break an allocation; legacy over-allocated rows stay editable otherwise.
			if in.Amount != previous.Amount {
				if err := assertCoversAllocations(ctx, userID, previous, in.Amount); err != nil {
					return err
				}
				if err := assertCoversParts(ctx, userID, id, in.Amount); err != nil {
					return err
				}
			}
			account, err := findAccountRow(ctx, userID, previous.AccountID)
			if err != nil {
				return err
			}
			if err := assertNotBeforeOpening(account, in.BookingDate); err != nil {
				return err
			}
			if _, err := db.Update(ctx, "transactions", in.values(), "user_id = ? AND id = ?", userID, id); err != nil {
				return err
			}
			if err := audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "transaction.update", EntityID: id,
				Summary: audit.TransactionSummary(in.CounterpartyName, in.BookingDate)},
				editableFields(previous.input()), editableFields(in)); err != nil {
				return err
			}
			// A mirror follows its source's amount, dates and text.
			_, err = transfers.ResyncSource(ctx, userID, id, previous.CounterpartyIBAN, "")
			return err
		})
	}
	if err != nil {
		return nil, err
	}
	return GetTransaction(ctx, userID, id)
}

// SetTransactionNote sets or clears the note of any payment; nothing else about it changes.
func SetTransactionNote(ctx context.Context, userID, id string, note *string) error {
	return db.Tx(ctx, func(ctx context.Context) error { return setNote(ctx, userID, id, note) })
}

func DeleteTransaction(ctx context.Context, userID, id string) error {
	current, err := GetTransaction(ctx, userID, id)
	if err != nil {
		return err
	}
	switch {
	case current.Source == "mirror" && current.Transfer != nil:
		// Deleting a mirror means "this is not a transfer": the unlink remembers it.
		// One that lost its transfer has nothing to remember and just goes.
		return transfers.Unlink(ctx, userID, current.Transfer.ID)
	case current.Source != "manual" && current.Source != "mirror":
		return errs.New(errs.Conflict, "Imported payments cannot be deleted. Delete the import instead.")
	}
	return removeRow(ctx, userID, id, current.Source)
}

// removeRow runs under the ledger lock: linking plans from rows it must still
// find, and a link needs both of its rows.
func removeRow(ctx context.Context, userID, id, source string) error {
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		before, err := GetTransactionRow(ctx, userID, id)
		if err != nil {
			return err
		}
		if source == "manual" {
			if err := assertStillManual(before); err != nil {
				return err
			}
		}
		// The delete takes the payment's allocations along.
		type allocation struct {
			BillID string `db:"bill_id" json:"billId"`
			Amount int64  `db:"amount" json:"amount"`
			Origin string `db:"origin" json:"origin"`
		}
		allocations, err := db.All[allocation](ctx, "SELECT bill_id, amount, origin FROM bill_allocations WHERE user_id = ? AND transaction_id = ? ORDER BY bill_id", userID, id)
		if err != nil {
			return err
		}
		parts, err := SplitStates(ctx, userID, id)
		if err != nil {
			return err
		}
		billIDs, err := billsAllocatedIn(ctx, userID, "t.user_id = ? AND t.id = ?", userID, id)
		if err != nil {
			return err
		}
		if _, err := db.Delete(ctx, "transactions", "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		snapshot := TransactionFields(before.View())
		snapshot["allocations"] = slices.Clip(allocations)
		if len(parts) > 0 {
			snapshot["parts"] = parts
		}
		if _, err := audit.Record(ctx, audit.Entry{UserID: userID, Action: "transaction.delete", EntityID: id,
			Summary: audit.TransactionSummary(before.CounterpartyName, before.BookingDate), Before: snapshot}); err != nil {
			return err
		}
		announceBills(ctx, userID, billIDs)
		return nil
	})
}
