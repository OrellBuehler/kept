// Package transfers finds, links and mirrors the payments between a user's own
// accounts, and decides what counts as such a transfer.
package transfers

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/pillar3a"
)

// NotInLinkedTransfer is the SQL condition that the transaction (the alias of
// the transactions table) is not on either side of a linked transfer.
func NotInLinkedTransfer(alias string) string {
	return "not exists (select 1 from transfers where transfers.status = 'linked' and (transfers.out_transaction_id = " +
		alias + ".id or transfers.in_transaction_id = " + alias + ".id))"
}

type TransferRow struct {
	ID               string  `db:"id" json:"id"`
	AccountID        string  `db:"account_id" json:"accountId"`
	Amount           int64   `db:"amount" json:"amount"`
	Currency         string  `db:"currency" json:"currency"`
	Reference        *string `db:"reference" json:"reference"`
	CounterpartyIBAN *string `db:"counterparty_iban" json:"counterpartyIban"`
	// Source is passed when known: a mirror is never a contribution payment.
	Source string `db:"source" json:"source"`
}

// TransferExclusion is the one place that decides what counts as an own-account
// transfer for income and expense totals. A row in a linked transfer is a
// transfer. Rows that are not linked fall back to a heuristic: the counterparty
// IBAN is the IBAN (or deposit or top-up IBAN) of another account of the user,
// archived ones included, or an outgoing payment carries a pillar 3a
// portfolio's deposit reference. A row the user unlinked (a dismissed
// transfer) is no transfer to the IBAN heuristic either: "this is not a
// transfer" wins.
type TransferExclusion struct {
	linked, dismissed jsonx.Set
	ibanOwners        map[string]jsonx.Set
	depositReferences jsonx.Set
}

func LoadTransferExclusion(ctx context.Context, userID string) (*TransferExclusion, error) {
	e := &TransferExclusion{linked: jsonx.Set{}, dismissed: jsonx.Set{}, ibanOwners: map[string]jsonx.Set{}}
	rows, err := db.All[claim](ctx, "SELECT out_transaction_id, in_transaction_id, status FROM transfers WHERE user_id = ? AND status IN ('linked', 'dismissed')", userID)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		into := e.dismissed
		if r.Status == "linked" {
			into = e.linked
		}
		r.addTo(into)
	}
	// An IBAN can name several accounts: two accounts may be topped up through the same one.
	type account struct {
		ID          string  `db:"id"`
		IBAN        *string `db:"iban"`
		DepositIBAN *string `db:"deposit_iban"`
	}
	accounts, err := db.All[account](ctx, "SELECT id, iban, deposit_iban FROM accounts WHERE user_id = ?", userID)
	if err != nil {
		return nil, err
	}
	for _, a := range accounts {
		for _, v := range []*string{a.IBAN, a.DepositIBAN} {
			if v == nil || *v == "" {
				continue
			}
			key := iban.Normalize(*v)
			if e.ibanOwners[key] == nil {
				e.ibanOwners[key] = jsonx.Set{}
			}
			e.ibanOwners[key].Add(a.ID)
		}
	}
	e.depositReferences, err = pillar3a.PortfolioDepositReferences(ctx, userID)
	return e, err
}

// IsTransfer reports whether the row moves money between the user's own
// accounts and so is neither income nor an expense.
func (e *TransferExclusion) IsTransfer(row TransferRow) bool {
	if e.linked.Has(row.ID) {
		return true
	}
	if e.dismissed.Has(row.ID) {
		return false
	}
	if row.CounterpartyIBAN != nil && *row.CounterpartyIBAN != "" {
		for id := range e.ibanOwners[iban.Normalize(*row.CounterpartyIBAN)] {
			if id != row.AccountID {
				return true
			}
		}
	}
	return pillar3a.IsContributionPayment(e.depositReferences,
		pillar3a.Payment{Amount: row.Amount, Currency: row.Currency, Reference: row.Reference, Source: row.Source})
}
