package mcp

import (
	"maps"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/externalapi"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/preferences"
)

// billOut is a bill as the model sees it: amounts are decimal strings of its currency.
func billOut(b externalapi.Bill) jsonx.Object {
	return object("id", b.ID, "kind", b.Kind, "creditorName", b.CreditorName, "invoiceNumber", b.InvoiceNumber,
		"amount", decimalOrNil(b.Amount, b.Currency), "currency", b.Currency, "issueDate", b.IssueDate, "dueDate", b.DueDate,
		"status", b.Status, "overdue", b.Overdue, "paidAmount", decimal(b.PaidAmount, b.Currency),
		"remainingAmount", decimalOrNil(b.RemainingAmount, b.Currency), "lastPaymentDate", b.LastPaymentDate, "notes", b.Notes, "url", b.URL)
}

func (c *toolContext) billByID(id string) (jsonx.Object, error) {
	b, err := externalapi.GetBill(c.ctx, c.userID, id, c.origin, c.today)
	if err != nil {
		return nil, err
	}
	return billOut(b), nil
}

// billAfterChange is the bill when the connection may read bills, else only its
// id: a write permission must not be a way to read a bill by id.
func (c *toolContext) billAfterChange(id string) (any, error) {
	if !c.holds("bills:read") {
		return object("id", id), nil
	}
	return c.billByID(id)
}

// A restricted connection may only name accounts it can see.
func (c *toolContext) checkExpectedAccount(args arguments) error {
	if id := args.text("expectedAccountId"); id != "" {
		return c.requireAccount(id)
	}
	return nil
}

func parseBill(values map[string]any) (bills.Input, error) {
	p := form.ParseJSON(asForm(values))
	in := bills.ParseBill(p)
	return in, parsed(p)
}

// billAllocations is the payments a bill has allocations of.
func (c *toolContext) billAllocations(billID string) ([]string, error) {
	rows, err := db.All[string](c.ctx, "SELECT transaction_id FROM bill_allocations WHERE user_id = ? AND bill_id = ?", c.userID, billID)
	return rows, err
}

func init() {
	handlers["list_bills"] = func(c *toolContext, args arguments) (any, error) {
		query := map[string]any{"limit": formValue(float64(args.limit()))}
		for _, k := range []string{"cursor", "dueFrom", "dueTo", "q"} {
			if args.has(k) {
				query[k] = args.text(k)
			}
		}
		if args.has("status") {
			query["status"] = joined(args.strings("status"))
		}
		p := form.ParseJSON(query)
		q := externalapi.ParseBillsQuery(p)
		if err := parsedQuery(p); err != nil {
			return nil, err
		}
		page, err := externalapi.ListBills(c.ctx, c.userID, q, c.origin,
			externalapi.BillListOptions{Today: c.today, ReturnedFieldsOnly: true, Visibility: &c.grant.Visibility})
		if err != nil {
			return nil, err
		}
		return object("items", each(page.Items, billOut), "nextCursor", page.NextCursor), nil
	}

	handlers["get_bill"] = func(c *toolContext, args arguments) (any, error) {
		id := args.text("billId")
		out, err := c.billByID(id)
		if err != nil {
			return nil, err
		}
		bill, err := bills.Get(c.ctx, c.userID, id)
		if err != nil {
			return nil, err
		}
		allocations, err := bills.ListAllocations(c.ctx, c.userID, id)
		if err != nil {
			return nil, err
		}
		ids := make([]string, len(allocations))
		for i, a := range allocations {
			ids[i] = a.Transaction.ID
		}
		visible, err := c.grant.Visibility.TransactionIDs(c.ctx, c.userID, ids)
		if err != nil {
			return nil, err
		}
		list := []any{}
		for _, a := range allocations {
			if !visible.Has(a.Transaction.ID) {
				continue
			}
			origin := "by the user"
			if a.Origin == "auto" {
				origin = "automatic match"
			}
			entry := object("allocationId", a.ID, "paymentId", a.Transaction.ID, "amount", decimal(a.Amount, bill.Currency), "origin", origin)
			// The payment's own data belongs to transactions:read.
			if c.holds("transactions:read") {
				entry = append(entry, object("bookingDate", a.Transaction.BookingDate, "counterpartyName", a.Transaction.CounterpartyName, "accountId", a.Transaction.AccountID)...)
			}
			list = append(list, entry)
		}
		var expected any
		if bill.ExpectedAccountID != nil && c.grant.Visibility.AccountAllowed(*bill.ExpectedAccountID) {
			expected = *bill.ExpectedAccountID
		}
		return append(out, object("cancelled", bill.Cancelled, "taxYear", bill.TaxYear, "expectedAccountId", expected, "allocations", list)...), nil
	}

	handlers["create_bill"] = func(c *toolContext, args arguments) (any, error) {
		if err := c.checkExpectedAccount(args); err != nil {
			return nil, err
		}
		values := maps.Clone(map[string]any(args))
		if values["currency"] == nil {
			prefs, err := preferences.Get(c.ctx, c.userID)
			if err != nil {
				return nil, err
			}
			values["currency"] = prefs.DefaultCurrency
		}
		in, err := parseBill(values)
		if err != nil {
			return nil, err
		}
		bill, err := bills.Create(c.ctx, c.userID, in, bills.CreateOptions{})
		if err != nil {
			return nil, err
		}
		return c.billByID(bill.ID)
	}

	handlers["update_bill"] = func(c *toolContext, args arguments) (any, error) {
		id := args.text("billId")
		if err := c.checkExpectedAccount(args); err != nil {
			return nil, err
		}
		current, err := bills.Get(c.ctx, c.userID, id)
		if err != nil {
			return nil, err
		}
		values := map[string]any{
			"kind": current.Kind, "creditorName": current.CreditorName, "creditorIban": current.CreditorIBAN,
			"amount": decimalOrNil(current.Amount, current.Currency), "currency": current.Currency,
			"issueDate": current.IssueDate, "dueDate": current.DueDate, "reference": current.Reference,
			"referenceType": current.ReferenceType, "message": current.Message, "invoiceNumber": current.InvoiceNumber,
			"expectedAccountId": current.ExpectedAccountID, "notes": current.Notes, "taxYear": current.TaxYear,
		}
		for k, v := range args {
			if k != "billId" {
				values[k] = v
			}
		}
		in, err := parseBill(values)
		if err != nil {
			return nil, err
		}
		if _, err := bills.Update(c.ctx, c.userID, id, in); err != nil {
			return nil, err
		}
		return c.billAfterChange(id)
	}

	handlers["set_bill_cancelled"] = func(c *toolContext, args arguments) (any, error) {
		id := args.text("billId")
		cancelled, _ := args["cancelled"].(bool)
		if _, err := bills.SetCancelled(c.ctx, c.userID, id, cancelled); err != nil {
			return nil, err
		}
		return c.billAfterChange(id)
	}

	handlers["delete_bill"] = func(c *toolContext, args arguments) (any, error) {
		id := args.text("billId")
		if _, err := bills.Get(c.ctx, c.userID, id); err != nil {
			return nil, err
		}
		if c.grant.Visibility.Restricted() {
			allocated, err := c.billAllocations(id)
			if err != nil {
				return nil, err
			}
			visible, err := c.grant.Visibility.TransactionIDs(c.ctx, c.userID, allocated)
			if err != nil {
				return nil, err
			}
			for _, t := range allocated {
				if !visible.Has(t) {
					return nil, errs.New(errs.Invalid, "This bill has payments allocated that this connection cannot see, so it cannot delete it.")
				}
			}
		}
		if err := bills.Delete(c.ctx, c.userID, id); err != nil {
			return nil, err
		}
		return object("deleted", true, "billId", id), nil
	}
}
