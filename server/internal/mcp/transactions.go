package mcp

import (
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/externalapi"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
)

// paymentOut is a payment as the model sees it; negative amounts are outgoing.
// billIds is bill data: it is left out unless the connection may read bills.
func (c *toolContext) paymentOut(t externalapi.TransactionDetail) jsonx.Object {
	out := object("id", t.ID, "accountId", t.AccountID, "bookingDate", t.BookingDate, "amount", decimal(t.Amount, t.Currency),
		"currency", t.Currency, "counterpartyName", t.CounterpartyName, "description", t.Description, "note", t.Note, "categoryId", t.CategoryID,
		"splits", each(t.Splits, func(p externalapi.SplitDetail) jsonx.Object {
			return object("categoryId", p.CategoryID, "amount", decimal(p.Amount, t.Currency), "note", p.Note)
		}))
	if c.holds("bills:read") {
		out = append(out, object("billIds", t.BillIDs)...)
	}
	return append(out, object("url", t.URL)...)
}

// checkChange is everything a change needs to pass, checked before the first one is written.
func (c *toolContext) checkChange(change arguments) error {
	if err := c.requireTransaction(change.text("paymentId")); err != nil {
		return err
	}
	if !change.has("categoryId") {
		return nil
	}
	id := change.optional("categoryId")
	if id == nil {
		if c.grant.CategoryIDs != nil {
			return errs.New(errs.Invalid, "This connection may only file payments under its own categories, not remove the category.")
		}
		return nil
	}
	return c.requireCategory(*id)
}

func (c *toolContext) applyChange(change arguments) error {
	id := change.text("paymentId")
	if change.has("categoryId") {
		if err := ledger.AssignCategory(c.ctx, c.userID, id, change.optional("categoryId")); err != nil {
			return err
		}
	}
	if !change.has("note") {
		return nil
	}
	p := form.ParseJSON(map[string]any{"note": change["note"]})
	in := ledger.ParseTransactionNote(p)
	if err := parsed(p); err != nil {
		return err
	}
	return ledger.SetTransactionNote(c.ctx, c.userID, id, in.Note)
}

func init() {
	handlers["list_transactions"] = func(c *toolContext, args arguments) (any, error) {
		if args.text("sort") == "account" && !c.holds("accounts:read") {
			return nil, errs.New(errs.Invalid, "Sorting by account needs the accounts:read permission.")
		}
		if args.has("unmatched") && !c.holds("bills:read") {
			return nil, errs.New(errs.Invalid, "Filtering by unmatched needs the bills:read permission.")
		}
		query := map[string]any{"limit": strconv.Itoa(args.limit())}
		for _, k := range []string{"cursor", "from", "to", "categoryId", "accountId", "q", "sort", "order"} {
			if args.has(k) {
				query[k] = args.text(k)
			}
		}
		for _, k := range []string{"uncategorized", "unmatched"} {
			if v, ok := args[k].(bool); ok {
				query[k] = strconv.FormatBool(v)
			}
		}
		p := form.ParseJSON(query)
		q := externalapi.ParseTransactionsQuery(p)
		if err := parsedQuery(p); err != nil {
			return nil, err
		}
		if err := externalapi.AssertSortAllowed(c.grant, q); err != nil {
			return nil, err
		}
		page, err := externalapi.ListTransactionDetails(c.ctx, c.userID, &c.grant.Visibility, q, c.origin)
		if err != nil {
			return nil, err
		}
		return object("items", each(page.Items, c.paymentOut), "nextCursor", page.NextCursor), nil
	}

	handlers["get_transaction"] = func(c *toolContext, args arguments) (any, error) {
		t, err := externalapi.GetTransactionDetail(c.ctx, c.userID, &c.grant.Visibility, args.text("paymentId"), c.origin)
		if err != nil {
			return nil, err
		}
		return c.paymentOut(t), nil
	}

	handlers["update_transaction"] = func(c *toolContext, args arguments) (any, error) {
		if !args.has("categoryId") && !args.has("note") {
			return nil, errs.New(errs.Invalid, nothingToChange)
		}
		if err := c.checkChange(args); err != nil {
			return nil, err
		}
		if err := c.applyChange(args); err != nil {
			return nil, err
		}
		t, err := externalapi.GetTransactionDetail(c.ctx, c.userID, &c.grant.Visibility, args.text("paymentId"), c.origin)
		if err != nil {
			return nil, err
		}
		if c.holds("transactions:read") {
			return c.paymentOut(t), nil
		}
		// What a connection that may change payments but not read them set.
		return object("id", t.ID, "categoryId", t.CategoryID, "note", t.Note), nil
	}

	handlers["update_transactions"] = func(c *toolContext, args arguments) (any, error) {
		list, _ := args["changes"].([]any)
		changes := make([]arguments, len(list))
		seen := map[string]bool{}
		for i, v := range list {
			m, _ := v.(map[string]any)
			changes[i] = arguments(m)
			seen[changes[i].text("paymentId")] = true
		}
		if len(seen) != len(changes) {
			return nil, errs.New(errs.Invalid, "A payment may appear only once.")
		}
		for _, change := range changes {
			if err := c.checkChange(change); err != nil {
				return nil, err
			}
		}
		for _, change := range changes {
			if err := c.applyChange(change); err != nil {
				return nil, err
			}
		}
		return object("updated", len(changes)), nil
	}
}
