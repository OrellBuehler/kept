package accounts

import (
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/tax"
	"github.com/OrellBuehler/kept/server/internal/web"
)

var transactionFields = []string{"bookingDate", "valueDate", "amount", "counterpartyName", "counterpartyIban", "description", "reference", "note"}

type newTransaction struct {
	Input      ledger.TransactionInput
	CategoryID *string
	RequestID  *string
	TypedNow   bool
}

func addTransaction(s submission) (any, error) {
	const action = "addTransaction"
	values := s.form.Values(append(transactionFields, "categoryId")...)
	in, problems := parsed(s.form, func(p *form.Parser) newTransaction {
		return newTransaction{ledger.ParseTransaction(s.account.Currency)(p), form.OptionalID(p, "categoryId"), ledger.ParseRequestID(p), p.Checkbox("typedNow")}
	})
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	created, err := ledger.CreateManualTransaction(s.e.Ctx, s.userID, s.account.ID, in.Input, in.CategoryID, in.RequestID, in.TypedNow)
	if err != nil {
		return web.LedgerFailure(action, err, values)
	}
	return done(action, web.M{"id": created.ID})
}

func updateTransaction(s submission) (any, error) {
	const action = "updateTransaction"
	values := s.form.Values(append([]string{"transactionId"}, transactionFields...)...)
	id, problems := parsed(s.form, one("transactionId"))
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	existing, err := ownedTransaction(s.e, s.userID, s.account.ID, id)
	if err != nil {
		return nil, err
	}
	parse := ledger.ParseTransactionNote
	if existing.Source == "manual" {
		parse = ledger.ParseTransaction(s.account.Currency)
	}
	in, problems := parsed(s.form, parse)
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	_, err = ledger.UpdateTransaction(s.e.Ctx, s.userID, existing.ID, in)
	return outcome(action, err, values, web.M{"id": existing.ID})
}

// onPayment is an action on one of the account's payments: the form is read, the
// payment has to be the account's, then run.
func onPayment[T any](name string, fields []string, parse func(p *form.Parser) T, id func(in T) string,
	run func(s submission, existing *ledger.TransactionView, in T) (web.M, error),
) web.Action {
	return onAccount(func(s submission) (any, error) {
		values := s.form.Values(fields...)
		in, problems := parsed(s.form, parse)
		if problems != nil {
			return web.Refuse(name, problems, values)
		}
		existing, err := ownedTransaction(s.e, s.userID, s.account.ID, id(in))
		if err != nil {
			return nil, err
		}
		more, err := run(s, existing, in)
		return outcome(name, err, values, more)
	})
}

func tagged(in tax.TagInput) string { return in.TransactionID }

func itself(id string) string { return id }

// setSplits replaces the parts of a split payment; no rows means it is no longer split.
func setSplits(s submission) (any, error) {
	const action = "setSplits"
	values := s.form.Values("transactionId")
	var parts []ledger.SplitInput
	id, problems := parsed(s.form, func(p *form.Parser) string {
		id := form.ID(p, "transactionId")
		parts = ledger.ParseSplitParts(p, s.form, s.account.Currency)
		return id
	})
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	existing, err := ownedTransaction(s.e, s.userID, s.account.ID, id)
	if err != nil {
		return nil, err
	}
	err = ledger.SetSplits(s.e.Ctx, s.userID, existing.ID, parts)
	return outcome(action, err, values, web.M{"id": existing.ID})
}

var transactionActions = map[string]web.Action{
	"setSplits":         onAccount(setSplits),
	"addTransaction":    onAccount(addTransaction),
	"updateTransaction": onAccount(updateTransaction),
	"setTaxYear": onPayment("setTaxYear", []string{"transactionId", "taxYear"}, tax.ParseTaxTag, tagged,
		func(s submission, existing *ledger.TransactionView, in tax.TagInput) (web.M, error) {
			return nil, tax.SetTransactionTaxYear(s.e.Ctx, s.userID, existing.ID, in.Year)
		}),
	"setDeductionYear": onPayment("setDeductionYear", []string{"transactionId", "deductionYear"}, tax.ParseDeductionYearTag, tagged,
		func(s submission, existing *ledger.TransactionView, in tax.TagInput) (web.M, error) {
			return nil, tax.SetTransactionDeductionYear(s.e.Ctx, s.userID, existing.ID, in.Year)
		}),
	"deleteTransaction": onPayment("deleteTransaction", []string{"transactionId"}, one("transactionId"), itself,
		func(s submission, existing *ledger.TransactionView, _ string) (web.M, error) {
			return web.M{"id": existing.ID}, ledger.DeleteTransaction(s.e.Ctx, s.userID, existing.ID)
		}),
	"setCategory": onPayment("setCategory", []string{"transactionId", "categoryId"},
		func(p *form.Parser) categorized {
			return categorized{form.ID(p, "transactionId"), form.OptionalID(p, "categoryId")}
		},
		func(in categorized) string { return in.TransactionID },
		func(s submission, existing *ledger.TransactionView, in categorized) (web.M, error) {
			if err := ledger.AssignCategory(s.e.Ctx, s.userID, existing.ID, in.CategoryID); err != nil {
				return nil, err
			}
			// "Always use this category for <payee>", accepted with `alwaysCategorize`.
			offer, err := ledger.OfferPayeeRule(s.e.Ctx, s.userID, existing.ID, in.CategoryID)
			return web.M{"id": existing.ID, "offer": offer}, err
		}),
	"alwaysCategorize": onPayment("alwaysCategorize", []string{"transactionId", "categoryId"}, two("transactionId", "categoryId"),
		func(in [2]string) string { return in[0] },
		func(s submission, existing *ledger.TransactionView, in [2]string) (web.M, error) {
			result, err := ledger.CreatePayeeRule(s.e.Ctx, s.userID, existing.ID, in[1])
			if err != nil {
				return nil, err
			}
			return web.M{"categorized": result.Categorized}, nil
		}),
}

type categorized struct {
	TransactionID string
	CategoryID    *string
}
