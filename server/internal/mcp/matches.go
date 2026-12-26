package mcp

import (
	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/externalapi"
)

func init() {
	handlers["list_match_suggestions"] = func(c *toolContext, args arguments) (any, error) {
		all, err := bills.GetSuggestions(c.ctx, c.userID, bills.SuggestionOptions{BillID: args.text("billId"), Visibility: &c.grant.Visibility})
		if err != nil {
			return nil, err
		}
		page, err := externalapi.PageInMemory(all, func(s bills.SuggestionView) externalapi.Key {
			var due any
			if s.Bill.DueDate != nil {
				due = *s.Bill.DueDate
			}
			return externalapi.Key{due, s.BillID, s.TransactionID}
		}, 3, args.limit(), args.optional("cursor"))
		if err != nil {
			return nil, err
		}
		items := []any{}
		for _, s := range page.Items {
			items = append(items, object(
				"billId", s.BillID, "paymentId", s.TransactionID, "rule", s.Rule, "confidence", s.Confidence,
				"amount", decimal(s.Amount, s.Bill.Currency), "currency", s.Bill.Currency, "ambiguous", s.Ambiguous, "auto", s.Auto,
				"bill", object("creditorName", s.Bill.CreditorName, "invoiceNumber", s.Bill.InvoiceNumber, "kind", s.Bill.Kind,
					"amount", decimalOrNil(s.Bill.Amount, s.Bill.Currency), "dueDate", s.Bill.DueDate),
				"payment", object("accountId", s.Transaction.AccountID, "bookingDate", s.Transaction.BookingDate,
					"amount", decimal(s.Transaction.Amount, s.Transaction.Currency), "currency", s.Transaction.Currency,
					"counterpartyName", s.Transaction.CounterpartyName, "description", s.Transaction.Description),
			))
		}
		return object("items", items, "nextCursor", page.NextCursor), nil
	}

	handlers["list_payment_candidates"] = func(c *toolContext, args arguments) (any, error) {
		size := defaultLimit
		result, err := bills.CandidateTransactions(c.ctx, c.userID, args.text("billId"), bills.CandidateOptions{
			Q: args.text("q"), Page: args.number("page"), PageSize: &size, Visibility: &c.grant.Visibility, ReturnedFieldsOnly: true,
		})
		if err != nil {
			return nil, err
		}
		items := []any{}
		for _, t := range result.Items {
			items = append(items, object(
				"paymentId", t.ID, "accountId", t.AccountID, "bookingDate", t.BookingDate, "amount", decimal(t.Amount, t.Currency),
				"currency", t.Currency, "counterpartyName", t.CounterpartyName, "description", t.Description,
				"unallocated", decimal(t.Unallocated, t.Currency), "suggestedAmount", decimal(t.SuggestedAmount, t.Currency),
			))
		}
		return object("items", items, "total", result.Total, "page", result.Page, "pageCount", result.PageCount), nil
	}

	handlers["allocate_payment"] = func(c *toolContext, args arguments) (any, error) {
		billID, paymentID := args.text("billId"), args.text("paymentId")
		if err := c.requireTransaction(paymentID); err != nil {
			return nil, err
		}
		created, err := bills.AllocateFromInput(c.ctx, c.userID, billID, paymentID, args.text("amount"), "user")
		if err != nil {
			return nil, err
		}
		return object("allocationId", created.ID, "billId", billID, "paymentId", paymentID), nil
	}

	handlers["remove_allocation"] = func(c *toolContext, args arguments) (any, error) {
		id := args.text("allocationId")
		payment, err := db.First[string](c.ctx, "SELECT transaction_id FROM bill_allocations WHERE user_id = ? AND id = ? LIMIT 1", c.userID, id)
		if err != nil {
			return nil, err
		}
		if payment == nil {
			return nil, errs.NotFound("Allocation")
		}
		visible, err := c.grant.Visibility.TransactionIDs(c.ctx, c.userID, []string{*payment})
		if err != nil {
			return nil, err
		}
		if !visible.Has(*payment) {
			return nil, errs.NotFound("Allocation")
		}
		if err := bills.RemoveAllocation(c.ctx, c.userID, id); err != nil {
			return nil, err
		}
		return object("removed", true, "allocationId", id), nil
	}

	handlers["dismiss_suggestion"] = func(c *toolContext, args arguments) (any, error) {
		billID, paymentID := args.text("billId"), args.text("paymentId")
		if err := c.requireTransaction(paymentID); err != nil {
			return nil, err
		}
		if err := bills.DismissSuggestion(c.ctx, c.userID, billID, paymentID); err != nil {
			return nil, err
		}
		return object("dismissed", true, "billId", billID, "paymentId", paymentID), nil
	}

	handlers["run_auto_match"] = func(c *toolContext, _ arguments) (any, error) {
		result, err := bills.RunAutoMatching(c.ctx, c.userID, &c.grant.Visibility)
		if err != nil {
			return nil, err
		}
		return object("matched", result.Matched, "remainingSuggestions", len(result.Suggestions), "truncated", result.Truncated), nil
	}
}
