// Package bills answers the pages under /bills.
package bills

import (
	"log"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/web"
)

var confirmFields = []string{"billId", "transactionId", "amount"}

func today() string { return bills.TodayLocal(db.Now()) }

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/bills",
		App:   "bills",
		Load:  overview,
		Actions: map[string]web.Action{
			"matchNow": func(e *web.Event) (any, error) {
				user, err := e.RequireUser()
				if err != nil {
					return nil, err
				}
				result, err := bills.RunAutoMatching(e.Ctx, user.ID, nil)
				if err != nil {
					return web.LedgerFailure("matchNow", err, nil)
				}
				return web.Done("matchNow", web.M{"matched": result.Matched}), nil
			},
			"confirmSuggestion": web.FormAction("confirmSuggestion", confirmFields, bills.ParseConfirm,
				func(e *web.Event, userID string, in bills.ConfirmForm) (web.M, error) {
					_, err := bills.AllocateFromInput(e.Ctx, userID, in.BillID, in.TransactionID, in.Amount, "user")
					return nil, err
				}),
			"dismissSuggestion": web.FormAction("dismissSuggestion", confirmFields[:2], bills.ParseDismiss,
				func(e *web.Event, userID string, in bills.DismissForm) (web.M, error) {
					return nil, bills.DismissSuggestion(e.Ctx, userID, in.BillID, in.TransactionID)
				}),
		},
	})
}

func overview(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	day := today()
	// Viewing the page never writes; matches are confirmed by "Match now" or on save paths.
	preview, err := bills.PreviewMatching(e.Ctx, user.ID)
	matchingFailed := err != nil
	if matchingFailed {
		// The overview must still render; the flag tells the UI matching did not run.
		log.Printf("matching preview failed %s", errs.Describe(err))
		preview = bills.Preview{Suggestions: []bills.SuggestionView{}}
	}
	views, err := bills.Views(e.Ctx, user.ID, day)
	if err != nil {
		return nil, err
	}
	all := bills.Group(views, day)
	query := bills.ParseListQuery(e.URL.Query())
	return web.M{
		"today":                day,
		"groups":               web.M{"overdue": all.Overdue, "dueSoon": all.DueSoon, "awaitingRefund": all.AwaitingRefund},
		"openLater":            all.OpenOther,
		"suggestions":          preview.Suggestions,
		"suggestionsTruncated": preview.Truncated,
		"matchingFailed":       matchingFailed,
		"counts":               bills.Count(views, all),
		"autoMatchPending":     preview.AutoPending,
		"query":                query,
		"list":                 bills.Paginate(bills.Filter(views, bills.ListFilter{Q: query.Q, Status: query.Status}, bills.FilterOptions{}), query.Page),
	}, nil
}
