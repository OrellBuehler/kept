package transfers

import (
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/locks"
)

const chunk = 500

// counterpartyIBANIn is the SQL condition that the row's counterparty IBAN is
// one of the normalized IBANs, given as its one argument (at least one).
func counterpartyIBANIn(alias string) string {
	return "upper(replace(" + alias + ".counterparty_iban, ' ', '')) IN (?)"
}

// LoadPlanAccounts is the user's accounts as the linking sees them.
func LoadPlanAccounts(ctx context.Context, userID string) ([]PlanAccount, error) {
	withPortfolios, err := db.All[string](ctx, "SELECT account_id FROM portfolios WHERE user_id = ?", userID)
	if err != nil {
		return nil, err
	}
	type row struct {
		PlanAccount
		DepositIBAN *string `db:"deposit_iban"`
	}
	rows, err := db.All[row](ctx, "SELECT id, name, currency, type, iban, deposit_iban, opening_date, fill_from_transfers, archived FROM accounts WHERE user_id = ?", userID)
	if err != nil {
		return nil, err
	}
	owners := jsonx.NewSet(withPortfolios...)
	out := make([]PlanAccount, len(rows))
	for i, r := range rows {
		a := r.PlanAccount
		if a.IBAN != nil && *a.IBAN != "" {
			v := iban.Normalize(*a.IBAN)
			a.IBAN = &v
		} else {
			a.IBAN = nil
		}
		if r.DepositIBAN != nil && *r.DepositIBAN != "" && a.Type != "pillar_3a" {
			v := iban.Normalize(*r.DepositIBAN)
			a.TopUpIBAN = &v
		}
		a.HasPortfolios = owners.Has(a.ID)
		out[i] = a
	}
	return out, nil
}

// OwnIBANs maps normalized IBAN to account id for the user's accounts,
// archived ones included: an account's own IBAN and the IBAN it is topped up
// through. A pillar 3a deposit IBAN (a QR-IBAN) does not count: it is shared by
// many customers, and those payments are recognised by their reference.
func OwnIBANs(ctx context.Context, userID string) (map[string]string, error) {
	accounts, err := LoadPlanAccounts(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for v, a := range accountsByIBAN(accounts) {
		out[v] = a.ID
	}
	return out, nil
}

var planColumns = db.Cols[PlanTransaction]("t")

type claim struct {
	Out    *string `db:"out_transaction_id"`
	In     *string `db:"in_transaction_id"`
	Status string  `db:"status"`
}

func (c claim) addTo(s jsonx.Set) {
	if c.Out != nil {
		s.Add(*c.Out)
	}
	if c.In != nil {
		s.Add(*c.In)
	}
}

// TransferClaims returns the ids of transactions that appear in a transfers row
// of the user: taken for linked and dismissed rows, pending for rows that wait
// for an amount (those may still pair with a real counterpart).
func TransferClaims(ctx context.Context, userID string) (taken, pending jsonx.Set, err error) {
	rows, err := db.All[claim](ctx, "SELECT out_transaction_id, in_transaction_id, status FROM transfers WHERE user_id = ?", userID)
	if err != nil {
		return nil, nil, err
	}
	taken, pending = jsonx.Set{}, jsonx.Set{}
	for _, r := range rows {
		if r.Status == "needs_amount" {
			r.addTo(pending)
		} else {
			r.addTo(taken)
		}
	}
	return taken, pending, nil
}

type LinkScope struct {
	// TransactionIDs are rows to look at as sources; nil is "not given".
	TransactionIDs []string `json:"transactionIds"`
	// SourceAccountID: every row of this account is looked at as a source.
	SourceAccountID string `json:"sourceAccountId"`
	// TargetAccountID: every row, on any account, that names this account's
	// IBAN is looked at as a source.
	TargetAccountID string `json:"targetAccountId"`
	// From and To are booking-date bounds for the sources, inclusive.
	From string `json:"from"`
	To   string `json:"to"`
}

type LinkResult struct {
	// Paired: existing rows on both sides, now linked.
	Paired int `json:"paired"`
	// Mirrored: counter-transactions created.
	Mirrored int `json:"mirrored"`
	// NeedsAmount: FX transfers waiting for the received amount.
	NeedsAmount int `json:"needsAmount"`
}

func (r *LinkResult) add(o LinkResult) {
	r.Paired += o.Paired
	r.Mirrored += o.Mirrored
	r.NeedsAmount += o.NeedsAmount
}

func loadSources(ctx context.Context, userID string, scope LinkScope, accounts []PlanAccount) ([]PlanTransaction, error) {
	base := "SELECT " + planColumns + " FROM transactions t WHERE t.user_id = ? AND t.source <> 'mirror' AND t.counterparty_iban IS NOT NULL"
	args := []any{userID}
	if scope.From != "" {
		base += " AND t.booking_date >= ?"
		args = append(args, scope.From)
	}
	if scope.To != "" {
		base += " AND t.booking_date <= ?"
		args = append(args, scope.To)
	}
	var found []PlanTransaction
	seen := jsonx.Set{}
	pick := func(extra string, more ...any) error {
		rows, err := db.All[PlanTransaction](ctx, base+extra, append(slices.Clone(args), more...)...)
		for _, r := range rows {
			if !seen.Has(r.ID) {
				seen.Add(r.ID)
				found = append(found, r)
			}
		}
		return err
	}
	if scope.TransactionIDs == nil && scope.SourceAccountID == "" && scope.TargetAccountID == "" {
		if err := pick(""); err != nil {
			return nil, err
		}
	}
	for _, ids := range db.Chunks(scope.TransactionIDs, chunk) {
		if err := pick(" AND t.id IN (?)", ids); err != nil {
			return nil, err
		}
	}
	if scope.SourceAccountID != "" {
		if err := pick(" AND t.account_id = ?", scope.SourceAccountID); err != nil {
			return nil, err
		}
	}
	if scope.TargetAccountID != "" {
		if target := accountByID(accounts, scope.TargetAccountID); target != nil {
			if ibans := ibansOf(*target); len(ibans) > 0 {
				if err := pick(" AND "+counterpartyIBANIn("t"), ibans); err != nil {
					return nil, err
				}
			}
		}
	}
	return found, nil
}

func loadCandidates(ctx context.Context, userID string, sources []PlanTransaction, accounts []PlanAccount) ([]PlanTransaction, error) {
	byIBAN := accountsByIBAN(accounts)
	targetIDs := jsonx.Set{}
	earliest, latest := "9999-12-31", "0000-01-01"
	for _, s := range sources {
		target := byIBAN[normalized(s.CounterpartyIBAN)]
		if target == nil {
			continue
		}
		targetIDs.Add(target.ID)
		earliest, latest = min(earliest, s.BookingDate), max(latest, s.BookingDate)
	}
	if len(targetIDs) == 0 {
		return nil, nil
	}
	return db.All[PlanTransaction](ctx, "SELECT "+planColumns+" FROM transactions t WHERE t.user_id = ? AND t.source <> 'mirror' AND t.account_id IN (?) AND t.booking_date >= ? AND t.booking_date <= ?",
		userID, targetIDs.Sorted(), ShiftDate(earliest, -LinkWindowDays), ShiftDate(latest, LinkWindowDays))
}

// dropWaiting deletes the needs-amount rows of these transactions: their counter-side exists now.
func dropWaiting(ctx context.Context, userID string, ids ...string) error {
	_, err := db.Delete(ctx, "transfers", "user_id = ? AND status = 'needs_amount' AND (out_transaction_id IN (?) OR in_transaction_id IN (?))", userID, ids, ids)
	return err
}

// mirrorValues is the row of a counter-transaction.
func mirrorValues(userID, sourceID string, m PlannedMirror) db.Values {
	return db.Values{
		"user_id": userID, "account_id": m.AccountID, "import_id": nil, "source": "mirror",
		"external_id": "mirror:" + sourceID, "mirror_of_id": sourceID,
		"booking_date": m.BookingDate, "value_date": m.ValueDate, "amount": m.Amount, "currency": m.Currency,
		"counterparty_name": m.CounterpartyName, "counterparty_iban": m.CounterpartyIBAN,
		"description": m.Description, "reference": m.Reference, "reference_type": m.ReferenceType, "reversal": false,
	}
}

const mirrorConflict = "ON CONFLICT (account_id, external_id) DO NOTHING"

func apply(ctx context.Context, userID string, link PlannedLink) error {
	switch link.Kind {
	case KindPair:
		if err := dropWaiting(ctx, userID, link.SourceID, *link.CandidateID); err != nil {
			return err
		}
	case KindMirror:
		if err := dropWaiting(ctx, userID, link.SourceID); err != nil {
			return err
		}
	}
	outID, inID := link.OutTransactionID, link.InTransactionID
	status, method := "linked", "paired"
	switch link.Kind {
	case KindMirror:
		method = "mirrored"
		v := mirrorValues(userID, link.SourceID, *link.Mirror)
		id := db.ID()
		v["id"] = id
		n, err := db.InsertOn(ctx, "transactions", v, mirrorConflict)
		if err != nil {
			return err
		}
		if n == 0 {
			if id, err = db.Value[string](ctx, "SELECT id FROM transactions WHERE account_id = ? AND external_id = ? LIMIT 1", link.Mirror.AccountID, "mirror:"+link.SourceID); err != nil {
				return err
			}
		}
		if outID == nil {
			outID = &id
		} else {
			inID = &id
		}
	case KindNeedsAmount:
		status, method = "needs_amount", "mirrored"
	}
	_, err := db.Insert(ctx, "transfers", db.Values{
		"user_id": userID, "out_transaction_id": outID, "in_transaction_id": inID, "status": status, "method": method,
		"from_account_id": link.FromAccountID, "to_account_id": link.ToAccountID,
	})
	return err
}

// LinkTransfers looks at the rows selected by scope (all of the user's rows
// without one) and links the transfers between the user's own accounts: pairs
// the two booked sides, or mirrors the missing one onto an account that is
// filled from transfers (see PlanLinks). Rows that already have a transfers
// row, dismissed ones included, are left alone; a row waiting for an amount
// pairs with its real counterpart once that shows up. This one opens its own
// transaction; LinkTransfersInTx runs inside one you already hold.
func LinkTransfers(ctx context.Context, userID string, scope LinkScope) (LinkResult, error) {
	return db.TxValue(ctx, locks.Ledger(userID), func(ctx context.Context) (LinkResult, error) {
		return LinkTransfersInTx(ctx, userID, scope)
	})
}

// LinkTransfersInTx is LinkTransfers inside a transaction that holds locks.Ledger.
func LinkTransfersInTx(ctx context.Context, userID string, scope LinkScope) (LinkResult, error) {
	var result LinkResult
	accounts, err := LoadPlanAccounts(ctx, userID)
	if err != nil {
		return result, err
	}
	sources, err := loadSources(ctx, userID, scope, accounts)
	if err != nil || len(sources) == 0 {
		return result, err
	}
	taken, pending, err := TransferClaims(ctx, userID)
	if err != nil {
		return result, err
	}
	candidates, err := loadCandidates(ctx, userID, sources, accounts)
	if err != nil {
		return result, err
	}
	for _, link := range PlanLinks(PlanInput{Sources: sources, Candidates: candidates, Accounts: accounts, Taken: taken, Pending: pending}) {
		if err := apply(ctx, userID, link); err != nil {
			return LinkResult{}, err
		}
		switch link.Kind {
		case KindPair:
			result.Paired++
		case KindMirror:
			result.Mirrored++
		default:
			result.NeedsAmount++
		}
	}
	return result, nil
}

// LinkAfterWrite runs after rows were written to accountID: it looks at them as
// sources, and at rows on other accounts that name this account's IBAN near
// their dates, so a late counterpart pairs with what is already there. It runs
// inside the transaction that wrote the rows.
func LinkAfterWrite(ctx context.Context, userID, accountID string, transactionIDs, dates []string) (LinkResult, error) {
	if len(transactionIDs) == 0 {
		return LinkResult{}, nil
	}
	return LinkTransfersInTx(ctx, userID, LinkScope{
		TransactionIDs:  transactionIDs,
		TargetAccountID: accountID,
		From:            ShiftDate(slices.Min(dates), -LinkWindowDays),
		To:              ShiftDate(slices.Max(dates), LinkWindowDays),
	})
}
