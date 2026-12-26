// Package imports answers the pages that upload, map, preview, confirm and undo
// imports of bank files.
package imports

import (
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/imports"
	"github.com/OrellBuehler/kept/server/internal/inbox"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/web"
)

const (
	pageSize      = 100
	maxBodyChars  = 100_000
	maxSeparate   = 10_000
	maxSeparateID = 64
)

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/import", App: "import", Load: startLoad,
		Actions: map[string]web.Action{"reviewInbox": reviewInbox, "upload": upload},
	})
	web.RegisterPage(web.Page{
		Route: "(app)/import/[pendingId]", App: "import/[pendingId]", Load: previewLoad,
		Actions: map[string]web.Action{"confirm": confirm, "changeAccount": changeAccount, "cancel": cancel},
	})
	web.RegisterPage(web.Page{
		Route: "(app)/import/[pendingId]/mapping", App: "import/[pendingId]/mapping", Load: mappingLoad,
		Actions: map[string]web.Action{"save": saveMapping},
	})
	web.RegisterPage(web.Page{
		Route: "(app)/accounts/[id]/imports", App: "accounts/[id]/imports", Load: historyLoad,
		Actions: map[string]web.Action{"undo": undo},
	})
	web.RegisterEndpoint(web.Endpoint{
		Route: "api/imports/[pendingId]/preview", App: "imports/[pendingId]/preview",
		Methods: map[string]web.Handler{"POST": mappingPreview},
	})
}

type accountChoice struct {
	ID              string                 `json:"id"`
	Name            string                 `json:"name"`
	Currency        string                 `json:"currency"`
	InstitutionName *string                `json:"institutionName"`
	Institution     *ledger.InstitutionRef `json:"institution"`
}

func startLoad(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	list, err := ledger.ListAccounts(e.Ctx, user.ID, "")
	if err != nil {
		return nil, err
	}
	requested := e.Query("account")
	var selected *string
	accounts := []accountChoice{}
	for _, a := range list {
		if a.Archived {
			continue
		}
		choice := accountChoice{ID: a.ID, Name: a.Name, Currency: a.Currency, Institution: a.Institution}
		if a.Institution != nil {
			choice.InstitutionName = &a.Institution.Name
		}
		accounts = append(accounts, choice)
		if a.ID == requested {
			selected = &choice.ID
		}
	}
	recent, err := imports.ListRecentImports(e.Ctx, user.ID, 10)
	if err != nil {
		return nil, err
	}
	config, err := inbox.ReadConfig(os.Getenv)
	if err != nil {
		return nil, err
	}
	watched, err := inbox.GetView(e.Ctx, user.ID, user.Username, config)
	if err != nil {
		return nil, err
	}
	return web.M{"accounts": accounts, "recentImports": recent, "inbox": watched, "selectedAccountId": selected}, nil
}

func refuse(action, field, message string, values any) (any, error) {
	return web.Refuse(action, form.Error(field, message), values)
}

func accountValue(accountID string) jsonx.Object {
	return jsonx.Object{{Key: "accountId", Value: accountID}}
}

func reviewInbox(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	entryID, sent := f.Get("entryId")
	config, err := inbox.ReadConfig(os.Getenv)
	if err != nil {
		return nil, err
	}
	if !sent || config == nil {
		return refuse("reviewInbox", "form", "This inbox file cannot be reviewed.", accountValue(""))
	}
	target, err := inbox.StartReview(e.Ctx, *config, user.ID, user.Username, entryID)
	if err != nil {
		return web.LedgerFailure("reviewInbox", err, accountValue(""))
	}
	return web.Redirect(303, target)
}

func continueTo(c imports.Continuation) (any, error) {
	if c.NeedsMapping {
		return web.Redirect(303, "/import/"+c.Meta.ID+"/mapping")
	}
	return web.Redirect(303, "/import/"+c.Meta.ID)
}

func upload(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	f, err := e.Form()
	if err != nil {
		return refuse("upload", "form", "The upload could not be read.", accountValue(""))
	}
	accountID := js.Trim(f.Value("accountId"))
	values := accountValue(accountID)
	file := f.File("file")
	if file == nil || len(file.Data) == 0 {
		return refuse("upload", "file", "Choose a file to upload.", values)
	}
	if accountID == "" {
		found, err := imports.FindUploadAccount(e.Ctx, user.ID, file)
		if err != nil {
			return web.LedgerFailure("upload", err, values)
		}
		if found.AccountID == nil {
			return web.Fail(400, jsonx.Object{
				{Key: "action", Value: "upload"}, {Key: "errors", Value: form.Error("accountId", found.Message)},
				{Key: "values", Value: values}, {Key: "needsAccount", Value: true},
			})
		}
		accountID = *found.AccountID
	}
	next, err := imports.StartUpload(e.Ctx, user.ID, accountID, file)
	if err != nil {
		return web.LedgerFailure("upload", err, values)
	}
	return continueTo(next)
}

// pageNumber is the `page` parameter, 1 when it is not a positive whole number.
func pageNumber(value string) int {
	n, err := strconv.ParseFloat(js.Trim(value), 64)
	if err != nil || n < 1 || n != math.Trunc(n) || n > 1<<53 {
		return 1
	}
	return int(n)
}

type previewData struct {
	imports.Preview
	Filter          string                   `json:"filter"`
	Page            int                      `json:"page"`
	PageSize        int                      `json:"pageSize"`
	PageCount       int                      `json:"pageCount"`
	FilteredTotal   int                      `json:"filteredTotal"`
	NeedsMapping    bool                     `json:"needsMapping"`
	CanConfirm      bool                     `json:"canConfirm"`
	MatchingAccount *imports.MatchingAccount `json:"matchingAccount"`
}

func shown(filter, status string) bool {
	switch filter {
	case "all":
		return true
	case "duplicate":
		return status == imports.StatusDuplicate || status == imports.StatusDuplicateInFile
	}
	// Released apps count payments added by hand as new, too.
	return status == filter || filter == "new" && status == imports.StatusReplacesManual
}

func previewLoad(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	preview, err := imports.BuildPreview(e.Ctx, user.ID, e.Params["pendingId"], imports.PreviewOptions{})
	if err != nil {
		return nil, web.OrNotFound(err)
	}
	filter := e.Query("filter")
	switch filter {
	case "all", "new", "replaces_mirror", "duplicate":
	default:
		filter = "all"
	}
	// Only the rows of the page are copied out of the whole file.
	var filtered []int
	for i, r := range preview.Rows {
		if shown(filter, r.Status) {
			filtered = append(filtered, i)
		}
	}
	pageCount := max(1, (len(filtered)+pageSize-1)/pageSize)
	page := min(pageNumber(e.Query("page")), pageCount)
	rows := []imports.PreviewRow{}
	for _, i := range filtered[min((page-1)*pageSize, len(filtered)):min(page*pageSize, len(filtered))] {
		rows = append(rows, preview.Rows[i])
	}
	matching, err := imports.FindMatchingAccount(e.Ctx, user.ID, preview)
	if err != nil {
		return nil, err
	}
	needsMapping := false
	for _, message := range preview.Errors {
		needsMapping = needsMapping || message == imports.MappingRequired
	}
	out := previewData{
		Preview: *preview, Filter: filter, Page: page, PageSize: pageSize, PageCount: pageCount,
		FilteredTotal: len(filtered), NeedsMapping: needsMapping, CanConfirm: len(preview.Errors) == 0,
		MatchingAccount: matching,
	}
	out.Rows = rows
	return out, nil
}

func confirm(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	// The ids of the payments added by hand that are not the matching row of the file.
	separate := f.All("separate")
	valid := len(separate) <= maxSeparate && len(f.Files("separate")) == 0
	for _, id := range separate {
		valid = valid && id != "" && js.Len(id) <= maxSeparateID
	}
	if !valid {
		return refuse("confirm", "form", "Reload the page and choose the payments again.", web.M{})
	}
	done, err := imports.ConfirmImport(e.Ctx, user.ID, e.Params["pendingId"],
		imports.ConfirmOptions{AccountID: f.Value("accountId"), Separate: separate})
	if err != nil {
		return web.LedgerFailure("confirm", err, nil)
	}
	query := []string{"imported=" + url.QueryEscape(done.ImportID)}
	for _, p := range []struct {
		name  string
		count int
	}{
		{"matched", done.ReplacedManual},
		{"linked", done.Transfers.Paired + done.Transfers.Replaced},
		{"mirrored", done.Transfers.Mirrored},
		{"needsAmount", done.Transfers.NeedsAmount},
	} {
		if p.count > 0 {
			query = append(query, p.name+"="+strconv.Itoa(p.count))
		}
	}
	bills.AutoMatchQuietly(e.Ctx, user.ID)
	return web.Redirect(303, "/accounts/"+done.AccountID+"?"+strings.Join(query, "&"))
}

func changeAccount(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	accountID := js.Trim(f.Value("accountId"))
	values := accountValue(accountID)
	if accountID == "" {
		return refuse("changeAccount", "accountId", "Choose an account.", values)
	}
	next, err := imports.ChangePendingAccount(e.Ctx, user.ID, e.Params["pendingId"], accountID)
	if err != nil {
		return web.LedgerFailure("changeAccount", err, values)
	}
	return continueTo(next)
}

func cancel(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	if err := imports.DeletePending(e.Ctx, user.ID, e.Params["pendingId"]); err != nil {
		return web.LedgerFailure("cancel", err, nil)
	}
	return web.Redirect(303, "/import")
}

type mappingData struct {
	imports.MappingContext
	OtherProfiles []imports.OtherCsvProfile `json:"otherProfiles"`
}

func mappingLoad(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	meta, err := imports.GetPendingMeta(e.Ctx, user.ID, e.Params["pendingId"])
	if err != nil {
		return nil, web.OrNotFound(err)
	}
	if imports.IsStatementFormat(meta.Format) {
		return web.Redirect(303, "/import/"+meta.ID)
	}
	mapping, err := imports.GetMappingContext(e.Ctx, user.ID, meta.ID, nil)
	if err != nil {
		return nil, web.OrNotFound(err)
	}
	others, err := imports.ListOtherCsvProfiles(e.Ctx, user.ID, meta.AccountID)
	if err != nil {
		return nil, err
	}
	return mappingData{*mapping, others}, nil
}

func saveMapping(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	meta, err := imports.GetPendingMeta(e.Ctx, user.ID, e.Params["pendingId"])
	if err != nil {
		return nil, web.OrNotFound(err)
	}
	f, err := e.Form()
	if err != nil {
		return refuse("save", "form", "The form could not be read.", jsonx.Object{{Key: "name", Value: ""}, {Key: "profile", Value: ""}})
	}
	values := f.Values("name", "profile")
	p := form.Parse(f)
	name := p.Str("name").Get()
	profile := p.Str("profile").Min(1, "Required.").Get()
	if !p.OK() {
		return web.Refuse("save", p.Errors(), values)
	}
	if !json.Valid([]byte(profile)) {
		return refuse("save", "profile", "The profile is not valid JSON.", values)
	}
	if _, err := imports.SaveCsvProfile(e.Ctx, user.ID, meta.AccountID, name, json.RawMessage(profile)); err != nil {
		return web.LedgerFailure("save", err, values)
	}
	return web.Redirect(303, "/import/"+meta.ID)
}

func historyLoad(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	history, err := imports.ListImports(e.Ctx, user.ID, e.Params["id"])
	if err != nil {
		return nil, web.OrNotFound(err)
	}
	account, err := ledger.GetAccount(e.Ctx, user.ID, e.Params["id"], "")
	if err != nil {
		return nil, web.OrNotFound(err)
	}
	ids := make([]string, len(history))
	for i, v := range history {
		ids[i] = v.ID
	}
	impacts, err := imports.GetImportImpacts(e.Ctx, user.ID, ids)
	if err != nil {
		return nil, err
	}
	return web.M{"account": account, "imports": history, "impacts": impacts}, nil
}

func undo(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	if _, err := ledger.GetAccount(e.Ctx, user.ID, e.Params["id"], ""); err != nil {
		return nil, web.OrNotFound(err)
	}
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	p := form.Parse(f)
	importID := form.ID(p, "importId")
	if !p.OK() {
		return web.Refuse("undo", p.Errors(), web.M{})
	}
	done, err := imports.UndoImport(e.Ctx, user.ID, importID, e.Params["id"])
	if err != nil {
		return web.LedgerFailure("undo", err, nil)
	}
	return web.Done("undo", web.M{"id": importID, "removedTransactions": done.RemovedTransactions, "restoredManual": done.RestoredManual}), nil
}

func mappingPreview(e *web.Event) (*web.Response, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	// The CSRF check only covers form content types, so this JSON endpoint
	// requires the content type and a same-origin Origin header itself.
	if e.Header.Get("Origin") != e.Origin {
		return nil, web.NewError(403, "Cross-origin request rejected")
	}
	kind, _, _ := strings.Cut(e.Header.Get("Content-Type"), ";")
	if !strings.EqualFold(strings.TrimRightFunc(kind, js.IsSpace), "application/json") {
		return nil, web.NewError(415, "Content-Type must be application/json")
	}
	if declared, err := strconv.ParseFloat(e.Header.Get("Content-Length"), 64); err == nil && declared > maxBodyChars {
		return nil, web.NewError(413, "Request body too large")
	}
	if js.Len(string(e.Body)) > maxBodyChars {
		return nil, web.NewError(413, "Request body too large")
	}
	if !json.Valid(e.Body) {
		return nil, web.NewError(400, "Body is not valid JSON")
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(e.Body, &body); err != nil || body == nil {
		return nil, web.NewError(400, "Expected a JSON object with a profile")
	}
	mapping, err := imports.GetMappingContext(e.Ctx, user.ID, e.Params["pendingId"], body["profile"])
	var expected *errs.Error
	if errors.As(err, &expected) {
		status := 400
		if expected.Code == errs.NotFoundCode {
			status = 404
		}
		return nil, web.NewError(status, expected.Message)
	}
	if err != nil {
		return nil, err
	}
	return web.JSON(200, mapping), nil
}
