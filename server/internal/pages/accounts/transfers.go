package accounts

import (
	"slices"

	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/transfers"
	"github.com/OrellBuehler/kept/server/internal/web"
)

func unlinkTransfer(s submission) (any, error) {
	const action = "unlinkTransfer"
	values := s.form.Values("transactionId")
	id, problems := parsed(s.form, one("transactionId"))
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	existing, err := ownedTransaction(s.e, s.userID, s.account.ID, id)
	if err != nil {
		return nil, err
	}
	if existing.Transfer == nil {
		return web.Error(404, "Transfer not found.")
	}
	err = transfers.Unlink(s.e.Ctx, s.userID, existing.Transfer.ID)
	return outcome(action, err, values, web.M{"id": existing.ID})
}

func linkTransfer(s submission) (any, error) {
	const action = "linkTransfer"
	values := s.form.Values("transactionId", "peerId")
	ids, problems := parsed(s.form, two("transactionId", "peerId"))
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	existing, err := ownedTransaction(s.e, s.userID, s.account.ID, ids[0])
	if err != nil {
		return nil, err
	}
	peer, err := ledger.GetTransaction(s.e.Ctx, s.userID, ids[1])
	if err != nil {
		return nil, web.OrNotFound(err)
	}
	out, in := existing.ID, peer.ID
	if existing.Amount >= 0 {
		out, in = in, out
	}
	transferID, err := transfers.LinkManually(s.e.Ctx, s.userID, out, in)
	return outcome(action, err, values, web.M{"id": existing.ID, "transferId": transferID})
}

// transferCandidates suggests peers for the "Link as transfer" picker.
func transferCandidates(s submission) (any, error) {
	const action = "transferCandidates"
	values := s.form.Values("transactionId")
	id, problems := parsed(s.form, one("transactionId"))
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	existing, err := ownedTransaction(s.e, s.userID, s.account.ID, id)
	if err != nil {
		return nil, err
	}
	candidates, err := transfers.TransferCandidates(s.e.Ctx, s.userID, existing.ID)
	if err != nil {
		return nil, err
	}
	return done(action, web.M{"transactionId": existing.ID, "candidates": candidates})
}

// pendingTransfer is one of the account's transfers that waits for an amount.
func pendingTransfer(s submission, transferID string) (*transfers.NeedsAmountView, error) {
	list, err := transfers.ListNeedsAmount(s.e.Ctx, s.userID, s.account.ID)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(list, func(n transfers.NeedsAmountView) bool { return n.TransferID == transferID })
	if at < 0 {
		return nil, web.NewError(404, "Transfer not found.")
	}
	return &list[at], nil
}

func resolveNeedsAmount(s submission) (any, error) {
	const action = "resolveNeedsAmount"
	values := s.form.Values("transferId", "amount")
	id, problems := parsed(s.form, one("transferId"))
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	pending, err := pendingTransfer(s, id)
	if err != nil {
		return nil, err
	}
	amount, problems := parsed(s.form, func(p *form.Parser) int64 { return p.Str("amount").Amount(pending.TargetCurrency, true) })
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	err = transfers.ResolveNeedsAmount(s.e.Ctx, s.userID, pending.TransferID, amount)
	return outcome(action, err, values, web.M{"id": pending.TransferID})
}

// linkNeedsAmount is "Link instead": it ties the source of a needs-amount
// transfer to a booked row of this account.
func linkNeedsAmount(s submission) (any, error) {
	const action = "linkNeedsAmount"
	values := s.form.Values("transferId", "peerId")
	ids, problems := parsed(s.form, two("transferId", "peerId"))
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	pending, err := pendingTransfer(s, ids[0])
	if err != nil {
		return nil, err
	}
	_, err = transfers.LinkNeedsAmountTo(s.e.Ctx, s.userID, pending.TransferID, ids[1])
	return outcome(action, err, values, web.M{"id": pending.TransferID})
}

var transferActions = map[string]web.Action{
	"unlinkTransfer":     onAccount(unlinkTransfer),
	"linkTransfer":       onAccount(linkTransfer),
	"transferCandidates": onAccount(transferCandidates),
	"resolveNeedsAmount": onAccount(resolveNeedsAmount),
	"linkNeedsAmount":    onAccount(linkNeedsAmount),
}
