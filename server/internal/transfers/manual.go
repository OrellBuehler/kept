package transfers

import (
	"cmp"
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
)

func ownedTransfer(ctx context.Context, userID, transferID string) (*model.Transfer, error) {
	row, err := db.First[model.Transfer](ctx, "SELECT * FROM transfers WHERE user_id = ? AND id = ? LIMIT 1", userID, transferID)
	if err == nil && row == nil {
		err = errs.NotFound("Transfer")
	}
	return row, err
}

func findTransaction(ctx context.Context, userID, id string) (*model.Transaction, error) {
	row, err := db.First[model.Transaction](ctx, "SELECT * FROM transactions WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
	if err == nil && row == nil {
		err = errs.NotFound("Transaction")
	}
	return row, err
}

// rowsReferencing are the rows of any status that name the transaction on either side.
func rowsReferencing(ctx context.Context, userID, transactionID string) ([]model.Transfer, error) {
	return db.All[model.Transfer](ctx, "SELECT * FROM transfers WHERE user_id = ? AND (out_transaction_id = ? OR in_transaction_id = ?)", userID, transactionID, transactionID)
}

// release takes a transaction out of its dismissed and needs-amount rows; a row
// left without a side goes.
func release(ctx context.Context, userID, transactionID string) error {
	rows, err := rowsReferencing(ctx, userID, transactionID)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.Status == "linked" {
			continue
		}
		out, in := row.OutTransactionID, row.InTransactionID
		if out != nil && *out == transactionID {
			out = nil
		}
		if in != nil && *in == transactionID {
			in = nil
		}
		if row.Status == "needs_amount" || (out == nil && in == nil) {
			err = deleteTransfer(ctx, row.ID)
		} else {
			_, err = db.Update(ctx, "transfers", db.Values{"out_transaction_id": out, "in_transaction_id": in}, "id = ?", row.ID)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// mirrorSnapshot is a counter-transaction as the change log shows it.
func mirrorSnapshot(row model.Transaction) audit.Snapshot {
	out := audit.Pick(row, "accountId", "source", "currency", "bookingDate", "valueDate", "amount",
		"counterpartyName", "counterpartyIban", "description", "reference")
	out["createdAt"] = int64(row.CreatedAt)
	return out
}

// recordTransfer records a link the user made or removed by hand, named by its two accounts.
func recordTransfer(ctx context.Context, userID, action string, row model.Transfer) error {
	names, err := accountNames(ctx, userID)
	if err != nil {
		return err
	}
	summary := names[row.FromAccountID] + " → " + names[row.ToAccountID]
	entry := audit.Entry{UserID: userID, Action: action, EntityID: row.ID, Summary: &summary}
	fields := audit.Pick(row, "outTransactionId", "inTransactionId", "fromAccountId", "toAccountId", "status", "method")
	if action == "transfer.create" {
		entry.After = fields
	} else {
		entry.Before = fields
	}
	_, err = audit.Record(ctx, entry)
	return err
}

// Unlink remembers an unlink: the transfer becomes dismissed so the engine
// never recreates that pair or mirror. A mirror is deleted; the paired rows
// stay.
func Unlink(ctx context.Context, userID, transferID string) error {
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		row, err := ownedTransfer(ctx, userID, transferID)
		if err != nil || row.Status == "dismissed" {
			return err
		}
		var ids []string
		for _, id := range []*string{row.OutTransactionID, row.InTransactionID} {
			if id != nil {
				ids = append(ids, *id)
			}
		}
		var mirrorRows []model.Transaction
		if len(ids) > 0 {
			mirrorRows, err = db.All[model.Transaction](ctx, "SELECT * FROM transactions WHERE user_id = ? AND id IN (?) AND source = 'mirror' ORDER BY id", userID, ids)
			if err != nil {
				return err
			}
		}
		mirrors := jsonx.Set{}
		var mirrorIDs []string
		for _, m := range mirrorRows {
			mirrors.Add(m.ID)
			mirrorIDs = append(mirrorIDs, m.ID)
		}
		if err := recordTransfer(ctx, userID, "transfer.delete", *row); err != nil {
			return err
		}
		// The mirror's id leaves the row first, or deleting it would delete the row too.
		out, in := row.OutTransactionID, row.InTransactionID
		if out != nil && mirrors.Has(*out) {
			out = nil
		}
		if in != nil && mirrors.Has(*in) {
			in = nil
		}
		if _, err := db.Update(ctx, "transfers", db.Values{"status": "dismissed", "out_transaction_id": out, "in_transaction_id": in}, "id = ?", row.ID); err != nil {
			return err
		}
		if len(mirrorIDs) == 0 {
			return nil
		}
		if _, err := db.Delete(ctx, "transactions", "id IN (?)", mirrorIDs); err != nil {
			return err
		}
		for _, m := range mirrorRows {
			if _, err := audit.Record(ctx, audit.Entry{UserID: userID, Action: "transaction.delete", EntityID: m.ID,
				Summary: audit.TransactionSummary(m.CounterpartyName, m.BookingDate), Before: mirrorSnapshot(m)}); err != nil {
				return err
			}
		}
		return nil
	})
}

// LinkManually links two existing rows as one transfer: outID is the debit,
// inID the credit. They must belong to different accounts of the user, have
// opposite signs and not be linked already (a dismissed or needs-amount row is
// replaced). It returns the transfer's id and joins a transaction that holds
// locks.Ledger.
func LinkManually(ctx context.Context, userID, outID, inID string) (string, error) {
	return db.TxValue(ctx, locks.Ledger(userID), func(ctx context.Context) (string, error) {
		if outID == inID {
			return "", errs.New(errs.Invalid, "Choose two different payments.")
		}
		out, err := findTransaction(ctx, userID, outID)
		if err != nil {
			return "", err
		}
		into, err := findTransaction(ctx, userID, inID)
		if err != nil {
			return "", err
		}
		if out.AccountID == into.AccountID {
			return "", errs.New(errs.Invalid, "The two payments must be on different accounts.")
		}
		if !(out.Amount < 0 && into.Amount > 0) {
			return "", errs.New(errs.Invalid, "A transfer needs one debit and one credit.")
		}
		for _, id := range []string{out.ID, into.ID} {
			rows, err := rowsReferencing(ctx, userID, id)
			if err != nil {
				return "", err
			}
			if slices.ContainsFunc(rows, func(r model.Transfer) bool { return r.Status == "linked" }) {
				return "", errs.New(errs.Conflict, "One of the payments is already part of a transfer.")
			}
		}
		for _, id := range []string{out.ID, into.ID} {
			if err := release(ctx, userID, id); err != nil {
				return "", err
			}
		}
		linked, err := db.InsertRow[model.Transfer](ctx, "transfers", db.Values{
			"user_id": userID, "out_transaction_id": out.ID, "in_transaction_id": into.ID, "status": "linked",
			"method": "manual", "from_account_id": out.AccountID, "to_account_id": into.AccountID,
		})
		if err != nil {
			return "", err
		}
		return linked.ID, recordTransfer(ctx, userID, "transfer.create", *linked)
	})
}

// LinkCandidate is a booked row on the receiving account that may be the real
// other side of a needs-amount transfer.
type LinkCandidate struct {
	ID          string  `db:"id" json:"id"`
	BookingDate string  `db:"booking_date" json:"bookingDate"`
	Amount      int64   `db:"amount" json:"amount"`
	Currency    string  `db:"currency" json:"currency"`
	Description *string `db:"description" json:"description"`
}

// LinkInsteadError: resolving was refused because CandidateID may be the other
// side; link it instead.
type LinkInsteadError struct {
	Cause       *errs.Error
	CandidateID string
}

func (e *LinkInsteadError) Error() string { return e.Cause.Message }
func (e *LinkInsteadError) Unwrap() error { return e.Cause }

// findLinkCandidate is the booked row on the target account nearest to the
// source's date that may be the real other side: opposite direction, within the
// window, in no linked transfer and with a counterparty that is absent or the
// source's account (a row naming someone else is another payment). Nil when
// there is none.
func findLinkCandidate(ctx context.Context, userID, bookingDate string, amount int64, home PlanAccount, targetID string) (*LinkCandidate, error) {
	direction := "t.amount < 0"
	if amount < 0 {
		direction = "t.amount > 0"
	}
	args := []any{userID, targetID, ShiftDate(bookingDate, -LinkWindowDays), ShiftDate(bookingDate, LinkWindowDays)}
	counterparty := "t.counterparty_iban IS NULL"
	if ibans := ibansOf(home); len(ibans) > 0 {
		counterparty = "(t.counterparty_iban IS NULL OR " + counterpartyIBANIn("t") + ")"
		args = append(args, ibans)
	}
	rows, err := db.All[LinkCandidate](ctx, "SELECT "+db.Cols[LinkCandidate]("t")+" FROM transactions t WHERE t.user_id = ? AND t.account_id = ? AND t.source <> 'mirror' AND "+
		direction+" AND t.booking_date >= ? AND t.booking_date <= ? AND "+counterparty+" AND "+NotInLinkedTransfer("t"), args...)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	nearest := slices.MinFunc(rows, func(a, b LinkCandidate) int {
		return cmp.Or(cmp.Compare(daysApart(bookingDate, a.BookingDate), daysApart(bookingDate, b.BookingDate)), js.Compare(a.ID, b.ID))
	})
	return &nearest, nil
}

type NeedsAmountView struct {
	TransferID          string `json:"transferId"`
	SourceTransactionID string `json:"sourceTransactionId"`
	SourceAccountID     string `json:"sourceAccountId"`
	SourceAccountName   string `json:"sourceAccountName"`
	// TargetAccountID is the account that has to receive the counter-transaction.
	TargetAccountID   string `json:"targetAccountId"`
	TargetAccountName string `json:"targetAccountName"`
	TargetCurrency    string `json:"targetCurrency"`
	// Direction is from the target's side: money arrives ("in") when the source is a debit.
	Direction   string `json:"direction"`
	BookingDate string `json:"bookingDate"`
	// Amount and Currency are the source row's own.
	Amount      int64   `json:"amount"`
	Currency    string  `json:"currency"`
	Description *string `json:"description"`
	// LinkCandidate is a booked row on the receiving account that may be the
	// other side: link it instead of entering an amount.
	LinkCandidate *LinkCandidate `json:"linkCandidate"`
}

// ListNeedsAmount lists the FX transfers waiting for the amount the other
// account booked, newest first; accountID "" is every account.
func ListNeedsAmount(ctx context.Context, userID, accountID string) ([]NeedsAmountView, error) {
	rows, err := db.All[model.Transfer](ctx, "SELECT * FROM transfers WHERE user_id = ? AND status = 'needs_amount'", userID)
	if err != nil {
		return nil, err
	}
	type account struct {
		ID       string `db:"id"`
		Name     string `db:"name"`
		Currency string `db:"currency"`
	}
	list, err := db.All[account](ctx, "SELECT id, name, currency FROM accounts WHERE user_id = ?", userID)
	if err != nil {
		return nil, err
	}
	names := map[string]account{}
	for _, a := range list {
		names[a.ID] = a
	}
	var sourceIDs []string
	for _, r := range rows {
		if id := cmp.Or(r.OutTransactionID, r.InTransactionID); id != nil {
			sourceIDs = append(sourceIDs, *id)
		}
	}
	sources := map[string]model.Transaction{}
	for _, ids := range db.Chunks(sourceIDs, chunk) {
		found, err := db.All[model.Transaction](ctx, "SELECT * FROM transactions WHERE user_id = ? AND id IN (?)", userID, ids)
		if err != nil {
			return nil, err
		}
		for _, t := range found {
			sources[t.ID] = t
		}
	}
	plan, err := LoadPlanAccounts(ctx, userID)
	if err != nil {
		return nil, err
	}
	views := []NeedsAmountView{}
	for _, r := range rows {
		sourceID := cmp.Or(r.OutTransactionID, r.InTransactionID)
		if sourceID == nil {
			continue
		}
		src, ok := sources[*sourceID]
		if !ok {
			continue
		}
		targetID, direction := r.FromAccountID, "out"
		if r.OutTransactionID != nil {
			targetID, direction = r.ToAccountID, "in"
		}
		source, hasSource := names[src.AccountID]
		target, hasTarget := names[targetID]
		if !hasSource || !hasTarget || (accountID != "" && targetID != accountID) {
			continue
		}
		var home PlanAccount
		if a := accountByID(plan, src.AccountID); a != nil {
			home = *a
		}
		candidate, err := findLinkCandidate(ctx, userID, src.BookingDate, src.Amount, home, targetID)
		if err != nil {
			return nil, err
		}
		views = append(views, NeedsAmountView{
			TransferID: r.ID, SourceTransactionID: src.ID, SourceAccountID: src.AccountID, SourceAccountName: source.Name,
			TargetAccountID: targetID, TargetAccountName: target.Name, TargetCurrency: target.Currency, Direction: direction,
			BookingDate: src.BookingDate, Amount: src.Amount, Currency: src.Currency, Description: src.Description,
			LinkCandidate: candidate,
		})
	}
	slices.SortStableFunc(views, func(a, b NeedsAmountView) int {
		return cmp.Or(js.Compare(b.BookingDate, a.BookingDate), js.Compare(a.TransferID, b.TransferID))
	})
	return views, nil
}

// needsAmount is the transfer that waits for an amount, with its source side.
func needsAmount(ctx context.Context, userID, transferID string) (row *model.Transfer, outgoing bool, sourceID string, err error) {
	row, err = ownedTransfer(ctx, userID, transferID)
	if err == nil && row.Status != "needs_amount" {
		err = errs.New(errs.Conflict, "This transfer needs no amount.")
	}
	if err != nil {
		return nil, false, "", err
	}
	if id := cmp.Or(row.OutTransactionID, row.InTransactionID); id != nil {
		sourceID = *id
	}
	return row, row.OutTransactionID != nil, sourceID, nil
}

// ResolveNeedsAmount creates the counter-transaction of a needs_amount
// transfer. amount is the positive amount the target account booked, in its
// currency.
func ResolveNeedsAmount(ctx context.Context, userID, transferID string, amount int64) error {
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		row, outgoing, sourceID, err := needsAmount(ctx, userID, transferID)
		if err != nil {
			return err
		}
		if amount <= 0 {
			return errs.ForField(errs.Invalid, "Enter the amount that arrived, above zero.", "amount")
		}
		source, err := findTransaction(ctx, userID, sourceID)
		if err != nil {
			return err
		}
		plan, err := LoadPlanAccounts(ctx, userID)
		if err != nil {
			return err
		}
		targetID, signed, side := row.FromAccountID, -amount, "out_transaction_id"
		if outgoing {
			targetID, signed, side = row.ToAccountID, amount, "in_transaction_id"
		}
		home, target := accountByID(plan, source.AccountID), accountByID(plan, targetID)
		if home == nil || target == nil {
			return errs.NotFound("Account")
		}
		if !canMirrorOnto(*target, source.BookingDate) {
			return errs.New(errs.Conflict, "The receiving account is no longer filled from transfers.")
		}
		// A booked row that may be the real counterpart: link it instead of booking a second one.
		counterpart, err := findLinkCandidate(ctx, userID, source.BookingDate, source.Amount, *home, target.ID)
		if err != nil {
			return err
		}
		if counterpart != nil {
			return &LinkInsteadError{
				Cause: &errs.Error{Code: errs.Conflict, Name: "LinkInsteadError",
					Message: "The receiving account has a payment on " + counterpart.BookingDate + " that may be the other side of this transfer. Link it instead of entering an amount."},
				CandidateID: counterpart.ID,
			}
		}
		values := mirrorValues(userID, source.ID, PlannedMirror{
			AccountID: target.ID, BookingDate: source.BookingDate, ValueDate: source.ValueDate, Amount: signed,
			Currency: target.Currency, CounterpartyName: home.Name, CounterpartyIBAN: home.IBAN,
			Description: source.Description, Reference: source.Reference, ReferenceType: source.ReferenceType,
		})
		id := db.ID()
		values["id"] = id
		// Read back into the change log, so it comes from the application's clock.
		values["created_at"], values["updated_at"] = clock.Now(), clock.Now()
		n, err := db.InsertOn(ctx, "transactions", values, mirrorConflict)
		if err != nil {
			return err
		}
		if n == 0 {
			return errs.New(errs.Conflict, "The other side of this transfer already exists.")
		}
		mirror, err := findTransaction(ctx, userID, id)
		if err != nil {
			return err
		}
		if _, err := audit.Record(ctx, audit.Entry{UserID: userID, Action: "transaction.create", EntityID: mirror.ID,
			Summary: audit.TransactionSummary(mirror.CounterpartyName, mirror.BookingDate), After: mirrorSnapshot(*mirror)}); err != nil {
			return err
		}
		_, err = db.Update(ctx, "transfers", db.Values{"status": "linked", "method": "mirrored", side: mirror.ID}, "id = ?", row.ID)
		return err
	})
}

// LinkNeedsAmountTo links the source of a needs-amount transfer to a booked row
// of the receiving account instead of creating a counter-transaction. It
// returns the transfer's id.
func LinkNeedsAmountTo(ctx context.Context, userID, transferID, peerID string) (string, error) {
	return db.TxValue(ctx, locks.Ledger(userID), func(ctx context.Context) (string, error) {
		row, outgoing, sourceID, err := needsAmount(ctx, userID, transferID)
		if err != nil {
			return "", err
		}
		peer, err := findTransaction(ctx, userID, peerID)
		if err != nil {
			return "", err
		}
		targetID := row.FromAccountID
		if outgoing {
			targetID = row.ToAccountID
		}
		if peer.AccountID != targetID {
			return "", errs.New(errs.Invalid, "Choose a payment of the receiving account.")
		}
		if outgoing {
			return LinkManually(ctx, userID, sourceID, peer.ID)
		}
		return LinkManually(ctx, userID, peer.ID, sourceID)
	})
}

const (
	CandidateWindowDays = 10
	maxCandidates       = 25
)

type TransferCandidate struct {
	ID               string  `db:"id" json:"id"`
	AccountID        string  `db:"account_id" json:"accountId"`
	AccountName      string  `db:"account_name" json:"accountName"`
	BookingDate      string  `db:"booking_date" json:"bookingDate"`
	Amount           int64   `db:"amount" json:"amount"`
	Currency         string  `db:"currency" json:"currency"`
	CounterpartyName *string `db:"counterparty_name" json:"counterpartyName"`
	Description      *string `db:"description" json:"description"`
	// Exact: the amount equals the transaction's (or its original amount in this currency).
	Exact bool `db:"-" json:"exact"`
	// Days between the two booking dates.
	Days int `db:"-" json:"days"`
}

// TransferCandidates are rows on the user's other accounts that could be the
// other side of a transaction: opposite sign, within ten days, not part of a
// transfer yet. Equal amounts come first, then the closest date.
func TransferCandidates(ctx context.Context, userID, transactionID string) ([]TransferCandidate, error) {
	subject, err := db.First[PlanTransaction](ctx, "SELECT "+planColumns+" FROM transactions t WHERE t.user_id = ? AND t.id = ? LIMIT 1", userID, transactionID)
	if err != nil {
		return nil, err
	}
	if subject == nil {
		return nil, errs.NotFound("Transaction")
	}
	if subject.Source == "mirror" {
		return []TransferCandidate{}, nil
	}
	direction := "t.amount < 0"
	if subject.Amount < 0 {
		direction = "t.amount > 0"
	}
	rows, err := db.All[TransferCandidate](ctx, "SELECT t.id, t.account_id, a.name AS account_name, t.booking_date, t.amount, t.currency, t.counterparty_name, t.description"+
		" FROM transactions t INNER JOIN accounts a ON a.id = t.account_id WHERE t.user_id = ? AND a.user_id = ? AND t.account_id <> ? AND t.source <> 'mirror' AND "+
		direction+" AND t.booking_date >= ? AND t.booking_date <= ? AND "+NotInLinkedTransfer("t")+" ORDER BY t.booking_date ASC, t.seq DESC, t.id DESC",
		userID, userID, subject.AccountID, ShiftDate(subject.BookingDate, -CandidateWindowDays), ShiftDate(subject.BookingDate, CandidateWindowDays))
	if err != nil {
		return nil, err
	}
	for i := range rows {
		r := &rows[i]
		r.Exact = sameSize(CounterAmount(*subject, PlanAccount{Currency: r.Currency}), r.Amount)
		r.Days = daysApart(subject.BookingDate, r.BookingDate)
	}
	rank := func(exact bool) int {
		if exact {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(rows, func(a, b TransferCandidate) int {
		return cmp.Or(cmp.Compare(rank(a.Exact), rank(b.Exact)), cmp.Compare(a.Days, b.Days), js.Compare(a.ID, b.ID))
	})
	return rows[:min(len(rows), maxCandidates)], nil
}

// RemoveMirrors deletes the mirrors on an account and the needs-amount rows
// waiting for it (the toggle went off). It runs inside the caller's transaction
// and returns how many mirrors went.
func RemoveMirrors(ctx context.Context, userID, accountID string) (int, error) {
	if _, err := db.Delete(ctx, "transfers", "user_id = ? AND status = 'needs_amount' AND ((out_transaction_id IS NOT NULL AND to_account_id = ?) OR (in_transaction_id IS NOT NULL AND from_account_id = ?))",
		userID, accountID, accountID); err != nil {
		return 0, err
	}
	n, err := db.Delete(ctx, "transactions", "user_id = ? AND account_id = ? AND source = 'mirror'", userID, accountID)
	return int(n), err
}

type Suggestion struct {
	// Count of transfers on other accounts that name this account's IBAN and have no counter-transaction.
	Count int `json:"count"`
}

// FillSuggestion says, for an account that was never imported and is not filled
// from transfers, how many transfers to or from its IBAN show up on the user's
// other accounts. Nil when filling is not possible or nothing was found.
func FillSuggestion(ctx context.Context, userID, accountID string) (*Suggestion, error) {
	accounts, err := LoadPlanAccounts(ctx, userID)
	if err != nil {
		return nil, err
	}
	account := accountByID(accounts, accountID)
	if account == nil {
		return nil, errs.NotFound("Account")
	}
	if account.FillFromTransfers || account.Archived || len(ibansOf(*account)) == 0 || account.Type == "pillar_3a" || account.HasPortfolios {
		return nil, nil
	}
	imported, err := db.First[string](ctx, "SELECT id FROM imports WHERE user_id = ? AND account_id = ? LIMIT 1", userID, accountID)
	if err != nil || imported != nil {
		return nil, err
	}
	dates, err := db.All[string](ctx, "SELECT t.booking_date FROM transactions t WHERE t.user_id = ? AND t.account_id <> ? AND t.source <> 'mirror' AND "+
		counterpartyIBANIn("t")+" AND not exists (select 1 from transfers where transfers.out_transaction_id = t.id or transfers.in_transaction_id = t.id)",
		userID, accountID, ibansOf(*account))
	if err != nil {
		return nil, err
	}
	if account.OpeningDate != nil {
		dates = slices.DeleteFunc(dates, func(d string) bool { return d < *account.OpeningDate })
	}
	if len(dates) == 0 {
		return nil, nil
	}
	return &Suggestion{Count: len(dates)}, nil
}

// EnableFill turns on fill-from-transfers for an account and backfills its history.
func EnableFill(ctx context.Context, userID, accountID string) (LinkResult, error) {
	return db.TxValue(ctx, locks.Ledger(userID), func(ctx context.Context) (LinkResult, error) {
		var none LinkResult
		accounts, err := LoadPlanAccounts(ctx, userID)
		if err != nil {
			return none, err
		}
		account := accountByID(accounts, accountID)
		switch {
		case account == nil:
			return none, errs.NotFound("Account")
		case account.Archived:
			return none, errs.New(errs.Invalid, "An archived account cannot be filled from transfers. Restore it first.")
		case account.Type == "pillar_3a" || account.HasPortfolios:
			return none, errs.New(errs.Invalid, "Pillar 3a accounts cannot be filled from transfers.")
		case len(ibansOf(*account)) == 0:
			return none, errs.ForField(errs.Invalid, "The account needs an IBAN or a top-up IBAN to be filled from transfers.", "iban")
		}
		if _, err := db.Update(ctx, "accounts", db.Values{"fill_from_transfers": true}, "user_id = ? AND id = ?", userID, accountID); err != nil {
			return none, err
		}
		if err := audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "account.update", EntityID: accountID, Summary: &account.Name},
			audit.Snapshot{"fillFromTransfers": account.FillFromTransfers}, audit.Snapshot{"fillFromTransfers": true}); err != nil {
			return none, err
		}
		return LinkTransfersInTx(ctx, userID, LinkScope{TargetAccountID: accountID})
	})
}

// CountMirrors is the number of mirrors on an account.
func CountMirrors(ctx context.Context, userID, accountID string) (int, error) {
	n, err := db.Value[int64](ctx, "SELECT count(*) FROM transactions WHERE user_id = ? AND account_id = ? AND source = 'mirror'", userID, accountID)
	return int(n), err
}
