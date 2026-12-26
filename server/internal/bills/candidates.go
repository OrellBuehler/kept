package bills

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/reference"
	"github.com/OrellBuehler/kept/server/internal/visibility"
)

const (
	CandidatePageSize = 20
	// Shorter names only match a whole name, not a part of one.
	minPartialName = 4
)

type CandidateTransaction struct {
	TransactionDisplay
	// Unallocated part of the transaction, with the transaction's own sign.
	Unallocated int64 `json:"unallocated"`
	// SuggestedAmount to pre-fill, signed in the bill's direction (negative = refund).
	SuggestedAmount int64 `json:"suggestedAmount"`
	// SameAmount: what is left of the payment equals what remains to pay on the bill.
	SameAmount bool `json:"sameAmount"`
	// SameCreditor: the reference, the IBAN or the name is the bill's creditor's.
	SameCreditor bool `json:"sameCreditor"`
}

type CandidatePage struct {
	Items     []CandidateTransaction `json:"items"`
	Total     int                    `json:"total"`
	Page      int                    `json:"page"`
	PageSize  int                    `json:"pageSize"`
	PageCount int                    `json:"pageCount"`
}

type CandidateOptions struct {
	Q        string `json:"q"`
	Page     *int   `json:"page"`
	PageSize *int   `json:"pageSize"`
	// A restricted credential only sees payments inside its accounts and categories.
	Visibility *visibility.Visibility `json:"visibility"`
	// ReturnedFieldsOnly searches only what the MCP tool returns of a payment
	// (counterparty, description, amount), not its reference, which no tool shows.
	ReturnedFieldsOnly bool `json:"returnedFieldsOnly"`
}

// condition is a piece of SQL with its arguments; the empty one is "no condition".
type condition struct {
	sql  string
	args []any
}

func cond(sql string, args ...any) condition { return condition{sql, args} }

func join(op string, list ...condition) condition {
	var parts []string
	var out condition
	for _, c := range list {
		if c.sql != "" {
			parts = append(parts, c.sql)
			out.args = append(out.args, c.args...)
		}
	}
	if len(parts) > 0 {
		out.sql = "(" + strings.Join(parts, " "+op+" ") + ")"
	}
	return out
}

func anyOf(list ...condition) condition { return join("OR", list...) }
func allOf(list ...condition) condition { return join("AND", list...) }

// compactColumn removes whitespace and case, as reference and IBAN normalisation do.
func compactColumn(column, value string) condition {
	out := column
	var args []any
	for _, space := range []string{" ", "\t", "\n", "\r", "\u00a0"} {
		out = "replace(" + out + ", ?, '')"
		args = append(args, space)
	}
	return condition{"upper(" + out + ") = ?", append(args, value)}
}

func nameMatches(creditorName string) condition {
	// SQLite only folds the case of ASCII letters, so a name in capitals ("MÜLLER") is tried as such.
	spellings := []string{creditorName}
	for _, s := range []string{js.Lower(creditorName), js.Upper(creditorName)} {
		if !slices.Contains(spellings, s) {
			spellings = append(spellings, s)
		}
	}
	var list []condition
	for _, s := range spellings {
		const name = "lower(trim(t.counterparty_name))"
		whole := cond(name+" = lower(?)", s)
		inCreditor := cond("(length("+name+") >= "+strconv.Itoa(minPartialName)+" and replace(lower(?), "+name+", '') <> lower(?))", s, s)
		var partial condition
		if js.Len(s) >= minPartialName {
			partial = cond(db.LikeContains("t.counterparty_name"), db.ContainsArg(s))
		}
		list = append(list, anyOf(whole, inCreditor, partial))
	}
	return anyOf(list...)
}

// CandidateTransactions is the transactions that could be allocated to the bill:
// same currency, something left unallocated, not already allocated to this bill,
// and the right direction (outgoing for invoices, incoming for credit notes).
// Incoming payments for an invoice (and outgoing for a credit note) are offered
// only while the bill is overpaid, as refunds of the surplus. Searchable by
// counterparty, description, reference or amount.
//
// The likely payments come first: the bill's reference, then the same amount
// and creditor, the same amount, the same creditor, the rest; newest first
// within each. A field hidden from the credential neither ranks nor flags.
func CandidateTransactions(ctx context.Context, userID, billID string, opts CandidateOptions) (CandidatePage, error) {
	var none CandidatePage
	bill, err := Get(ctx, userID, billID)
	if err != nil {
		return none, err
	}
	allocations, err := db.All[Allocation](ctx, "SELECT bill_id, transaction_id, amount FROM bill_allocations WHERE user_id = ? AND bill_id = ?", userID, billID)
	if err != nil {
		return none, err
	}
	state := ComputeStatus(ToMatchBill(bill), allocations)
	remaining := state.Remaining

	pageSize := CandidatePageSize
	if opts.PageSize != nil {
		pageSize = max(1, *opts.PageSize)
	}
	requested := 1
	if opts.Page != nil {
		requested = max(1, *opts.Page)
	}
	q := js.Head(js.Trim(opts.Q), 200)
	var hidden []string
	if opts.Visibility != nil {
		hidden = opts.Visibility.HiddenFields
	}
	has := func(g string) bool { return slices.Contains(hidden, g) }

	primary, opposite := cond("t.amount < 0"), cond("t.amount > 0")
	if bill.Kind != "invoice" {
		primary, opposite = opposite, primary
	}
	direction := primary
	if state.Status == "overpaid" {
		direction = anyOf(primary, opposite)
	}

	const used = "coalesce((select sum(abs(u.amount)) from bill_allocations u where u.transaction_id = t.id), 0)"
	var search condition
	if q != "" {
		amount, problem := form.ParseMoney(q, bill.Currency)
		noReference := opts.ReturnedFieldsOnly || has("account_numbers")
		if has("counterparties") && has("descriptions") && has("amounts") && noReference {
			return none, &errs.Error{Code: errs.Invalid, Name: "HiddenFieldError",
				Message: "Searching by text is not available: this credential must not see any of the fields the search would look at."}
		}
		like := func(column string, hide bool) condition {
			if hide {
				return condition{}
			}
			return cond(db.LikeContains(column), db.ContainsArg(q))
		}
		var byAmount condition
		if problem == "" && !has("amounts") {
			byAmount = cond("abs(t.amount) = ?", abs(amount))
		}
		search = anyOf(
			like("t.counterparty_name", has("counterparties")),
			like("t.description", has("descriptions")),
			like("t.reference", noReference),
			byAmount,
		)
	}

	visible, visibleArgs := opts.Visibility.Transactions("t")
	where := allOf(
		cond("t.user_id = ?", userID),
		cond("t.source <> 'mirror'"),
		cond("upper(t.currency) = ?", js.Upper(bill.Currency)),
		direction,
		cond(used+" < abs(t.amount)"),
		cond("not exists (select 1 from bill_allocations n where n.transaction_id = t.id and n.bill_id = ?)", billID),
		search,
	)
	whereSQL := where.sql + visible
	whereArgs := append(where.args, visibleArgs...)

	var billReference string
	if bill.Reference != nil && bill.ReferenceType != nil && (*bill.ReferenceType == "QRR" || *bill.ReferenceType == "SCOR") {
		billReference = reference.Normalize(*bill.Reference)
	}
	billIBAN := iban.Normalize(deref(bill.CreditorIBAN))
	creditorName := js.Trim(deref(bill.CreditorName))
	var byReference, byAmount, creditor, sameCreditor condition
	if billReference != "" && !has("account_numbers") {
		byReference = compactColumn("t.reference", billReference)
	}
	if remaining != nil && !has("amounts") {
		byAmount = cond("abs(t.amount) - "+used+" = ?", *remaining)
	}
	// An IBAN says who was paid as much as a name does.
	if !has("counterparties") {
		var byIBAN, byName condition
		if billIBAN != "" && !has("account_numbers") {
			byIBAN = compactColumn("t.counterparty_iban", billIBAN)
		}
		if creditorName != "" {
			byName = nameMatches(creditorName)
		}
		creditor = anyOf(byIBAN, byName)
		sameCreditor = anyOf(byReference, creditor)
	}
	flag := func(c condition) (string, []any) {
		if c.sql == "" {
			return "0", nil
		}
		return "case when " + c.sql + " then 1 else 0 end", c.args
	}
	var amountAndCreditor condition
	if byAmount.sql != "" && creditor.sql != "" {
		amountAndCreditor = allOf(byAmount, creditor)
	}
	var ranks []string
	var rankArgs []any
	for tier, c := range []condition{byReference, amountAndCreditor, byAmount, creditor} {
		if c.sql != "" {
			ranks = append(ranks, "when "+c.sql+" then "+strconv.Itoa(tier))
			rankArgs = append(rankArgs, c.args...)
		}
	}
	order := "t.booking_date DESC, t.id DESC"
	if len(ranks) > 0 {
		order = "case " + strings.Join(ranks, " ") + " else 4 end, " + order
	}

	total, err := db.Value[int](ctx, "SELECT count(*) FROM transactions t WHERE "+whereSQL, whereArgs...)
	if err != nil {
		return none, err
	}
	pageCount := max(1, (total+pageSize-1)/pageSize)
	page := min(requested, pageCount)

	amountFlag, amountArgs := flag(byAmount)
	creditorFlag, creditorArgs := flag(sameCreditor)
	args := slices.Concat(amountArgs, creditorArgs, whereArgs, rankArgs, []any{pageSize, (page - 1) * pageSize})
	type row struct {
		ID               string  `db:"id"`
		AccountID        string  `db:"account_id"`
		AccountName      string  `db:"account_name"`
		BookingDate      string  `db:"booking_date"`
		Amount           int64   `db:"amount"`
		Currency         string  `db:"currency"`
		CounterpartyName *string `db:"counterparty_name"`
		Description      *string `db:"description"`
		Reference        *string `db:"reference"`
		Used             int64   `db:"used"`
		SameAmount       int64   `db:"same_amount"`
		SameCreditor     int64   `db:"same_creditor"`
	}
	rows, err := db.All[row](ctx, "SELECT "+transactionDisplayColumns+", "+used+" AS used, "+amountFlag+" AS same_amount, "+creditorFlag+
		" AS same_creditor FROM transactions t JOIN accounts a ON a.id = t.account_id WHERE "+whereSQL+
		" ORDER BY "+order+" LIMIT ? OFFSET ?", args...)
	if err != nil {
		return none, err
	}

	items := make([]CandidateTransaction, len(rows))
	for i, r := range rows {
		free := abs(r.Amount) - r.Used
		unallocated := free
		if r.Amount < 0 {
			unallocated = -free
		}
		sameDirection := r.Amount > 0
		if bill.Kind == "invoice" {
			sameDirection = r.Amount < 0
		}
		var suggested int64
		switch {
		case sameDirection:
			suggested = free
			if remaining != nil {
				suggested = min(*remaining, free)
			}
			if suggested == 0 {
				suggested = free
			}
		default:
			var billed int64
			if bill.Amount != nil {
				billed = *bill.Amount
			}
			suggested = -min(free, state.Settled-billed)
		}
		items[i] = CandidateTransaction{
			TransactionDisplay: TransactionDisplay{r.ID, r.AccountID, r.AccountName, r.BookingDate, r.Amount, r.Currency,
				r.CounterpartyName, r.Description, r.Reference},
			Unallocated: unallocated, SuggestedAmount: suggested,
			SameAmount: r.SameAmount == 1, SameCreditor: r.SameCreditor == 1,
		}
	}
	return CandidatePage{items, total, page, pageSize, pageCount}, nil
}
