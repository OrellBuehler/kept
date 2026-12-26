// Package accounts answers the pages of accounts, their institutions and payments.
package accounts

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/web"
)

var accountFields = []string{"institutionId", "name", "type", "currency", "iban", "contractNumber", "websiteUrl", "depositIban",
	"openingBalance", "openingDate", "noticeMonths", "freeWithdrawal", "freeWithdrawalPeriod", "share", "sharedWith", "sortOrder",
	"fillFromTransfers", "tradesMoveCash"}

// parsed reads a form; problems is non-nil when the form is refused.
func parsed[T any](f *form.Form, parse func(p *form.Parser) T) (in T, problems form.Errors) {
	p := form.Parse(f)
	in = parse(p)
	if !p.OK() {
		problems = p.Errors()
	}
	return in, problems
}

// one reads a required id field.
func one(name string) func(p *form.Parser) string {
	return func(p *form.Parser) string { return form.ID(p, name) }
}

// two reads two required id fields.
func two(first, second string) func(p *form.Parser) [2]string {
	return func(p *form.Parser) [2]string { return [2]string{form.ID(p, first), form.ID(p, second)} }
}

func done(action string, more web.M) (any, error) { return web.Done(action, more), nil }

// outcome is done, or the ledger failure of err.
func outcome(action string, err error, values jsonx.Object, more web.M) (any, error) {
	if err != nil {
		return web.LedgerFailure(action, err, values)
	}
	return done(action, more)
}

// findOwned is a record looked up by id that has to belong to the account in the address.
func findOwned[T any](what, accountID string, find func(context.Context, string, string) (T, error), accountOf func(T) string) func(e *web.Event, userID, id string) (T, error) {
	return func(e *web.Event, userID, id string) (T, error) {
		found, err := find(e.Ctx, userID, id)
		if err != nil {
			return found, web.OrNotFound(err)
		}
		if accountOf(found) != accountID {
			return found, web.NewError(404, what+" not found.")
		}
		return found, nil
	}
}

func ownedTransaction(e *web.Event, userID, accountID, id string) (*ledger.TransactionView, error) {
	return findOwned("Payment", accountID, ledger.GetTransaction, func(t *ledger.TransactionView) string { return t.AccountID })(e, userID, id)
}

func isNotFound(err error) bool { return errs.Is(err, errs.NotFoundCode) }
