package revert

import (
	"cmp"
	"context"
	"slices"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/events"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/locks"
)

func itoa(n int) string { return strconv.Itoa(n) }

// handlers are keyed by entity type (the part of the action before the dot).
var handlers = map[string]handler{
	"bill":            billHandler,
	"allocation":      allocationHandler,
	"match_dismissal": dismissalHandler,
	"transaction":     transactionHandler,
	"receipt":         receiptHandler,
	"category":        categoryHandler,
	"category_rule":   ruleHandler,

	"trade":          tradeEntity.handler(),
	"security":       securityEntity.handler(),
	"security_price": priceEntity.handler(),

	"portfolio":             portfolioEntity.handler(),
	"portfolio_value":       valueEntity.handler(),
	"pillar3a_contribution": contributionEntity.handler(),

	// Notification channels have no handler: the log holds nothing to restore them from.
	"notification_setting": notificationSettingHandler,

	"pension_certificate": certificateEntity.handler(),
	"pension_profile":     profileHandler,

	"health_person": healthPersonEntity.handler(),
	"health_cost":   healthCostEntity.handler(),

	"transfer":    transferHandler,
	"snapshot":    balanceHandler,
	"csv_profile": csvProfileEntity.handler(),

	"savings_goal": goalEntity.handler(),
	"payment_file": paymentFileHandler,
}

func unblocked(Entry) string { return "" }

// --- bills ----------------------------------------------------------------

// Bill fields that an integration rewrites on its own (the document server moved
// to a new address): a revert neither compares nor depends on them.
const systemBillField = "externalUrl"

var billColumns = map[string]string{
	"kind": "kind", "creditorName": "creditor_name", "creditorIban": "creditor_iban", "creditorStreet": "creditor_street",
	"creditorHouseNumber": "creditor_house_number", "creditorPostalCode": "creditor_postal_code", "creditorTown": "creditor_town",
	"creditorCountry": "creditor_country", "amount": "amount",
	"currency": "currency", "issueDate": "issue_date", "dueDate": "due_date", "reference": "reference",
	"referenceType": "reference_type", "message": "message", "invoiceNumber": "invoice_number",
	"cancelled": "cancelled", "documentId": "document_id", "expectedAccountId": "expected_account_id",
	"notes": "notes", "taxYear": "tax_year", "externalSource": "external_source", "externalRef": "external_ref",
	"externalUrl": "external_url", "extraction": "extraction",
}

// billValues are the columns of a bill snapshot's fields (the extraction is stored as JSON text).
func billValues(s *Snapshot) db.Values {
	out := present(s, billColumns)
	if v, ok := out["extraction"]; ok && v != nil {
		out["extraction"] = jsonx.MarshalString(v)
	}
	return out
}

func findBill(ctx context.Context, userID, id string) (*bills.View, error) {
	bill, err := bills.Get(ctx, userID, id)
	if errs.Is(err, errs.NotFoundCode) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &bill, nil
}

func announce(ctx context.Context, userID, billID string) {
	db.AfterCommit(ctx, func(ctx context.Context) { events.BillChanged(ctx, userID, billID) })
}

var billHandler = handler{
	lock:    lockedBy(locks.Bills),
	blocker: unblocked,
	revert: func(c *revertCtx) (inverse, error) {
		switch audit.OpOf(c.entry.Action) {
		case audit.Create:
			return revertBillCreate(c)
		case audit.Update:
			return revertBillUpdate(c)
		}
		return revertBillDelete(c)
	},
}

func revertBillCreate(c *revertCtx) (inverse, error) {
	var out inverse
	userID := c.userID
	current, err := findBill(c, userID, c.entry.EntityID)
	if err != nil {
		return out, err
	}
	if current == nil {
		return out, conflict("The bill no longer exists.")
	}
	after, err := savedOf(c.entry.After, "state")
	if err != nil {
		return out, err
	}
	if err := assertUnchanged(bills.Fields(*current), after.without("createdAt", systemBillField), "The bill"); err != nil {
		return out, err
	}
	for _, table := range []string{"bill_allocations", "match_dismissals"} {
		n, err := count(c, table, "bill_id", userID, current.ID)
		if err != nil {
			return out, err
		}
		if n > 0 {
			return out, conflict("Payments were linked to this bill after it was created. Undo those first.")
		}
	}
	if _, err := db.Delete(c, "bills", "user_id = ? AND id = ?", userID, current.ID); err != nil {
		return out, err
	}
	announce(c, userID, current.ID)
	documentID := current.DocumentID
	return inverse{
		action: "bill.delete", entityID: current.ID, summary: bills.Summary(*current), before: bills.Snapshot(*current),
		postCommit: func(ctx context.Context) error {
			_, err := bills.DeleteDocumentIfUnused(ctx, userID, documentID)
			return err
		},
	}, nil
}

func revertBillUpdate(c *revertCtx) (inverse, error) {
	var out inverse
	userID, id := c.userID, c.entry.EntityID
	before, after, err := bothSnapshots(c.entry)
	if err != nil {
		return out, err
	}
	keys := after.keys()
	for _, k := range keys {
		if _, ok := billColumns[k]; !ok {
			return out, refused(NotRevertible, "This entry changed something that cannot be restored.")
		}
	}
	// A no-op update takes the row's write lock: writers that do not hold the
	// bills lock (attaching a document) queue behind it, then the compare below
	// sees their committed result.
	if _, err := db.Exec(c, "UPDATE bills SET updated_at = updated_at WHERE user_id = ? AND id = ?", userID, id); err != nil {
		return out, err
	}
	current, err := findBill(c, userID, id)
	if err != nil {
		return out, err
	}
	if current == nil {
		return out, conflict("The bill no longer exists.")
	}
	if err := assertUnchanged(bills.Fields(*current), after.without(systemBillField), "The bill"); err != nil {
		return out, err
	}
	if slices.Contains(keys, "kind") || slices.Contains(keys, "currency") {
		n, err := count(c, "bill_allocations", "bill_id", userID, current.ID)
		if err != nil {
			return out, err
		}
		if n > 0 {
			return out, conflict("Payments are linked to this bill now, which fixes its type and currency. Undo those first.")
		}
	}
	for _, ref := range []struct{ field, table, message string }{
		{"expectedAccountId", "accounts", "The account this bill expected no longer exists."},
		{"documentId", "documents", "The document that was attached no longer exists."},
	} {
		if v := before.strPtr(ref.field); v != nil {
			ok, err := exists(c, ref.table, userID, *v)
			if err != nil {
				return out, err
			}
			if !ok {
				return out, conflict(ref.message)
			}
		}
	}
	// An address belongs to one IBAN. One this entry says nothing about may have
	// been entered for the IBAN that goes away now.
	if before.strPtr("creditorIban") != nil && !slices.ContainsFunc(bills.AddressFields[:], after.has) {
		removed := false
		for i, v := range current.Address.Fields() {
			if v != nil {
				after.set(bills.AddressFields[i], *v)
				before.set(bills.AddressFields[i], nil)
				removed = true
			}
		}
		if removed {
			c.warnings = append(c.warnings, "The creditor's address was removed: it may belong to the other IBAN.")
		}
	}
	if _, err := db.Update(c, "bills", billValues(before), "user_id = ? AND id = ?", userID, current.ID); err != nil {
		return out, err
	}
	announce(c, userID, current.ID)
	action := "bill.update"
	if len(keys) == 1 && keys[0] == "cancelled" {
		action = "bill.uncancel"
		if before.Get("cancelled") == true {
			action = "bill.cancel"
		}
	}
	return inverse{action: action, entityID: current.ID, summary: bills.Summary(*current), before: after.values(), after: before.values()}, nil
}

type savedAllocation struct {
	ID            string `json:"id"`
	TransactionID string `json:"transactionId"`
	Amount        int64  `json:"amount"`
	Origin        string `json:"origin"`
}

type savedDismissal struct {
	ID            string `json:"id"`
	TransactionID string `json:"transactionId"`
}

// savedFileItem is a bill in a payment file; an entry of a file leaves PaymentFileID out.
type savedFileItem struct {
	ID            string `json:"id"`
	PaymentFileID string `json:"paymentFileId"`
	BillID        string `json:"billId"`
	Amount        int64  `json:"amount"`
	Currency      string `json:"currency"`
	ExecutionDate string `json:"executionDate"`
	EndToEndID    string `json:"endToEndId"`
}

func (i savedFileItem) values(userID, fileID, billID string) db.Values {
	return db.Values{"id": i.ID, "user_id": userID, "payment_file_id": fileID, "bill_id": billID, "amount": i.Amount,
		"currency": i.Currency, "execution_date": i.ExecutionDate, "end_to_end_id": i.EndToEndID}
}

func revertBillDelete(c *revertCtx) (inverse, error) {
	var out inverse
	userID, id := c.userID, c.entry.EntityID
	saved, err := savedOf(c.entry.Before, "state")
	if err != nil {
		return out, err
	}
	if current, err := findBill(c, userID, id); err != nil {
		return out, err
	} else if current != nil {
		return out, conflict("A bill with this id exists already.")
	}
	if source := saved.strPtr("externalSource"); source != nil {
		clash, err := db.First[string](c, "SELECT id FROM bills WHERE user_id = ? AND external_source = ? AND external_ref = ? LIMIT 1",
			userID, *source, saved.str("externalRef"))
		if err != nil {
			return out, err
		}
		if clash != nil {
			return out, conflict("This bill was imported again after it was deleted.")
		}
	}
	values := billValues(saved)
	for _, ref := range []struct{ field, table, warning string }{
		{"expectedAccountId", "accounts", "The account the bill expected no longer exists."},
		{"documentId", "documents", "The attached document was removed with the bill."},
	} {
		if v := saved.strPtr(ref.field); v != nil {
			ok, err := exists(c, ref.table, userID, *v)
			if err != nil {
				return out, err
			}
			if !ok {
				values[billColumns[ref.field]] = nil
				c.warnings = append(c.warnings, ref.warning)
			}
		}
	}
	values["id"], values["user_id"], values["currency"] = id, userID, saved.str("currency")
	if saved.has("createdAt") {
		values["created_at"] = db.Instant(saved.num("createdAt"))
	}
	if _, err := db.Insert(c, "bills", values); err != nil {
		return out, err
	}
	restored, err := bills.Get(c, userID, id)
	if err != nil {
		return out, err
	}
	allocations, err := into[[]savedAllocation](saved.Get("allocations"))
	if err != nil {
		return out, err
	}
	lost := 0
	for _, a := range allocations {
		row, err := bills.LockedPaymentRow(c, userID, a.TransactionID)
		if err == nil {
			_, err = bills.AllocateRow(c, userID, restored, row, a.Amount, a.Origin, a.ID)
		}
		if err != nil {
			if errs.As(err) == nil {
				return out, err
			}
			lost++
		}
	}
	if lost > 0 {
		c.warnings = append(c.warnings, plural(lost, "linked payment")+" could not be linked again (the payment is gone or linked elsewhere).")
	}
	dismissals, err := into[[]savedDismissal](saved.Get("dismissals"))
	if err != nil {
		return out, err
	}
	for _, d := range dismissals {
		ok, err := exists(c, "transactions", userID, d.TransactionID)
		if err != nil {
			return out, err
		}
		if !ok {
			continue
		}
		if _, err := db.InsertOn(c, "match_dismissals", db.Values{"id": d.ID, "user_id": userID, "bill_id": id, "transaction_id": d.TransactionID},
			"ON CONFLICT DO NOTHING"); err != nil {
			return out, err
		}
	}
	items, err := into[[]savedFileItem](saved.Get("fileItems"))
	if err != nil {
		return out, err
	}
	for _, i := range items {
		ok, err := exists(c, "payment_files", userID, i.PaymentFileID)
		if err != nil {
			return out, err
		}
		if !ok {
			continue
		}
		if _, err := db.InsertOn(c, "payment_file_items", i.values(userID, i.PaymentFileID, id), "ON CONFLICT DO NOTHING"); err != nil {
			return out, err
		}
	}
	announce(c, userID, id)
	return inverse{action: "bill.create", entityID: id, summary: bills.Summary(restored), after: bills.Snapshot(restored)}, nil
}

// --- allocations ----------------------------------------------------------

var allocationHandler = handler{
	lock:    lockedBy(locks.Bills),
	blocker: unblocked,
	revert: func(c *revertCtx) (inverse, error) {
		var out inverse
		userID, id := c.userID, c.entry.EntityID
		if audit.OpOf(c.entry.Action) == audit.Create {
			saved, err := savedOf(c.entry.After, "state")
			if err != nil {
				return out, err
			}
			current, err := db.First[struct {
				BillID        string `db:"bill_id"`
				TransactionID string `db:"transaction_id"`
				Amount        int64  `db:"amount"`
				Origin        string `db:"origin"`
			}](c, "SELECT bill_id, transaction_id, amount, origin FROM bill_allocations WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
			if err != nil {
				return out, err
			}
			if current == nil {
				return out, conflict("This payment link was removed already.")
			}
			fields := bills.AllocationSnapshot(bills.AllocationData{BillID: current.BillID, TransactionID: current.TransactionID, Amount: current.Amount, Origin: current.Origin})
			if err := assertUnchanged(fields, saved, "The match"); err != nil {
				return out, err
			}
			removed, err := bills.RemoveAllocationInTx(c, userID, id)
			if err != nil {
				return out, err
			}
			bill, err := bills.Get(c, userID, removed.BillID)
			if err != nil {
				return out, err
			}
			announce(c, userID, removed.BillID)
			out = inverse{action: "allocation.delete", entityID: removed.ID, summary: bills.Summary(bill),
				before: bills.AllocationSnapshot(bills.AllocationData{BillID: removed.BillID, TransactionID: removed.TransactionID,
					Amount: removed.Amount, Origin: removed.Origin, CreatedAt: &removed.CreatedAt})}
			if removed.Dismissed {
				out.after = audit.Snapshot{"dismissedPair": true}
			}
			return out, nil
		}
		saved, err := savedOf(c.entry.Before, "state")
		if err != nil {
			return out, err
		}
		bill, err := findBill(c, userID, saved.str("billId"))
		if err != nil {
			return out, err
		}
		if bill == nil {
			return out, conflict("The bill no longer exists.")
		}
		row, err := bills.LockedPaymentRow(c, userID, saved.str("transactionId"))
		if errs.Is(err, errs.NotFoundCode) {
			return out, conflict("The payment no longer exists.")
		}
		if err != nil {
			return out, err
		}
		taken, err := exists(c, "bill_allocations", userID, id)
		if err != nil {
			return out, err
		}
		if taken {
			return out, conflict("This payment link exists again already.")
		}
		amount, origin := saved.num("amount"), saved.str("origin")
		if _, err := bills.AllocateRow(c, userID, *bill, row, amount, origin, id); err != nil {
			return out, asConflict(err)
		}
		announce(c, userID, bill.ID)
		return inverse{action: "allocation.create", entityID: id, summary: bills.Summary(*bill),
			after: bills.AllocationSnapshot(bills.AllocationData{BillID: bill.ID, TransactionID: row.ID, Amount: amount, Origin: origin})}, nil
	},
}

var dismissalHandler = handler{
	lock:    lockedBy(locks.Bills),
	blocker: unblocked,
	revert: func(c *revertCtx) (inverse, error) {
		var out inverse
		userID, id := c.userID, c.entry.EntityID
		created := audit.OpOf(c.entry.Action) == audit.Create
		snapshot := c.entry.Before
		if created {
			snapshot = c.entry.After
		}
		saved, err := savedOf(snapshot, "state")
		if err != nil {
			return out, err
		}
		billID, transactionID := saved.str("billId"), saved.str("transactionId")
		bill, err := findBill(c, userID, billID)
		if err != nil {
			return out, err
		}
		if bill == nil {
			return out, conflict("The bill no longer exists.")
		}
		out = inverse{entityID: id, summary: bills.Summary(*bill)}
		if created {
			n, err := db.Delete(c, "match_dismissals", "user_id = ? AND id = ?", userID, id)
			if err != nil {
				return out, err
			}
			if n == 0 {
				return out, conflict("This dismissal was removed already.")
			}
			out.action, out.before = "match_dismissal.delete", bills.DismissalSnapshot(billID, transactionID)
			return out, nil
		}
		ok, err := exists(c, "transactions", userID, transactionID)
		if err != nil {
			return out, err
		}
		if !ok {
			return out, conflict("The payment no longer exists.")
		}
		pair, err := db.First[string](c, "SELECT id FROM match_dismissals WHERE user_id = ? AND bill_id = ? AND transaction_id = ? LIMIT 1", userID, billID, transactionID)
		if err != nil {
			return out, err
		}
		if pair != nil {
			return out, conflict("This pair is dismissed again already.")
		}
		if _, err := db.Insert(c, "match_dismissals", db.Values{"id": id, "user_id": userID, "bill_id": billID, "transaction_id": transactionID}); err != nil {
			return out, err
		}
		out.action, out.after = "match_dismissal.create", bills.DismissalSnapshot(billID, transactionID)
		return out, nil
	},
}

// --- transactions ---------------------------------------------------------

// revertibleTransactionColumns are the fields of a transaction a revert can restore.
var revertibleTransactionColumns = map[string]string{
	"note": "note", "categoryId": "category_id", "taxYear": "tax_year",
	"deductionYear": "deduction_year", "deductionExcluded": "deduction_excluded",
}

type categorized struct {
	categoryID string
	ids        []string
}

// byCategory reads the payment ids per category, in the order they were written.
func byCategory(s *Snapshot) []categorized {
	object, _ := s.Get("byCategory").(jsonx.Object)
	out := make([]categorized, len(object))
	for i, m := range object {
		list, _ := m.Value.([]any)
		out[i].categoryID = m.Key
		for _, v := range list {
			if id, ok := v.(string); ok {
				out[i].ids = append(out[i].ids, id)
			}
		}
	}
	return out
}

type filed struct {
	ID         string  `db:"id"`
	CategoryID *string `db:"category_id"`
}

func filedAs(ctx context.Context, userID string, ids []string) ([]filed, error) {
	return db.All[filed](ctx, "SELECT id, category_id FROM transactions WHERE user_id = ? AND id IN (?) ORDER BY id", userID, ids)
}

// revertCategorize gives every payment of a bulk categorisation the category it had before.
func revertCategorize(c *revertCtx) (inverse, error) {
	var out inverse
	userID := c.userID
	saved, err := savedOf(c.entry.After, "state")
	if err != nil {
		return out, err
	}
	groups := byCategory(saved)
	var ids []string
	for _, g := range groups {
		ids = append(ids, g.ids...)
	}
	// Row locks first; see transactionHandler.
	if err := locks.TransactionRows(c, userID, ids); err != nil {
		return out, err
	}
	rows, err := filedAs(c, userID, ids)
	if err != nil {
		return out, err
	}
	present := jsonx.Set{}
	changed := 0
	for _, r := range rows {
		present.Add(r.ID)
		if !saved.has("categoryId") || !equal(r.CategoryID, saved.Get("categoryId")) {
			changed++
		}
	}
	if changed > 0 {
		return out, conflict(plural(changed, "payment") + " of " + itoa(len(ids)) + " were filed differently since. Not undone, so that those edits are not lost.")
	}
	restored := 0
	for _, g := range groups {
		var still []string
		for _, id := range g.ids {
			if present.Has(id) {
				still = append(still, id)
			}
		}
		if len(still) == 0 {
			continue
		}
		var previous *string
		if g.categoryID != "" {
			ok, err := exists(c, "categories", userID, g.categoryID)
			if err != nil {
				return out, err
			}
			if !ok {
				return out, conflict("A category these payments had no longer exists.")
			}
			previous = &g.categoryID
		}
		if _, err := db.Update(c, "transactions", db.Values{"category_id": previous}, "user_id = ? AND id IN (?)", userID, still); err != nil {
			return out, err
		}
		restored += len(still)
	}
	summary := "Restored the category of " + plural(restored, "payment")
	return inverse{action: "transaction.categorize", entityID: "*", summary: &summary, after: audit.Snapshot{"categorized": restored}}, nil
}

// revertSplit puts the parts of a split payment back to what they were.
func revertSplit(c *revertCtx) (inverse, error) {
	var out inverse
	userID, id := c.userID, c.entry.EntityID
	before, after, err := bothSnapshots(c.entry)
	if err != nil {
		return out, err
	}
	parts, err := into[[]ledger.SplitState](before.Get("parts"))
	if err != nil {
		return out, err
	}
	var categoryIDs []string
	for _, p := range parts {
		if p.CategoryID != nil {
			categoryIDs = append(categoryIDs, *p.CategoryID)
		}
	}
	if err := ledger.LockCategoryRows(c, userID, categoryIDs); err != nil {
		return out, err
	}
	if err := locks.TransactionRows(c, userID, []string{id}); err != nil {
		return out, err
	}
	row, err := db.First[struct {
		Amount           int64   `db:"amount"`
		CounterpartyName *string `db:"counterparty_name"`
		BookingDate      string  `db:"booking_date"`
	}](c, "SELECT amount, counterparty_name, booking_date FROM transactions WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
	if err != nil {
		return out, err
	}
	if row == nil {
		return out, conflict("The payment no longer exists.")
	}
	current, err := ledger.SplitStates(c, userID, id)
	if err != nil {
		return out, err
	}
	if err := assertUnchanged(audit.Snapshot{"parts": current, "ofAmount": row.Amount}, after.without("currency"), "The payment"); err != nil {
		return out, err
	}
	for _, categoryID := range categoryIDs {
		ok, err := exists(c, "categories", userID, categoryID)
		if err != nil {
			return out, err
		}
		if !ok {
			return out, conflict("A category of these parts no longer exists.")
		}
	}
	if !ledger.PartsFit(row.Amount, parts) {
		return out, conflict("These parts no longer fit the payment.")
	}
	if err := ledger.WriteSplits(c, userID, id, parts); err != nil {
		return out, err
	}
	return inverse{action: "transaction.split", entityID: id, summary: audit.TransactionSummary(row.CounterpartyName, row.BookingDate),
		before: after.values(), after: before.values()}, nil
}

var transactionHandler = handler{
	lock: lockedBy(locks.Ledger),
	blocker: func(e Entry) string {
		if e.Action == "transaction.categorize" || e.Action == "transaction.split" {
			return ""
		}
		if e.Action != "transaction.update" {
			return "Adding or deleting a payment cannot be undone. Delete or re-enter it by hand."
		}
		keys := e.After.keys()
		ok := len(keys) > 0
		for _, k := range keys {
			ok = ok && revertibleTransactionColumns[k] != ""
		}
		if !ok {
			return "Only category, note and tax changes of a payment can be undone."
		}
		return ""
	},
	revert: func(c *revertCtx) (inverse, error) {
		if c.entry.Action == "transaction.categorize" {
			return revertCategorize(c)
		}
		if c.entry.Action == "transaction.split" {
			return revertSplit(c)
		}
		var out inverse
		userID, id := c.userID, c.entry.EntityID
		before, after, err := bothSnapshots(c.entry)
		if err != nil {
			return out, err
		}
		// Takes the row's write lock first; see revertBillUpdate.
		if err := locks.TransactionRow(c, userID, id); err != nil {
			return out, err
		}
		row, err := db.First[struct {
			Note              *string `db:"note" json:"note"`
			CategoryID        *string `db:"category_id" json:"categoryId"`
			TaxYear           *int64  `db:"tax_year" json:"taxYear"`
			DeductionYear     *int64  `db:"deduction_year" json:"deductionYear"`
			DeductionExcluded bool    `db:"deduction_excluded" json:"deductionExcluded"`
			CounterpartyName  *string `db:"counterparty_name" json:"counterpartyName"`
			BookingDate       string  `db:"booking_date" json:"bookingDate"`
		}](c, "SELECT note, category_id, tax_year, deduction_year, deduction_excluded, counterparty_name, booking_date FROM transactions WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
		if err != nil {
			return out, err
		}
		if row == nil {
			return out, conflict("The payment no longer exists.")
		}
		if err := assertUnchanged(audit.Object(*row), after, "The payment"); err != nil {
			return out, err
		}
		if categoryID := before.strPtr("categoryId"); categoryID != nil {
			ok, err := exists(c, "categories", userID, *categoryID)
			if err != nil {
				return out, err
			}
			if !ok {
				return out, conflict("The category no longer exists.")
			}
		}
		if _, err := db.Update(c, "transactions", present(before, revertibleTransactionColumns), "user_id = ? AND id = ?", userID, id); err != nil {
			return out, err
		}
		return inverse{action: "transaction.update", entityID: id, summary: audit.TransactionSummary(row.CounterpartyName, row.BookingDate),
			before: after.values(), after: before.values()}, nil
	},
}

// --- categories -----------------------------------------------------------

const tooLarge = "This change touched too many payments to be saved for undoing. Make the change again by hand if you want it back."

func findCategory(ctx context.Context, userID, id string) (*ledger.CategoryView, error) {
	found, err := ledger.GetCategory(ctx, userID, id)
	if errs.Is(err, errs.NotFoundCode) {
		return nil, nil
	}
	return found, err
}

func categoryUsage(ctx context.Context, userID, id string) (int64, error) {
	var total int64
	for _, u := range [][2]string{{"categories", "parent_id"}, {"transactions", "category_id"}, {"transaction_splits", "category_id"}, {"category_rules", "category_id"},
		{"budgets", "category_id"}, {"deduction_mappings", "category_id"}} {
		n, err := count(ctx, u[0], u[1], userID, id)
		if err != nil {
			return 0, err
		}
		total += n
	}
	return total, nil
}

var categoryHandler = handler{
	lock: lockedBy(locks.Categories),
	blocker: func(e Entry) string {
		if e.Action == "category.delete" && e.Before.Get("tooLarge") == true {
			return tooLarge
		}
		return ""
	},
	revert: func(c *revertCtx) (inverse, error) {
		var out inverse
		userID, id := c.userID, c.entry.EntityID
		op := audit.OpOf(c.entry.Action)
		if op != audit.Create && op != audit.Update {
			return revertCategoryDelete(c)
		}
		current, err := findCategory(c, userID, id)
		if err != nil {
			return out, err
		}
		if current == nil {
			return out, conflict("The category no longer exists.")
		}
		fields := ledger.CategoryFields(*current)
		if op == audit.Create {
			after, err := savedOf(c.entry.After, "state")
			if err != nil {
				return out, err
			}
			if err := assertUnchanged(fields, after, "The category"); err != nil {
				return out, err
			}
			used, err := categoryUsage(c, userID, id)
			if err != nil {
				return out, err
			}
			if used > 0 {
				return out, conflict("The category is in use now (payments, rules, budgets or subcategories). Undo that first.")
			}
			if _, err := db.Delete(c, "categories", "user_id = ? AND id = ?", userID, id); err != nil {
				return out, err
			}
			return inverse{action: "category.delete", entityID: id, summary: &current.Name, before: fields}, nil
		}
		before, after, err := bothSnapshots(c.entry)
		if err != nil {
			return out, err
		}
		if err := assertUnchanged(fields, after, "The category"); err != nil {
			return out, err
		}
		input, err := into[ledger.CategoryInput](before.over(fields))
		if err != nil {
			return out, err
		}
		_, applied, err := ledger.UpdateCategoryInTx(c, userID, id, input)
		if err != nil {
			return out, asConflict(err)
		}
		return inverse{action: "category.update", entityID: id, summary: &applied.Name, before: after.values(), after: before.values()}, nil
	},
}

type savedRule struct {
	ID string `json:"id"`
	ledger.RuleInput
	Seq       *int64 `json:"seq"`
	CreatedAt *int64 `json:"createdAt"`
}

type savedBudget struct {
	ID       string `json:"id"`
	Currency string `json:"currency"`
	Amount   int64  `json:"amount"`
	// Period is "" in entries from before budgets had one: they were monthly.
	Period    string `json:"period"`
	CreatedAt *int64 `json:"createdAt"`
}

type savedMapping struct {
	ID            string `json:"id"`
	DeductionType string `json:"deductionType"`
	CreatedAt     *int64 `json:"createdAt"`
}

func createdAt(v db.Values, ms *int64) db.Values {
	if ms != nil {
		v["created_at"] = db.Instant(*ms)
	}
	return v
}

func ruleValues(userID, id string, in ledger.RuleInput, seq, created *int64) db.Values {
	v := db.Values{
		"id": id, "user_id": userID, "category_id": in.CategoryID, "priority": in.Priority,
		"counterparty_contains": in.CounterpartyContains, "description_contains": in.DescriptionContains,
		"counterparty_iban": in.CounterpartyIBAN, "amount_sign": in.AmountSign,
	}
	if seq != nil {
		v["seq"] = *seq
	}
	return createdAt(v, created)
}

func revertCategoryDelete(c *revertCtx) (inverse, error) {
	var out inverse
	userID, id := c.userID, c.entry.EntityID
	saved, err := savedOf(c.entry.Before, "state")
	if err != nil {
		return out, err
	}
	input, err := into[ledger.CategoryInput](saved.values())
	if err != nil {
		return out, err
	}
	if current, err := findCategory(c, userID, id); err != nil {
		return out, err
	} else if current != nil {
		return out, conflict("A category with this id exists already.")
	}
	clash, err := db.First[string](c, "SELECT id FROM categories WHERE user_id = ? AND name = ? LIMIT 1", userID, input.Name)
	if err != nil {
		return out, err
	}
	if clash != nil {
		return out, conflict("A category with this name exists now.")
	}
	if input.ParentID != nil {
		parent, err := findCategory(c, userID, *input.ParentID)
		if err != nil {
			return out, err
		}
		if parent == nil {
			return out, conflict("Its parent category no longer exists.")
		}
		if parent.ParentID != nil || parent.Kind != input.Kind {
			return out, conflict("Its parent category was changed since.")
		}
	}
	values := db.Values{"id": id, "user_id": userID, "name": input.Name, "kind": input.Kind, "parent_id": input.ParentID, "color": input.Color, "icon": input.Icon}
	if saved.has("createdAt") {
		values["created_at"] = db.Instant(saved.num("createdAt"))
	}
	if _, err := db.Insert(c, "categories", values); err != nil {
		return out, err
	}
	childIDs, err := into[[]string](saved.Get("childIds"))
	if err != nil {
		return out, err
	}
	for _, childID := range childIDs {
		child, err := findCategory(c, userID, childID)
		if err != nil {
			return out, err
		}
		if child == nil {
			continue
		}
		if child.ParentID != nil {
			return out, conflict("A subcategory was moved to another parent since.")
		}
		if child.Kind != input.Kind {
			return out, conflict("A subcategory was changed to another type since, so it cannot go back under this category.")
		}
		if _, err := db.Update(c, "categories", db.Values{"parent_id": id}, "user_id = ? AND id = ?", userID, childID); err != nil {
			return out, err
		}
	}
	transactionIDs, err := into[[]string](saved.Get("transactionIds"))
	if err != nil {
		return out, err
	}
	moved := 0
	for _, ids := range db.Chunks(transactionIDs, 400) {
		rows, err := filedAs(c, userID, ids)
		if err != nil {
			return out, err
		}
		for _, r := range rows {
			if r.CategoryID != nil {
				moved++
			}
		}
		if _, err := db.Update(c, "transactions", db.Values{"category_id": id}, "user_id = ? AND id IN (?) AND category_id IS NULL", userID, ids); err != nil {
			return out, err
		}
	}
	if moved > 0 {
		return out, conflict(plural(moved, "payment") + " of this category were filed elsewhere since.")
	}
	splitIDs, err := into[[]string](saved.Get("splitIds"))
	if err != nil {
		return out, err
	}
	for _, ids := range db.Chunks(splitIDs, 400) {
		filed, err := db.Value[int](c, "SELECT count(category_id) FROM transaction_splits WHERE user_id = ? AND id IN (?)", userID, ids)
		if err != nil {
			return out, err
		}
		if filed > 0 {
			return out, conflict("Parts of split payments were filed elsewhere since.")
		}
		if _, err := db.Update(c, "transaction_splits", db.Values{"category_id": id}, "user_id = ? AND id IN (?)", userID, ids); err != nil {
			return out, err
		}
	}
	rules, err := into[[]savedRule](saved.Get("rules"))
	if err != nil {
		return out, err
	}
	for _, r := range rules {
		r.CategoryID = id
		if _, err := db.Insert(c, "category_rules", ruleValues(userID, r.ID, r.RuleInput, r.Seq, r.CreatedAt)); err != nil {
			return out, err
		}
	}
	budgets, err := into[[]savedBudget](saved.Get("budgets"))
	if err != nil {
		return out, err
	}
	for _, b := range budgets {
		v := db.Values{"id": b.ID, "user_id": userID, "category_id": id, "currency": b.Currency, "amount": b.Amount, "period": cmp.Or(b.Period, "month")}
		if _, err := db.Insert(c, "budgets", createdAt(v, b.CreatedAt)); err != nil {
			return out, err
		}
	}
	mappings, err := into[[]savedMapping](saved.Get("deductionMappings"))
	if err != nil {
		return out, err
	}
	for _, m := range mappings {
		v := db.Values{"id": m.ID, "user_id": userID, "category_id": id, "deduction_type": m.DeductionType}
		if _, err := db.Insert(c, "deduction_mappings", createdAt(v, m.CreatedAt)); err != nil {
			return out, err
		}
	}
	return inverse{action: "category.create", entityID: id, summary: &input.Name, after: ledger.CategoryFields(ledger.CategoryView{
		Name: input.Name, ParentID: input.ParentID, Kind: input.Kind, Color: input.Color, Icon: input.Icon})}, nil
}

// --- category rules -------------------------------------------------------

func findRule(ctx context.Context, userID, id string) (*ledger.CategoryRule, error) {
	return db.First[ledger.CategoryRule](ctx, "SELECT "+db.Cols[ledger.CategoryRule]("")+" FROM category_rules WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
}

func ruleLabel(ctx context.Context, userID, categoryID string) (*string, error) {
	category, err := findCategory(ctx, userID, categoryID)
	if err != nil || category == nil {
		return nil, err
	}
	return &category.Name, nil
}

func revertRuleApply(c *revertCtx) (inverse, error) {
	var out inverse
	userID := c.userID
	saved, err := savedOf(c.entry.After, "state")
	if err != nil {
		return out, err
	}
	total, changed := 0, 0
	var targets []categorized
	for _, g := range byCategory(saved) {
		for _, part := range db.Chunks(g.ids, 400) {
			rows, err := filedAs(c, userID, part)
			if err != nil {
				return out, err
			}
			total += len(part)
			var still []string
			for _, r := range rows {
				if r.CategoryID != nil && *r.CategoryID == g.categoryID {
					still = append(still, r.ID)
				} else {
					changed++
				}
			}
			targets = append(targets, categorized{g.categoryID, still})
		}
	}
	if changed > 0 {
		return out, conflict(plural(changed, "payment") + " of " + itoa(total) + " were filed differently since. Not undone, so that those edits are not lost.")
	}
	// The rows were read without a row lock (assigning a category does not take
	// the ledger lock), so the write only touches rows still in the category it
	// reads and compares what it changed with what it found.
	cleared := 0
	for _, t := range targets {
		if len(t.ids) == 0 {
			continue
		}
		n, err := db.Update(c, "transactions", db.Values{"category_id": nil}, "user_id = ? AND id IN (?) AND category_id = ?", userID, t.ids, t.categoryID)
		if err != nil {
			return out, err
		}
		if int(n) != len(t.ids) {
			return out, conflict(plural(len(t.ids)-int(n), "payment") + " were filed differently while undoing. Not undone, so that those edits are not lost.")
		}
		cleared += int(n)
	}
	groups := saved.Get("byCategory")
	if groups == nil {
		groups = jsonx.Object{}
	}
	summary := "Uncategorized " + plural(cleared, "transaction")
	return inverse{action: "category_rule.apply", entityID: "*", summary: &summary,
		before: audit.Snapshot{"categorized": cleared, "byCategory": groups},
		after:  audit.Snapshot{"categorized": 0, "byCategory": jsonx.Object{}}}, nil
}

var ruleHandler = handler{
	lock: func(userID string, e Entry) string {
		if e.Action == "category_rule.apply" {
			return locks.Ledger(userID)
		}
		return locks.Categories(userID)
	},
	blocker: func(e Entry) string {
		if e.Action == "category_rule.apply" && e.After.Get("tooLarge") == true {
			return tooLarge
		}
		return ""
	},
	revert: func(c *revertCtx) (inverse, error) {
		var out inverse
		userID, id := c.userID, c.entry.EntityID
		if c.entry.Action == "category_rule.apply" {
			return revertRuleApply(c)
		}
		current, err := findRule(c, userID, id)
		if err != nil {
			return out, err
		}
		op := audit.OpOf(c.entry.Action)
		if op != audit.Create && op != audit.Update {
			saved, err := savedOf(c.entry.Before, "state")
			if err != nil {
				return out, err
			}
			if current != nil {
				return out, conflict("A rule with this id exists already.")
			}
			input, err := into[ledger.RuleInput](saved.values())
			if err != nil {
				return out, err
			}
			ok, err := exists(c, "categories", userID, input.CategoryID)
			if err != nil {
				return out, err
			}
			if !ok {
				return out, conflict("The rule's category no longer exists.")
			}
			var seq, created *int64
			if v, ok := saved.Get("seq").(int64); ok {
				seq = &v
			}
			if v, ok := saved.Get("createdAt").(int64); ok {
				created = &v
			}
			if _, err := db.Insert(c, "category_rules", ruleValues(userID, id, input, seq, created)); err != nil {
				return out, err
			}
			label, err := ruleLabel(c, userID, input.CategoryID)
			return inverse{action: "category_rule.create", entityID: id, summary: label, after: ledger.RuleFields(ledger.CategoryRule{
				CategoryID: input.CategoryID, Priority: input.Priority, CounterpartyContains: input.CounterpartyContains,
				DescriptionContains: input.DescriptionContains, CounterpartyIBAN: input.CounterpartyIBAN, AmountSign: input.AmountSign})}, err
		}
		if current == nil {
			return out, conflict("The rule no longer exists.")
		}
		fields := ledger.RuleFields(*current)
		if op == audit.Create {
			after, err := savedOf(c.entry.After, "state")
			if err != nil {
				return out, err
			}
			if err := assertUnchanged(fields, after, "The rule"); err != nil {
				return out, err
			}
			if _, err := db.Delete(c, "category_rules", "user_id = ? AND id = ?", userID, id); err != nil {
				return out, err
			}
			label, err := ruleLabel(c, userID, current.CategoryID)
			return inverse{action: "category_rule.delete", entityID: id, summary: label, before: fields}, err
		}
		before, after, err := bothSnapshots(c.entry)
		if err != nil {
			return out, err
		}
		if err := assertUnchanged(fields, after, "The rule"); err != nil {
			return out, err
		}
		input, err := into[ledger.RuleInput](before.over(fields))
		if err != nil {
			return out, err
		}
		_, applied, err := ledger.UpdateRuleInTx(c, userID, id, input)
		if err != nil {
			return out, asConflict(err)
		}
		label, err := ruleLabel(c, userID, applied.CategoryID)
		return inverse{action: "category_rule.update", entityID: id, summary: label, before: after.values(), after: before.values()}, err
	},
}
