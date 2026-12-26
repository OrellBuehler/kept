// Package paperless registers the Paperless settings page and the webhook that
// Paperless calls.
package paperless

import (
	"context"
	"slices"
	"sync"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/paperless"
	"github.com/OrellBuehler/kept/server/internal/reports"
	"github.com/OrellBuehler/kept/server/internal/safenet"
	"github.com/OrellBuehler/kept/server/internal/web"
)

const privateHostsNote = "Private, LAN and localhost addresses are allowed on purpose: Kept and Paperless are self-hosted, and every user of this Kept instance is trusted by whoever runs it."

// lookups are the lists to choose from. A list that could not be loaded is null
// and has a message, e.g. for a token without permission: ids are entered by hand.
type lookups struct {
	Tags         *[]paperless.TagOption         `json:"tags"`
	SavedViews   *[]paperless.SavedViewOption   `json:"savedViews"`
	CustomFields *[]paperless.CustomFieldOption `json:"customFields"`
	Errors       struct {
		Tags         *string `json:"tags"`
		SavedViews   *string `json:"savedViews"`
		CustomFields *string `json:"customFields"`
	} `json:"errors"`
}

func attempt[T any](fn func() ([]T, error), out **[]T, problem **string) {
	v, err := fn()
	if err != nil {
		*problem = new(paperless.DescribeError(err))
		return
	}
	*out = &v
}

func loadLookups(ctx context.Context, userID string) *lookups {
	out := &lookups{}
	var wg sync.WaitGroup
	wg.Go(func() {
		attempt(func() ([]paperless.TagOption, error) { return paperless.ListTags(ctx, userID) }, &out.Tags, &out.Errors.Tags)
	})
	wg.Go(func() {
		attempt(func() ([]paperless.SavedViewOption, error) { return paperless.ListSavedViews(ctx, userID) }, &out.SavedViews, &out.Errors.SavedViews)
	})
	wg.Go(func() {
		attempt(func() ([]paperless.CustomFieldOption, error) { return paperless.ListCustomFields(ctx, userID) }, &out.CustomFields, &out.Errors.CustomFields)
	})
	wg.Wait()
	return out
}

type recentDocument struct {
	ID           string  `json:"id"`
	PaperlessID  int64   `json:"paperlessId"`
	Status       string  `json:"status"`
	Error        *string `json:"error"`
	BillID       *string `json:"billId"`
	UpdatedAt    int64   `json:"updatedAt"`
	PaperlessURL string  `json:"paperlessUrl"`
}

// pageConnection is the connection without the token of the webhook address,
// which the page only gets as part of that address.
type pageConnection struct {
	paperless.ConnectionView
	WebhookToken *string `json:"webhookToken,omitempty"`
}

type accountOption struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Archived bool   `json:"archived"`
}

func tagName(c *paperless.ConnectionView) (*string, error) {
	var source *paperless.BillSource
	if c.BillSource == nil {
		return nil, nil
	}
	if err := c.BillSource.Into(&source); err != nil || source == nil || source.Kind != "tag" {
		return nil, err
	}
	return &source.Label, nil
}

func load(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	view, err := paperless.GetConnection(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	uploads, err := paperless.ListUploads(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	out := web.M{
		"connection": nil, "minVersion": paperless.MinPaperlessVersion, "billStatuses": bills.StatusNames,
		"notes": web.M{"privateHosts": privateHostsNote}, "webhookUrl": nil, "recipe": nil, "lastSync": nil,
		"recentDocuments": []recentDocument{}, "uploads": uploads, "accounts": []accountOption{}, "lookups": nil,
	}
	if view == nil {
		return out, nil
	}
	connection := pageConnection{ConnectionView: *view}
	rows, err := db.All[model.PaperlessDocument](e.Ctx, "SELECT "+db.Cols[model.PaperlessDocument]("")+" FROM paperless_documents WHERE user_id = ? ORDER BY updated_at DESC, id LIMIT 20", user.ID)
	if err != nil {
		return nil, err
	}
	recent := make([]recentDocument, len(rows))
	for i, d := range rows {
		recent[i] = recentDocument{d.ID, d.PaperlessID, d.Status, d.Error, d.BillID, d.UpdatedAt.Ms(),
			connection.BaseURL + "/documents/" + jsonx.MarshalString(d.PaperlessID) + "/details"}
	}
	tag, err := tagName(view)
	if err != nil {
		return nil, err
	}
	accounts, err := ledger.ListAccounts(e.Ctx, user.ID, "")
	if err != nil {
		return nil, err
	}
	options := make([]accountOption, len(accounts))
	for i, a := range accounts {
		options[i] = accountOption{a.ID, a.Name, a.Archived}
	}
	var message *string
	if connection.LastError != nil && *connection.LastError != "" {
		message = new(paperless.MessageForCode(*connection.LastError))
	}
	out["connection"] = connection
	out["webhookUrl"] = paperless.WebhookURL(e.Origin, view.WebhookToken)
	out["recipe"] = paperless.WorkflowRecipe(paperless.RecipeInput{Origin: e.Origin, WebhookToken: view.WebhookToken, TagName: tag})
	out["lastSync"] = web.M{"at": connection.LastSyncAt, "error": connection.LastError, "message": message}
	out["recentDocuments"] = recent
	out["accounts"] = options
	out["lookups"] = loadLookups(e.Ctx, user.ID)
	return out, nil
}

func refused(action string, field, message string, values any) (any, error) {
	return web.Refuse(action, form.Error(field, message), values)
}

// failure answers the expected failures of an action: validation, missing rows,
// Paperless problems.
func failure(action string, err error, values any) (any, error) {
	if values == nil {
		values = web.M{}
	}
	if _, ok := err.(*paperless.Error); ok {
		return refused(action, "form", err.Error(), values)
	}
	return web.LedgerFailure(action, err, values)
}

func done(action string, more web.M) (any, error) { return web.Done(action, more), nil }

// invalid is the 400 answer to a form with problems; values is left out when nil.
func invalid(action string, p *form.Parser, values any) (any, error) {
	return web.Refuse(action, p.Errors(), values)
}

// submitted is the signed-in user and the form of an action.
func submitted(e *web.Event) (*auth.SessionUser, *form.Form, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, nil, err
	}
	f, err := e.Form()
	return user, f, err
}

func secretRecipe(e *web.Event, userID, secret string) (*paperless.WorkflowRecipeView, error) {
	view, err := paperless.GetConnection(e.Ctx, userID)
	if err != nil || view == nil {
		return nil, err
	}
	tag, err := tagName(view)
	if err != nil {
		return nil, err
	}
	return paperless.WorkflowRecipe(paperless.RecipeInput{Origin: e.Origin, WebhookToken: view.WebhookToken, TagName: tag, Secret: &secret}), nil
}

func save(e *web.Event) (any, error) {
	user, f, err := submitted(e)
	if err != nil {
		return nil, err
	}
	values := f.Values("baseUrl")
	p := form.Parse(f)
	in := paperless.ParseSaveForm(p)
	if !p.OK() {
		return invalid("save", p, values)
	}
	saved, err := paperless.SaveConnectionVerified(e.Ctx, user.ID, paperless.SaveConnectionInput{
		BaseURL: in.BaseURL, Token: in.Token, AllowInsecureTLS: in.AllowInsecureTLS,
		DifferentInstance: in.DifferentInstance, AllowPrivateNetwork: safenet.PrivateNetworkAllowed(user.Role),
	})
	if err != nil {
		return failure("save", err, values)
	}
	// The connection is saved either way; the test only tells the user at once whether it works.
	test := web.M{}
	if result, err := paperless.TestConnection(e.Ctx, user.ID); err != nil {
		test["error"] = paperless.DescribeError(err)
	} else {
		test["result"] = result
	}
	var recipe *paperless.WorkflowRecipeView
	if saved.WebhookSecret != nil {
		if recipe, err = secretRecipe(e, user.ID, *saved.WebhookSecret); err != nil {
			return failure("save", err, values)
		}
	}
	return done("save", web.M{"webhookSecret": saved.WebhookSecret, "recipe": recipe, "test": test})
}

func testConnection(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	result, err := paperless.TestConnection(e.Ctx, user.ID)
	if err != nil {
		return failure("test", err, nil)
	}
	return done("test", web.M{"result": result})
}

func setSource(e *web.Event) (any, error) {
	user, f, err := submitted(e)
	if err != nil {
		return nil, err
	}
	values := f.Values("kind", "id")
	p := form.Parse(f)
	in := paperless.ParseSourceForm(p)
	if !p.OK() {
		return invalid("setSource", p, values)
	}
	source, err := paperless.ResolveSource(e.Ctx, user.ID, in.Kind, in.ID)
	if err == nil && source.Translation != nil && !source.Translation.OK {
		return refused("setSource", "id", *source.Translation.Message, values)
	}
	if err == nil {
		_, err = paperless.SetBillSourceRow(e.Ctx, user.ID, paperless.BillSource{Kind: in.Kind, ID: in.ID, Label: source.Label})
	}
	if pe, ok := err.(*paperless.Error); ok && pe.Code == "not_found" {
		return refused("setSource", "id", "Paperless does not know this tag or saved view.", values)
	}
	if err != nil {
		return failure("setSource", err, values)
	}
	return done("setSource", nil)
}

func setMapping(e *web.Event) (any, error) {
	user, f, err := submitted(e)
	if err != nil {
		return nil, err
	}
	fields := []string{"amount", "dueDate", "reference", "status"}
	for _, s := range bills.StatusNames {
		fields = append(fields, "statusValue_"+s)
	}
	values := f.Values(fields...)
	p := form.Parse(f)
	mapping := paperless.ParseMappingForm(p)
	if !p.OK() {
		return invalid("setMapping", p, values)
	}
	if _, err := paperless.SetFieldMapping(e.Ctx, user.ID, mapping); err != nil {
		return failure("setMapping", err, values)
	}
	return done("setMapping", nil)
}

func rotateSecret(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	secret, err := paperless.RotateWebhookSecret(e.Ctx, user.ID)
	if err != nil {
		return failure("rotateSecret", err, nil)
	}
	recipe, err := secretRecipe(e, user.ID, secret)
	if err != nil {
		return failure("rotateSecret", err, nil)
	}
	return done("rotateSecret", web.M{"webhookSecret": secret, "recipe": recipe})
}

func syncNow(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	result, err := paperless.SyncConnection(e.Ctx, user.ID)
	if err != nil {
		return failure("syncNow", err, nil)
	}
	if result.Error != nil {
		return web.Fail(400, jsonx.Object{
			{Key: "action", Value: "syncNow"},
			{Key: "errors", Value: form.Error("form", paperless.MessageForCode(*result.Error))},
			{Key: "result", Value: result},
		})
	}
	return done("syncNow", web.M{"result": result})
}

func disconnect(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	if err := paperless.DeleteConnection(e.Ctx, user.ID); err != nil {
		return failure("disconnect", err, nil)
	}
	return done("disconnect", nil)
}

func uploadReport(e *web.Event) (any, error) {
	user, f, err := submitted(e)
	if err != nil {
		return nil, err
	}
	values := f.Values("kind", "account", "from", "to")
	connection, err := paperless.GetConnection(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	if connection == nil {
		return refused("uploadReport", "form", "Connect Paperless first.", values)
	}
	p := form.Parse(f)
	kind, _ := p.Raw("kind")
	name, _ := kind.(string)
	if !slices.Contains(reports.Kinds, name) {
		p.Fail("kind", form.InvalidOption(reports.Kinds))
	}
	params := reports.Params{
		Account: p.Maybe("account").Trim().Ptr(),
		From:    p.Maybe("from").Trim().Ptr(),
		To:      p.Maybe("to").Trim().Ptr(),
	}
	if !p.OK() {
		return invalid("uploadReport", p, values)
	}
	today := bills.TodayLocal(db.Now())
	built, err := reports.BuildReport(e.Ctx, user.ID, name, params, today)
	if err != nil {
		return failure("uploadReport", err, values)
	}
	upload, err := paperless.UploadReport(e.Ctx, user.ID, paperless.ReportUploadInput{
		Bytes: built.Bytes, FileName: built.FileName, Title: built.Title, Created: today, Kind: name,
	})
	if err != nil {
		return failure("uploadReport", err, values)
	}
	return done("uploadReport", web.M{
		"alreadyUploaded": upload.AlreadyUploaded,
		"upload":          web.M{"id": upload.ID, "status": upload.Status, "paperlessDocumentId": upload.PaperlessDocumentID},
	})
}

func toggle(e *web.Event) (any, error) {
	user, f, err := submitted(e)
	if err != nil {
		return nil, err
	}
	p := form.Parse(f)
	enabled := paperless.ParseToggleForm(p)
	if !p.OK() {
		return invalid("toggle", p, f.Values("enabled"))
	}
	if _, err := paperless.SetEnabled(e.Ctx, user.ID, enabled); err != nil {
		return failure("toggle", err, nil)
	}
	return done("toggle", nil)
}

// webhook is a public path (no session): the URL token selects the connection and
// the X-Kept-Secret header authenticates the call. It answers 202 at once; the
// document is synced in the background.
func webhook(e *web.Event) (*web.Response, error) {
	out, err := paperless.HandleWebhook(e.Ctx, e.Params["token"], e.Header.Get(paperless.SecretHeader), e.Body)
	if err != nil {
		return nil, err
	}
	return web.NewResponse(out.Status, "", nil), nil
}

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/settings/paperless",
		Load:  load,
		Actions: map[string]web.Action{
			"save": save, "test": testConnection, "setSource": setSource, "setMapping": setMapping,
			"rotateSecret": rotateSecret, "syncNow": syncNow, "disconnect": disconnect,
			"uploadReport": uploadReport, "toggle": toggle,
		},
	})
	web.RegisterEndpoint(web.Endpoint{
		Route:   "api/public/paperless/[token]",
		Methods: map[string]web.Handler{"POST": webhook},
	})
}
