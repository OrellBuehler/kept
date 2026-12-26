package accounts

import (
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/web"
)

func addSnapshot(s submission) (any, error) {
	const action = "addSnapshot"
	values := s.form.Values("date", "amount", "note")
	in, problems := parsed(s.form, ledger.ParseSnapshot(s.account.Currency))
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	created, err := ledger.CreateSnapshot(s.e.Ctx, s.userID, s.account.ID, in)
	if err != nil {
		return web.LedgerFailure(action, err, values)
	}
	return done(action, web.M{"id": created.ID})
}

func deleteSnapshot(s submission) (any, error) {
	const action = "deleteSnapshot"
	values := s.form.Values("snapshotId")
	id, problems := parsed(s.form, one("snapshotId"))
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	existing, err := findOwned("Balance", s.account.ID, ledger.GetSnapshot, func(v *ledger.SnapshotView) string { return v.AccountID })(s.e, s.userID, id)
	if err != nil {
		return nil, err
	}
	err = ledger.DeleteSnapshot(s.e.Ctx, s.userID, existing.ID)
	return outcome(action, err, values, web.M{"id": existing.ID})
}

var snapshotActions = map[string]web.Action{
	"addSnapshot":    onAccount(addSnapshot),
	"deleteSnapshot": onAccount(deleteSnapshot),
}
