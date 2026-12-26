package bills

import (
	"context"
	"errors"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/pdfread"
	"github.com/OrellBuehler/kept/server/internal/web"
)

type accountOption struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
}

// accountOptions lists the open accounts bills can be paid from, and keep.
func accountOptions(ctx context.Context, userID string, keep *string) ([]accountOption, error) {
	accounts, err := ledger.ListAccounts(ctx, userID, "")
	out := []accountOption{}
	for _, a := range accounts {
		spending := a.Type != "property" && !slices.Contains(ledger.LoanAccountTypes, a.Type)
		if keep != nil && a.ID == *keep || !a.Archived && spending {
			out = append(out, accountOption{a.ID, a.Name, a.Currency})
		}
	}
	return out, err
}

func init() {
	web.RegisterPage(web.Page{
		Route:   "(app)/bills/new",
		App:     "bills/new",
		Load:    newBill,
		Actions: map[string]web.Action{"upload": upload, "create": create},
	})
}

func newBill(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	accounts, err := accountOptions(e.Ctx, user.ID, nil)
	if err != nil {
		return nil, err
	}
	documentID := e.Query("document")
	if documentID == "" {
		return web.M{"accounts": accounts, "draft": nil, "documentId": nil, "extraction": nil, "slips": []bills.SlipOption{}}, nil
	}
	if _, err := bills.GetDocumentMeta(e.Ctx, user.ID, documentID); err != nil {
		return nil, web.OrNotFound(err)
	}
	d, err := bills.DraftForDocument(e.Ctx, user.ID, documentID, bills.DraftOptions{Slip: bills.ParseSlipQuery(e.Query("slip"))})
	if err != nil {
		return nil, err
	}
	return web.M{"accounts": accounts, "draft": d.Draft, "documentId": documentID, "extraction": d.Extraction, "slips": d.Slips}, nil
}

func upload(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	file, problem := bills.ReadUpload(f)
	if problem != "" {
		return bills.UploadFailure("upload", problem)
	}
	extraction, err := pdfread.ExtractBillFromPDF(e.Ctx, file.Data, pdfread.ExtractOptions{})
	if err != nil {
		var unreadable *pdfread.Error
		if !errors.As(err, &unreadable) {
			return nil, err
		}
		return bills.UploadFailure("upload", bills.PDFErrorMessage(unreadable.Code))
	}
	if _, err := bills.SweepUnreferencedDocuments(e.Ctx, user.ID); err != nil {
		return nil, err
	}
	document, err := bills.StoreDocument(e.Ctx, user.ID, file.Data, file.Name, file.Type)
	if err != nil {
		return web.LedgerFailure("upload", err, nil)
	}
	bills.CacheExtraction(user.ID, document.ID, *extraction)
	return web.Redirect(303, "/bills/new?document="+js.EncodeURIComponent(document.ID))
}

func create(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	values := f.Values(append(slices.Clone(bills.FormFields), "documentId")...)
	p, doc := form.Parse(f), form.Parse(f)
	in := bills.ParseBill(p)
	documentID := bills.ParseDocumentID(doc)
	if !p.OK() || !doc.OK() {
		return web.Refuse("create", append(doc.Errors(), p.Errors()...), values)
	}
	options := bills.CreateOptions{DocumentID: documentID}
	if documentID != nil {
		d, err := bills.DraftForDocument(e.Ctx, user.ID, *documentID, bills.DraftOptions{Like: in.SlipValues()})
		if err != nil {
			return web.LedgerFailure("create", err, values)
		}
		options.Extraction = &d.Extraction
	}
	bill, err := bills.Create(e.Ctx, user.ID, in, options)
	if err != nil {
		return web.LedgerFailure("create", err, values)
	}
	bills.AutoMatchQuietly(e.Ctx, user.ID)
	return web.Redirect(303, "/bills/"+bill.ID)
}
