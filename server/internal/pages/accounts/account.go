package accounts

import (
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/transfers"
	"github.com/OrellBuehler/kept/server/internal/web"
)

// submission is one action on the account in the address.
type submission struct {
	e       *web.Event
	userID  string
	account *ledger.AccountView
	form    *form.Form
}

// onAccount runs an action once the account in the address is found to be the user's.
func onAccount(run func(s submission) (any, error)) web.Action {
	return func(e *web.Event) (any, error) {
		user, err := e.RequireUser()
		if err != nil {
			return nil, err
		}
		account, err := ledger.GetAccount(e.Ctx, user.ID, e.Params["id"], "")
		if err != nil {
			return nil, web.OrNotFound(err)
		}
		f, err := e.Form()
		if err != nil {
			return nil, err
		}
		return run(submission{e, user.ID, account, f})
	}
}

// toggle runs an action that needs nothing but the account in the address.
func toggle(name string, run func(e *web.Event, userID, id string) error) web.Action {
	return func(e *web.Event) (any, error) {
		user, err := e.RequireUser()
		if err != nil {
			return nil, err
		}
		if err := run(e, user.ID, e.Params["id"]); err != nil {
			return nil, web.OrNotFound(err)
		}
		return done(name, nil)
	}
}

func updateAccount(s submission) (any, error) {
	const action = "updateAccount"
	values := s.form.Values(accountFields...)
	in, problems := parsed(s.form, ledger.ParseAccount)
	if problems != nil {
		return web.Refuse(action, problems, values)
	}
	// Apps released before the field post no websiteUrl; that keeps the stored link.
	in.WebsiteURL.Set = s.form.Has("websiteUrl")
	_, err := ledger.UpdateAccount(s.e.Ctx, s.userID, s.account.ID, in)
	return outcome(action, err, values, nil)
}

func markChecked(s submission) (any, error) {
	_, err := ledger.MarkAccountChecked(s.e.Ctx, s.userID, s.account.ID, db.Now())
	if err != nil {
		return web.LedgerFailure("markChecked", err, web.M{})
	}
	return done("markChecked", nil)
}

func enableFillFromTransfers(s submission) (any, error) {
	result, err := transfers.EnableFill(s.e.Ctx, s.userID, s.account.ID)
	if err != nil {
		return web.LedgerFailure("enableFillFromTransfers", err, web.M{})
	}
	return done("enableFillFromTransfers", web.M{"paired": result.Paired, "mirrored": result.Mirrored, "needsAmount": result.NeedsAmount})
}

func init() {
	actions := map[string]web.Action{
		"updateAccount": onAccount(updateAccount),
		"archive": toggle("archive", func(e *web.Event, userID, id string) error {
			_, err := ledger.ArchiveAccount(e.Ctx, userID, id)
			return err
		}),
		"markChecked": onAccount(markChecked),
		"unarchive": toggle("unarchive", func(e *web.Event, userID, id string) error {
			_, err := ledger.UnarchiveAccount(e.Ctx, userID, id)
			return err
		}),
		"deleteAccount": func(e *web.Event) (any, error) {
			user, err := e.RequireUser()
			if err != nil {
				return nil, err
			}
			if err := ledger.DeleteAccount(e.Ctx, user.ID, e.Params["id"]); err != nil {
				return nil, web.OrNotFound(err)
			}
			return web.Redirect(303, "/accounts")
		},
		"enableFillFromTransfers": onAccount(enableFillFromTransfers),
	}
	for _, group := range []map[string]web.Action{transactionActions, receiptActions, transferActions, snapshotActions, tradeActions, portfolioActions} {
		for name, action := range group {
			actions[name] = action
		}
	}
	web.RegisterPage(web.Page{Route: "(app)/accounts/[id]", App: "accounts/[id]", Load: load, Actions: actions})
}
