package bills

import (
	"context"
	"regexp"
	"slices"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/qrbill"
	"github.com/OrellBuehler/kept/server/internal/web"
)

// owned answers 404 for a bill that is not the user's before the form is read.
func owned(run func(e *web.Event, userID string, bill bills.WithStatus) (any, error)) web.Action {
	return func(e *web.Event) (any, error) {
		user, err := e.RequireUser()
		if err != nil {
			return nil, err
		}
		bill, err := bills.ViewOf(e.Ctx, user.ID, e.Params["id"], today())
		if err != nil {
			return nil, web.OrNotFound(err)
		}
		return run(e, user.ID, bill)
	}
}

// formAction is a form of one bill of the user.
func formAction(action web.Action) web.Action {
	return owned(func(e *web.Event, _ string, _ bills.WithStatus) (any, error) { return action(e) })
}

// billAction runs what needs no form: cancel, uncancel.
func billAction(name string, run func(ctx context.Context, userID, id string) (bills.View, error)) web.Action {
	return func(e *web.Event) (any, error) {
		user, err := e.RequireUser()
		if err != nil {
			return nil, err
		}
		if _, err := run(e.Ctx, user.ID, e.Params["id"]); err != nil {
			return nil, web.OrNotFound(err)
		}
		return web.Done(name, nil), nil
	}
}

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/bills/[id]",
		App:   "bills/[id]",
		Load:  detail,
		Actions: map[string]web.Action{
			"update": formAction(web.FormAction("update", bills.FormFields, bills.ParseBill,
				func(e *web.Event, userID string, in bills.Input) (web.M, error) {
					if _, err := bills.Update(e.Ctx, userID, e.Params["id"], in); err != nil {
						return nil, err
					}
					bills.AutoMatchQuietly(e.Ctx, userID)
					return nil, nil
				})),
			"cancel":   billAction("cancel", bills.Cancel),
			"uncancel": billAction("uncancel", bills.Uncancel),
			"delete": func(e *web.Event) (any, error) {
				user, err := e.RequireUser()
				if err != nil {
					return nil, err
				}
				if err := bills.Delete(e.Ctx, user.ID, e.Params["id"]); err != nil {
					return nil, web.OrNotFound(err)
				}
				return web.Redirect(303, "/bills")
			},
			"allocate": formAction(web.FormAction("allocate", []string{"transactionId", "amount"}, bills.ParseAllocate,
				func(e *web.Event, userID string, in bills.AllocateForm) (web.M, error) {
					_, err := bills.AllocateFromInput(e.Ctx, userID, e.Params["id"], in.TransactionID, in.Amount, "user")
					return nil, err
				})),
			"removeAllocation":  owned(removeAllocation),
			"dismissSuggestion": formAction(transactionAction("dismissSuggestion", bills.DismissSuggestion)),
			"undismiss":         formAction(transactionAction("undismiss", bills.UndismissSuggestion)),
			"attachDocument":    owned(attachDocument),
			"reextract":         owned(reextract),
		},
	})
}

func transactionAction(name string, run func(ctx context.Context, userID, billID, transactionID string) error) web.Action {
	return web.FormAction(name, []string{"transactionId"}, bills.ParseDismissForBill,
		func(e *web.Event, userID, transactionID string) (web.M, error) {
			return nil, run(e.Ctx, userID, e.Params["id"], transactionID)
		})
}

var pageNumber = regexp.MustCompile(`^\d{1,6}$`)

// slipsWithoutBill is how many payment slips of the bill's PDF no bill was made from yet.
func slipsWithoutBill(ctx context.Context, userID string, bill bills.View) (int, error) {
	if bill.Extraction == nil || bill.DocumentID == nil {
		return 0, nil
	}
	slips := qrbill.SlipCount(bill.Extraction.Warnings)
	if slips < 2 {
		return 0, nil
	}
	made, err := qrbill.BillsOfDocument(ctx, userID, *bill.DocumentID)
	// Two bills for the same payment were made from one slip.
	billed := jsonx.Set{}
	for _, b := range made {
		billed.Add(jsonx.MarshalString(b.SlipValues))
	}
	return max(0, slips-len(billed)), err
}

type link struct {
	ID     string `db:"id" json:"id"`
	Label  string `db:"label" json:"label"`
	URL    string `db:"url" json:"url"`
	Source string `db:"source" json:"source"`
}

func detail(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	bill, err := bills.ViewOf(e.Ctx, user.ID, e.Params["id"], today())
	if err != nil {
		return nil, web.OrNotFound(err)
	}
	q := js.Trim(e.Query("q"))
	links, err := db.All[link](e.Ctx, "SELECT id, label, url, source FROM external_links WHERE user_id = ? AND entity_type = 'bill' AND entity_id = ? ORDER BY created_at, id", user.ID, bill.ID)
	if err != nil {
		return nil, err
	}
	allocations, err := bills.ListAllocations(e.Ctx, user.ID, bill.ID)
	if err != nil {
		return nil, err
	}
	suggestions, err := bills.GetSuggestions(e.Ctx, user.ID, bills.SuggestionOptions{BillID: bill.ID})
	if err != nil {
		return nil, err
	}
	dismissed, err := bills.ListDismissed(e.Ctx, user.ID, bill.ID)
	if err != nil {
		return nil, err
	}
	page := 1
	if v := e.Query("page"); pageNumber.MatchString(v) {
		n, _ := strconv.Atoi(v)
		page = max(1, n)
	}
	candidates, err := bills.CandidateTransactions(e.Ctx, user.ID, bill.ID, bills.CandidateOptions{Q: q, Page: &page})
	if err != nil {
		return nil, err
	}
	accounts, err := accountOptions(e.Ctx, user.ID, bill.ExpectedAccountID)
	if err != nil {
		return nil, err
	}
	var document *bills.DocumentMeta
	if bill.DocumentID != nil {
		meta, err := bills.GetDocumentMeta(e.Ctx, user.ID, *bill.DocumentID)
		if err != nil {
			return nil, web.OrNotFound(err)
		}
		document = &meta
	}
	open, err := slipsWithoutBill(e.Ctx, user.ID, bill.View)
	if err != nil {
		return nil, err
	}
	return web.M{
		"bill": bill, "links": links, "allocations": allocations, "suggestions": suggestions, "dismissed": dismissed,
		"candidates": candidates, "candidateQuery": q, "accounts": accounts, "document": document, "slipsWithoutBill": open,
	}, nil
}

func removeAllocation(e *web.Event, userID string, bill bills.WithStatus) (any, error) {
	const name = "removeAllocation"
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	values := f.Values("allocationId")
	p := form.Parse(f)
	allocationID := bills.ParseRemoveAllocation(p)
	if !p.OK() {
		return web.Refuse(name, p.Errors(), values)
	}
	list, err := bills.ListAllocations(e.Ctx, userID, bill.ID)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(list, func(a bills.AllocationView) bool { return a.ID == allocationID }) {
		return web.Fail(404, jsonx.Object{
			{Key: "action", Value: name},
			{Key: "errors", Value: form.Error("", "Linked payment not found.")},
			{Key: "values", Value: values},
		})
	}
	if err := bills.RemoveAllocation(e.Ctx, userID, allocationID); err != nil {
		return web.LedgerFailure(name, err, values)
	}
	return web.Done(name, nil), nil
}

func attachDocument(e *web.Event, userID string, bill bills.WithStatus) (any, error) {
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	file, problem := bills.ReadUpload(f)
	if problem != "" {
		return bills.UploadFailure("attachDocument", problem)
	}
	if _, err := bills.SweepUnreferencedDocuments(e.Ctx, userID); err != nil {
		return nil, err
	}
	document, err := bills.StoreDocument(e.Ctx, userID, file.Data, file.Name, file.Type)
	if err == nil {
		if _, err = bills.AttachDocument(e.Ctx, userID, bill.ID, document.ID); err == nil {
			return web.Done("attachDocument", nil), nil
		}
		if _, cleanup := bills.DeleteDocumentIfUnused(e.Ctx, userID, &document.ID); cleanup != nil {
			return nil, cleanup
		}
	}
	return web.LedgerFailure("attachDocument", err, nil)
}

func reextract(e *web.Event, userID string, bill bills.WithStatus) (any, error) {
	refuse := func(messages []string) (any, error) {
		return web.Fail(400, jsonx.Object{
			{Key: "action", Value: "reextract"},
			{Key: "errors", Value: jsonx.Object{{Key: "form", Value: messages}}},
			{Key: "values", Value: jsonx.Object{}},
		})
	}
	if bill.DocumentID == nil {
		return refuse([]string{"This bill has no document."})
	}
	d, err := bills.DraftForDocument(e.Ctx, userID, *bill.DocumentID, bills.DraftOptions{Refresh: true, Like: bill.SlipValues()})
	if err != nil {
		return nil, err
	}
	if d.Draft == nil {
		if len(d.Extraction.Warnings) > 0 {
			return refuse(d.Extraction.Warnings)
		}
		return refuse([]string{bills.PDFErrorMessage("unreadable")})
	}
	return web.Done("reextract", web.M{"draft": d.Draft, "extraction": d.Extraction}), nil
}
