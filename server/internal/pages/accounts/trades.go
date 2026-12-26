package accounts

import (
	"github.com/OrellBuehler/kept/server/internal/investments"
	"github.com/OrellBuehler/kept/server/internal/web"
)

var tradeFields = []string{"securityId", "date", "side", "quantity", "splitNew", "splitOld", "price", "fees", "amount", "note"}

func ownedTrade(s submission, id string) (investments.TradeView, error) {
	return findOwned("Trade", s.account.ID, investments.GetTrade, func(t investments.TradeView) string { return t.AccountID })(s.e, s.userID, id)
}

func addTrade(s submission) (any, error) {
	const action = "addTrade"
	values := s.form.Values(tradeFields...)
	in, problems := parsed(s.form, investments.ParseTrade(s.account.Currency))
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	created, err := investments.CreateTrade(s.e.Ctx, s.userID, s.account.ID, in)
	if err != nil {
		return web.LedgerFailure(action, err, values)
	}
	return done(action, web.M{"id": created.ID})
}

func updateTrade(s submission) (any, error) {
	const action = "updateTrade"
	values := s.form.Values(append([]string{"tradeId"}, tradeFields...)...)
	id, problems := parsed(s.form, one("tradeId"))
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	existing, err := ownedTrade(s, id)
	if err != nil {
		return nil, err
	}
	in, problems := parsed(s.form, investments.ParseTrade(s.account.Currency))
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	_, err = investments.UpdateTrade(s.e.Ctx, s.userID, existing.ID, in)
	return outcome(action, err, values, web.M{"id": existing.ID})
}

func deleteTrade(s submission) (any, error) {
	const action = "deleteTrade"
	values := s.form.Values("tradeId")
	id, problems := parsed(s.form, one("tradeId"))
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	existing, err := ownedTrade(s, id)
	if err != nil {
		return nil, err
	}
	err = investments.DeleteTrade(s.e.Ctx, s.userID, existing.ID)
	return outcome(action, err, values, web.M{"id": existing.ID})
}

var tradeActions = map[string]web.Action{
	"addTrade":    onAccount(addTrade),
	"updateTrade": onAccount(updateTrade),
	"deleteTrade": onAccount(deleteTrade),
}
