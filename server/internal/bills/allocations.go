package bills

import (
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/locks"
)

type AllocationView struct {
	ID          string             `json:"id"`
	BillID      string             `json:"billId"`
	Amount      int64              `json:"amount"`
	Origin      string             `json:"origin"`
	CreatedAt   int64              `json:"createdAt"`
	Transaction TransactionDisplay `json:"transaction"`
}

// PaymentRow is a payment as an allocation reads it.
type PaymentRow struct {
	ID               string  `db:"id" json:"id"`
	Source           string  `db:"source" json:"source"`
	BookingDate      string  `db:"booking_date" json:"bookingDate"`
	Amount           int64   `db:"amount" json:"amount"`
	Currency         string  `db:"currency" json:"currency"`
	Reference        *string `db:"reference" json:"reference"`
	CounterpartyIBAN *string `db:"counterparty_iban" json:"counterpartyIban"`
	CounterpartyName *string `db:"counterparty_name" json:"counterpartyName"`
}

func ToMatchTransaction(tx PaymentRow) MatchTransaction {
	return MatchTransaction{ID: tx.ID, BookingDate: tx.BookingDate, Amount: tx.Amount, Currency: tx.Currency,
		Reference: tx.Reference, CounterpartyIBAN: tx.CounterpartyIBAN, CounterpartyName: tx.CounterpartyName}
}

// LoadAllocations is every allocation of the user; the engine needs them across all bills.
func LoadAllocations(ctx context.Context, userID string) ([]Allocation, error) {
	return db.All[Allocation](ctx, "SELECT bill_id, transaction_id, amount FROM bill_allocations WHERE user_id = ?", userID)
}

// LockedPaymentRow reads the transaction to allocate against after taking its
// row lock: a manual payment's edit (under the ledger lock) checks the
// allocations after taking the same lock, so the two cannot both pass on stale
// reads.
func LockedPaymentRow(ctx context.Context, userID, transactionID string) (PaymentRow, error) {
	if err := locks.TransactionRow(ctx, userID, transactionID); err != nil {
		return PaymentRow{}, err
	}
	row, err := db.First[PaymentRow](ctx, "SELECT "+db.Cols[PaymentRow]("")+" FROM transactions WHERE user_id = ? AND id = ? LIMIT 1", userID, transactionID)
	if err != nil {
		return PaymentRow{}, err
	}
	if row == nil {
		return PaymentRow{}, errs.NotFound("Transaction")
	}
	return *row, nil
}

type Created struct {
	ID string `json:"id"`
}

// allocateAtomically reads the bill and the transaction, validates against the
// existing allocations and writes in one transaction, so a concurrent allocation
// cannot slip between the check and the insert. amountFor runs on the bill read
// inside the transaction.
func allocateAtomically(ctx context.Context, userID, billID, transactionID string, amountFor func(View) (int64, error), origin string) (Created, error) {
	// The checks read every other allocation; under PostgreSQL two concurrent
	// allocations would both pass them without this lock.
	return db.TxValue(ctx, locks.Bills(userID), func(ctx context.Context) (Created, error) {
		bill, err := Get(ctx, userID, billID)
		if err != nil {
			return Created{}, err
		}
		amount, err := amountFor(bill)
		if err != nil {
			return Created{}, err
		}
		out, err := allocateLocked(ctx, userID, bill, transactionID, amount, origin)
		if err == nil {
			announce(ctx, userID, billID)
		}
		return out, err
	})
}

func allocateLocked(ctx context.Context, userID string, bill View, transactionID string, amount int64, origin string) (Created, error) {
	row, err := LockedPaymentRow(ctx, userID, transactionID)
	if err != nil {
		return Created{}, err
	}
	out, err := AllocateRow(ctx, userID, bill, row, amount, origin, "")
	if err != nil {
		return Created{}, err
	}
	return out, recordAllocation(ctx, userID, bill, out.ID, row.ID, amount, origin)
}

// Allocate allocates (part of) a transaction to a bill. The amount is signed in
// the bill's direction; the pure engine validates it against the bill and every
// other allocation of the transaction.
func Allocate(ctx context.Context, userID, billID, transactionID string, amount int64, origin string) (Created, error) {
	return allocateAtomically(ctx, userID, billID, transactionID, func(View) (int64, error) { return amount, nil }, origin)
}

// AllocateInTx is Allocate inside a transaction that was started with the bills
// lock: the checks read every other allocation. It does not announce the change;
// the caller does that after the commit.
func AllocateInTx(ctx context.Context, userID, billID, transactionID string, amount int64, origin string) (Created, error) {
	bill, err := Get(ctx, userID, billID)
	if err != nil {
		return Created{}, err
	}
	return allocateLocked(ctx, userID, bill, transactionID, amount, origin)
}

// recordAllocation writes the change log entry of a new allocation; an automatic
// match is told apart from a manual one.
func recordAllocation(ctx context.Context, userID string, bill View, id, transactionID string, amount int64, origin string) error {
	action := "allocation.create"
	if origin == "auto" {
		action = "allocation.auto_match"
	}
	_, err := audit.Record(ctx, audit.Entry{UserID: userID, Action: action, EntityID: id, Summary: Summary(bill),
		After: AllocationSnapshot(AllocationData{BillID: bill.ID, TransactionID: transactionID, Amount: amount, Origin: origin})})
	return err
}

// AllocateRow checks and inserts an allocation, without a change log entry.
// restoreID is the id of an allocation that a revert puts back, "" for a new one.
func AllocateRow(ctx context.Context, userID string, bill View, row PaymentRow, amount int64, origin, restoreID string) (Created, error) {
	if row.Source == "mirror" {
		return Created{}, errs.ForField(errs.Invalid, "A payment Kept added from a transfer cannot be linked to a bill.", "transactionId")
	}
	related, err := db.All[Allocation](ctx, "SELECT bill_id, transaction_id, amount FROM bill_allocations WHERE user_id = ? AND (bill_id = ? OR transaction_id = ?)", userID, bill.ID, row.ID)
	if err != nil {
		return Created{}, err
	}
	if slices.ContainsFunc(related, func(a Allocation) bool { return a.BillID == bill.ID && a.TransactionID == row.ID }) {
		return Created{}, errs.ForField(errs.Conflict, "This payment is already linked to the bill.", "transactionId")
	}
	if problem := ValidateAllocation(ToMatchBill(bill), ToMatchTransaction(row), amount, related); problem != "" {
		return Created{}, errs.ForField(errs.Invalid, problem, "amount")
	}
	const dismissal = "user_id = ? AND bill_id = ? AND transaction_id = ?"
	if origin == "auto" && restoreID == "" {
		// A dismissal may have landed after the plan was computed; it wins.
		dismissed, err := db.First[string](ctx, "SELECT id FROM match_dismissals WHERE "+dismissal+" LIMIT 1", userID, bill.ID, row.ID)
		if err != nil {
			return Created{}, err
		}
		if dismissed != nil {
			return Created{}, errs.ForField(errs.Conflict, "This pair was dismissed.", "transactionId")
		}
	} else if _, err := db.Delete(ctx, "match_dismissals", dismissal, userID, bill.ID, row.ID); err != nil {
		// Allocating a pair that was dismissed means the user changed their mind;
		// so does putting back an allocation whose removal dismissed the pair.
		return Created{}, err
	}
	values := db.Values{"user_id": userID, "bill_id": bill.ID, "transaction_id": row.ID, "amount": amount, "origin": origin}
	if restoreID != "" {
		values["id"] = restoreID
	}
	id, err := db.Insert(ctx, "bill_allocations", values)
	return Created{id}, err
}

// AllocateFromInput is Allocate with the amount typed in the bill's currency
// (may be negative for refunds).
func AllocateFromInput(ctx context.Context, userID, billID, transactionID, amountText, origin string) (Created, error) {
	return allocateAtomically(ctx, userID, billID, transactionID, func(bill View) (int64, error) {
		v, problem := form.ParseMoney(amountText, bill.Currency)
		if problem != "" {
			return 0, errs.ForField(errs.Invalid, problem, "amount")
		}
		return v, nil
	}, origin)
}

// ListAllocations is the payments linked to a bill, newest booking first.
func ListAllocations(ctx context.Context, userID, billID string) ([]AllocationView, error) {
	if _, err := Get(ctx, userID, billID); err != nil {
		return nil, err
	}
	type row struct {
		AllocationID     string     `db:"allocation_id"`
		AllocationAmount int64      `db:"allocation_amount"`
		Origin           string     `db:"origin"`
		AllocatedAt      db.Instant `db:"allocated_at"`
		ID               string     `db:"id"`
		AccountID        string     `db:"account_id"`
		AccountName      string     `db:"account_name"`
		BookingDate      string     `db:"booking_date"`
		Amount           int64      `db:"amount"`
		Currency         string     `db:"currency"`
		CounterpartyName *string    `db:"counterparty_name"`
		Description      *string    `db:"description"`
		Reference        *string    `db:"reference"`
	}
	rows, err := db.All[row](ctx, "SELECT ba.id AS allocation_id, ba.amount AS allocation_amount, ba.origin, ba.created_at AS allocated_at, "+
		transactionDisplayColumns+" FROM bill_allocations ba JOIN transactions t ON t.id = ba.transaction_id JOIN accounts a ON a.id = t.account_id "+
		"WHERE ba.user_id = ? AND t.user_id = ? AND ba.bill_id = ? ORDER BY t.booking_date DESC, ba.created_at DESC, ba.id DESC", userID, userID, billID)
	if err != nil {
		return nil, err
	}
	out := make([]AllocationView, len(rows))
	for i, r := range rows {
		out[i] = AllocationView{ID: r.AllocationID, BillID: billID, Amount: r.AllocationAmount, Origin: r.Origin, CreatedAt: r.AllocatedAt.Ms(),
			Transaction: TransactionDisplay{r.ID, r.AccountID, r.AccountName, r.BookingDate, r.Amount, r.Currency,
				r.CounterpartyName, r.Description, r.Reference}}
	}
	return out, nil
}
