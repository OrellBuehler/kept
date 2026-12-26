package externalapi

import (
	"context"
	"math"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/visibility"
)

type Transaction struct {
	ID          string `json:"id"`
	AccountID   string `json:"accountId"`
	BookingDate string `json:"bookingDate"`
	// Amount in minor units, negative for outgoing.
	Amount           int64   `json:"amount"`
	Currency         string  `json:"currency"`
	CounterpartyName *string `json:"counterpartyName"`
	Description      *string `json:"description"`
	CategoryID       *string `json:"categoryId"`
	// BillIDs are the bills this payment is allocated to.
	BillIDs   []string `json:"billIds"`
	URL       string   `json:"url"`
	UpdatedAt string   `json:"updatedAt"`
	// Splits are parts filed under other categories; CategoryID covers the rest. Empty when not split.
	Splits []Split `json:"splits"`
}

type Split struct {
	CategoryID *string `json:"categoryId"`
	Amount     int64   `json:"amount"`
}

type SplitDetail struct {
	CategoryID *string `json:"categoryId"`
	Amount     int64   `json:"amount"`
	Note       *string `json:"note"`
}

// visibleSplits gives a restricted credential the parts of categories it may
// see, and no other.
func visibleSplits(ctx context.Context, userID string, v *visibility.Visibility, ids []string) (map[string][]SplitDetail, error) {
	all, err := ledger.SplitsOf(ctx, userID, ids)
	out := map[string][]SplitDetail{}
	for id, list := range all {
		for _, s := range list {
			if v.CategoryAllowed(s.CategoryID) {
				out[id] = append(out[id], SplitDetail{s.CategoryID, s.Amount, s.Note})
			}
		}
	}
	return out, err
}

// TransactionDetail is what the MCP server shows on top of the REST shape: the
// owner's note (never IBANs or references).
type TransactionDetail struct {
	ID               string        `json:"id"`
	AccountID        string        `json:"accountId"`
	BookingDate      string        `json:"bookingDate"`
	Amount           int64         `json:"amount"`
	Currency         string        `json:"currency"`
	CounterpartyName *string       `json:"counterpartyName"`
	Description      *string       `json:"description"`
	Note             *string       `json:"note"`
	CategoryID       *string       `json:"categoryId"`
	Splits           []SplitDetail `json:"splits"`
	BillIDs          []string      `json:"billIds"`
	URL              string        `json:"url"`
	UpdatedAt        string        `json:"updatedAt"`
}

const maxSearch = 100

type TransactionsQuery struct {
	Paging
	From       *string `json:"from"`
	To         *string `json:"to"`
	CategoryID *string `json:"categoryId"`
	AccountID  *string `json:"accountId"`
	// Uncategorized keeps only payments without a category (true) or with one (false).
	Uncategorized *bool `json:"uncategorized"`
	// Unmatched keeps only payments no bill is allocated to (true) or that are allocated to one (false).
	Unmatched *bool   `json:"unmatched"`
	Q         *string `json:"q"`
	Sort      *string `json:"sort"`
	Order     *string `json:"order"`
}

func flagParam(p *form.Parser, name string) *bool {
	s := p.Maybe(name).OneOf([]string{"true", "false"}, "Use true or false.").Ptr()
	if s == nil {
		return nil
	}
	v := *s == "true"
	return &v
}

func oneOf(p *form.Parser, name string, options []string) *string {
	message := "Use one of: "
	for i, o := range options {
		if i > 0 {
			message += ", "
		}
		message += o
	}
	return p.Maybe(name).OneOf(options, message+".").Ptr()
}

func ParseTransactionsQuery(p *form.Parser) TransactionsQuery {
	q := TransactionsQuery{Paging: parsePaging(p)}
	q.From, q.To = dateParam(p, "from"), dateParam(p, "to")
	q.CategoryID = p.Maybe("categoryId").Min(1).Max(64).Ptr()
	q.AccountID = p.Maybe("accountId").Min(1).Max(64).Ptr()
	q.Uncategorized, q.Unmatched = flagParam(p, "uncategorized"), flagParam(p, "unmatched")
	q.Q = p.Maybe("q").Max(maxSearch).Trim().Ptr()
	q.Sort = oneOf(p, "sort", ledger.PaymentSorts)
	q.Order = oneOf(p, "order", ledger.SortOrders)
	return q
}

type transactionRow struct {
	ID               string     `db:"id"`
	AccountID        string     `db:"account_id"`
	BookingDate      string     `db:"booking_date"`
	Seq              int64      `db:"seq"`
	Amount           int64      `db:"amount"`
	Currency         string     `db:"currency"`
	CounterpartyName *string    `db:"counterparty_name"`
	Description      *string    `db:"description"`
	Note             *string    `db:"note"`
	CategoryID       *string    `db:"category_id"`
	UpdatedAt        db.Instant `db:"updated_at"`
}

var transactionColumns = db.Cols[transactionRow]("t")

type allocated struct {
	billIDs []string
	// changedAt is the latest change to one of the allocations (allocating does not touch the transaction row).
	changedAt db.Instant
}

func allocatedBills(ctx context.Context, userID string, ids []string) (map[string]*allocated, error) {
	out := map[string]*allocated{}
	if len(ids) == 0 {
		return out, nil
	}
	type row struct {
		TransactionID string     `db:"transaction_id"`
		BillID        string     `db:"bill_id"`
		UpdatedAt     db.Instant `db:"updated_at"`
	}
	rows, err := db.All[row](ctx, "SELECT transaction_id, bill_id, updated_at FROM bill_allocations WHERE user_id = ? AND transaction_id IN (?) ORDER BY bill_id", userID, ids)
	for _, r := range rows {
		a := out[r.TransactionID]
		if a == nil {
			a = &allocated{}
			out[r.TransactionID] = a
		}
		a.billIDs = append(a.billIDs, r.BillID)
		a.changedAt = max(a.changedAt, r.UpdatedAt)
	}
	return out, err
}

func detailOf(r transactionRow, a *allocated, splits []SplitDetail, origin string) TransactionDetail {
	bills, updated := []string{}, r.UpdatedAt
	if a != nil {
		bills, updated = a.billIDs, max(updated, a.changedAt)
	}
	return TransactionDetail{
		ID: r.ID, AccountID: r.AccountID, BookingDate: r.BookingDate, Amount: r.Amount, Currency: r.Currency,
		CounterpartyName: r.CounterpartyName, Description: r.Description, Note: r.Note, CategoryID: r.CategoryID,
		Splits: append([]SplitDetail{}, splits...), BillIDs: bills, URL: TransactionURL(origin, r.AccountID, r.ID), UpdatedAt: updated.ISO(),
	}
}

// AssertSortAllowed refuses sorting by account name without being allowed to read account names.
func AssertSortAllowed(grant *auth.Grant, q TransactionsQuery) error {
	if q.Sort != nil && *q.Sort == "account" && !grant.HasScope("accounts:read") {
		return apiError(403, "Sorting by account needs the accounts:read permission.")
	}
	return nil
}

// assertNotOrderedByHidden refuses what could only be answered from a hidden
// group: ordering by a hidden column hands it over one comparison at a time.
// Free text is not refused but narrowed (see searchColumns).
func assertNotOrderedByHidden(v *visibility.Visibility, q TransactionsQuery) error {
	sort := ""
	if q.Sort != nil {
		sort = *q.Sort
	}
	if sort == "amount" && Hides(v, "amounts") {
		return refuseHidden("amounts", "Sorting by amount")
	}
	if sort == "counterparty" && Hides(v, "counterparties") {
		return refuseHidden("counterparties", "Sorting by counterparty")
	}
	return nil
}

// searchColumns are the columns a free-text search may look at: the ones whose
// group is not hidden. Fails when there is none.
func searchColumns(v *visibility.Visibility) ([]string, error) {
	var out []string
	if !Hides(v, "descriptions") {
		out = append(out, "t.description")
	}
	if !Hides(v, "counterparties") {
		out = append(out, "t.counterparty_name")
	}
	if len(out) == 0 {
		return nil, refuseSearch()
	}
	return out, nil
}

const maxOffset = 1_000_000

func safeCount(v any) (int64, bool) {
	n, ok := v.(float64)
	return int64(n), ok && n >= 0 && n == math.Trunc(n) && n <= 1<<53-1
}

// ListTransactionDetails is newest booking date first (then insertion order,
// then id) unless sort and order say otherwise. By date the cursor is a keyset;
// for the other sorts it is an offset, so rows changing between two requests can
// shift a page. v is the credential's restriction: only transactions inside it
// exist as far as the credential is concerned.
func ListTransactionDetails(ctx context.Context, userID string, v *visibility.Visibility, q TransactionsQuery, origin string) (Page[TransactionDetail], error) {
	none := Page[TransactionDetail]{Items: []TransactionDetail{}}
	if err := assertNotOrderedByHidden(v, q); err != nil {
		return none, err
	}
	search := ""
	if q.Q != nil {
		search = *q.Q
	}
	var searched []string
	if search != "" {
		var err error
		if searched, err = searchColumns(v); err != nil {
			return none, err
		}
	}
	limit := DefaultLimit
	if q.Limit != nil {
		limit = *q.Limit
	}
	sort, order := "date", ""
	if q.Sort != nil {
		sort = *q.Sort
	}
	if q.Order != nil {
		order = *q.Order
	} else if order = "desc"; sort == "counterparty" || sort == "account" {
		order = "asc"
	}
	byDate := sort == "date"
	parts := 1
	if byDate {
		parts = 3
	}
	cursor, err := decodeCursor(q.Cursor, parts)
	if err != nil {
		return none, err
	}
	var offset int64
	var after []any
	if cursor != nil && !byDate {
		n, ok := safeCount(cursor[0])
		if !ok || n > maxOffset {
			return none, apiError(400, "Invalid cursor.")
		}
		offset = n
	}
	if cursor != nil && byDate {
		date, ok1 := cursor[0].(string)
		seq, ok2 := safeCount(cursor[1])
		id, ok3 := cursor[2].(string)
		if !ok1 || !datePart.MatchString(date) || !ok2 || !ok3 || js.Len(id) > 64 {
			return none, apiError(400, "Invalid cursor.")
		}
		after = []any{date, seq, id}
	}
	if q.AccountID != nil && !v.AccountAllowed(*q.AccountID) {
		return none, nil
	}
	cond, args := v.Transactions("t")
	where := "t.user_id = ?" + cond
	args = append([]any{userID, userID}, args...)
	add := func(c string, values ...any) {
		where += " AND " + c
		args = append(args, values...)
	}
	// matching is the payment's own category, or with a part also one of its parts'.
	matching := func(own string, ownValues []any, part bool, condition string, values ...any) {
		if part {
			exists, partValues := ledger.HasSplit(userID, condition, values...)
			add("("+own+" OR "+exists+")", append(ownValues, partValues...)...)
		} else {
			add(own, ownValues...)
		}
	}
	if q.Uncategorized != nil {
		null := "IS NOT NULL"
		if *q.Uncategorized {
			null = "IS NULL"
		}
		matching("t.category_id "+null, nil, v == nil || v.CategoryIDs == nil, "s.category_id "+null)
	}
	const allocation = "EXISTS (SELECT 1 FROM bill_allocations b WHERE b.transaction_id = t.id AND b.user_id = ?"
	if q.Unmatched != nil {
		if *q.Unmatched {
			add("NOT "+allocation+")", userID)
		} else {
			add(allocation+")", userID)
		}
	}
	if q.CategoryID != nil {
		// Matching a part the credential may not see would give it away.
		matching("t.category_id = ?", []any{*q.CategoryID}, v.CategoryAllowed(q.CategoryID), "s.category_id = ?", *q.CategoryID)
	}
	if q.AccountID != nil {
		add("t.account_id = ?", *q.AccountID)
	}
	if q.From != nil {
		add("t.booking_date >= ?", *q.From)
	}
	if q.To != nil {
		add("t.booking_date <= ?", *q.To)
	}
	if q.UpdatedSince != nil {
		add("(t.updated_at >= ? OR "+allocation+" AND b.updated_at >= ?))", *q.UpdatedSince, userID, *q.UpdatedSince)
	}
	if search != "" {
		var text string
		var values []any
		for i, column := range searched {
			if i > 0 {
				text += " OR "
			}
			text += db.LikeContains(column)
			values = append(values, db.ContainsArg(search))
		}
		add("("+text+")", values...)
	}
	if after != nil {
		beyond := " < "
		if order == "asc" {
			beyond = " > "
		}
		add("(t.booking_date"+beyond+"? OR (t.booking_date = ? AND t.seq"+beyond+"?) OR (t.booking_date = ? AND t.seq = ? AND t.id"+beyond+"?))",
			after[0], after[0], after[1], after[0], after[1], after[2])
	}
	rows, err := db.All[transactionRow](ctx, "SELECT "+transactionColumns+" FROM transactions t INNER JOIN accounts a ON a.id = t.account_id AND a.user_id = ? WHERE "+
		where+" ORDER BY "+ledger.PaymentOrderBy(sort, order)+" LIMIT "+strconv.Itoa(limit+1)+" OFFSET "+strconv.FormatInt(offset, 10), args...)
	if err != nil {
		return none, err
	}
	page := rows[:min(limit, len(rows))]
	ids := make([]string, len(page))
	for i, r := range page {
		ids[i] = r.ID
	}
	bills, err := allocatedBills(ctx, userID, ids)
	if err != nil {
		return none, err
	}
	splits, err := visibleSplits(ctx, userID, v, ids)
	if err != nil {
		return none, err
	}
	out := none
	for _, r := range page {
		out.Items = append(out.Items, detailOf(r, bills[r.ID], splits[r.ID], origin))
	}
	if len(rows) > limit && len(page) > 0 {
		last := page[len(page)-1]
		if byDate {
			out.NextCursor = encodeCursor(Key{last.BookingDate, last.Seq, last.ID})
		} else {
			out.NextCursor = encodeCursor(Key{offset + int64(limit)})
		}
	}
	return out, nil
}

func GetTransactionDetail(ctx context.Context, userID string, v *visibility.Visibility, id, origin string) (TransactionDetail, error) {
	var none TransactionDetail
	cond, extra := v.Transactions("t")
	row, err := db.First[transactionRow](ctx, "SELECT "+transactionColumns+" FROM transactions t WHERE t.user_id = ? AND t.id = ?"+cond+" LIMIT 1",
		append([]any{userID, id}, extra...)...)
	if err != nil {
		return none, err
	}
	if row == nil {
		return none, notFound("Transaction")
	}
	bills, err := allocatedBills(ctx, userID, []string{row.ID})
	if err != nil {
		return none, err
	}
	splits, err := visibleSplits(ctx, userID, v, []string{row.ID})
	if err != nil {
		return none, err
	}
	return detailOf(*row, bills[row.ID], splits[row.ID], origin), nil
}

// public is the REST shape: without the owner's note.
func public(d TransactionDetail) Transaction {
	splits := make([]Split, len(d.Splits))
	for i, s := range d.Splits {
		splits[i] = Split{s.CategoryID, s.Amount}
	}
	return Transaction{d.ID, d.AccountID, d.BookingDate, d.Amount, d.Currency, d.CounterpartyName, d.Description, d.CategoryID, d.BillIDs, d.URL, d.UpdatedAt, splits}
}

func ListTransactions(ctx context.Context, userID string, v *visibility.Visibility, q TransactionsQuery, origin string) (Page[Transaction], error) {
	page, err := ListTransactionDetails(ctx, userID, v, q, origin)
	out := Page[Transaction]{Items: []Transaction{}, NextCursor: page.NextCursor}
	for _, d := range page.Items {
		out.Items = append(out.Items, public(d))
	}
	return out, err
}

func GetTransaction(ctx context.Context, userID string, v *visibility.Visibility, id, origin string) (Transaction, error) {
	d, err := GetTransactionDetail(ctx, userID, v, id, origin)
	return public(d), err
}
