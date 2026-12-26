package paperless

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OrellBuehler/kept/server/internal/bg"
	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/example"
	"github.com/OrellBuehler/kept/server/internal/storage"
)

// billPDF is a one-page synthetic invoice with a documented example IBAN.
func billPDF(creditor, amount string) []byte {
	lines := []string{creditor, "Invoice", "IBAN: " + example.Value("IBAN_CH_SPACED"), "Total CHF " + amount}
	content := "BT /F1 12 Tf 50 750 Td 16 TL"
	for _, l := range lines {
		content += " (" + l + ") Tj T*"
	}
	content += " ET"
	return []byte(fmt.Sprintf("%%PDF-1.4\n"+
		"1 0 obj <</Type/Catalog/Pages 2 0 R>> endobj\n"+
		"2 0 obj <</Type/Pages/Kids[3 0 R]/Count 1>> endobj\n"+
		"3 0 obj <</Type/Page/Parent 2 0 R/MediaBox[0 0 595 842]/Resources<</Font<</F1 4 0 R>>>>/Contents 5 0 R>> endobj\n"+
		"4 0 obj <</Type/Font/Subtype/Type1/BaseFont/Helvetica>> endobj\n"+
		"5 0 obj <</Length %d>> stream\n%s\nendstream endobj\n"+
		"trailer <</Root 1 0 R>>\n%%%%EOF\n", len(content), content))
}

type env struct {
	ctx  context.Context
	fake *fakePaperless
	user string
}

func newUser(t *testing.T, ctx context.Context, name string) string {
	t.Helper()
	id, err := db.Insert(ctx, "users", db.Values{"username": name, "password_hash": "x", "role": "admin"})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func setup(t *testing.T) env {
	t.Helper()
	t.Setenv("KEPT_ALLOW_INSECURE_KEY", "true")
	d, err := db.Open(db.Config{Path: ":memory:", TransactionTimeoutMs: 60_000})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	db.Use(d)
	storage.Use(storage.NewMemory())
	ResetWebhookState()
	t.Cleanup(func() {
		bg.Drain(10 * time.Second)
		d.Close()
	})
	return env{ctx, newFake(t), newUser(t, ctx, "tester")}
}

func (e env) connect(t *testing.T) *SaveConnectionResult {
	t.Helper()
	saved, err := SaveConnection(e.ctx, e.user, SaveConnectionInput{BaseURL: e.fake.URL, Token: new("test-token"), AllowPrivateNetwork: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SetBillSourceRow(e.ctx, e.user, BillSource{Kind: "tag", ID: 1, Label: "Bills"}); err != nil {
		t.Fatal(err)
	}
	return saved
}

func (e env) sync(t *testing.T) SyncResult {
	t.Helper()
	r, err := SyncConnection(e.ctx, e.user)
	if err != nil {
		t.Fatal(err)
	}
	return *r
}

func (e env) bills(t *testing.T) []bills.View {
	t.Helper()
	list, err := bills.List(e.ctx, e.user)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func (e env) linkOf(t *testing.T, id int64) *link {
	t.Helper()
	row, err := GetConnectionRow(e.ctx, e.user)
	if err != nil {
		t.Fatal(err)
	}
	l, err := findLink(e.ctx, row, id)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func check(t *testing.T, ok bool, format string, args ...any) {
	t.Helper()
	if !ok {
		t.Errorf(format, args...)
	}
}

func TestSyncImportsAndUpdates(t *testing.T) {
	e := setup(t)
	e.fake.add(1, billPDF("Example Energy Ltd", "120.50"))
	e.fake.add(2, billPDF("Example Water Ltd", "80.00")).Modified = "2026-09-02T10:00:00+00:00"
	e.fake.pageSize, e.fake.wrongHost = 1, true
	e.connect(t)

	r := e.sync(t)
	if r.Imported != 2 || r.Error != nil {
		t.Fatalf("first sync: %+v", r)
	}
	list := e.bills(t)
	check(t, len(list) == 2, "bills: %d", len(list))
	for _, b := range list {
		check(t, b.ExternalSource != nil && *b.ExternalSource == "paperless" && b.DocumentID != nil &&
			strings.HasPrefix(*b.ExternalURL, e.fake.URL+"/documents/"), "external fields: %+v", b)
	}
	listing := e.fake.to("/api/documents/")[0]
	check(t, listing.Accept == "application/json; version=9" && listing.Authorization == "Token test-token", "headers: %+v", listing)
	check(t, listing.RawQuery == "tags__id__all=1&ordering=modified&page_size=100&fields=id%2Cmodified%2Cmime_type%2Coriginal_file_name%2Carchived_file_name", "query: %s", listing.RawQuery)
	downloads := e.fake.to("/download/")
	check(t, len(downloads) == 2 && downloads[0].Accept == "*/*" && downloads[0].RawQuery == "original=true", "downloads: %+v", downloads)

	e.fake.forget()
	r = e.sync(t)
	check(t, r.Imported == 0 && r.Unchanged == r.Listed, "second sync: %+v", r)
	check(t, len(e.fake.to("/download/")) == 0, "an unchanged document was downloaded again")
	after := e.fake.to("/api/documents/")[0].Query.Get("modified__gt")
	check(t, after == "2026-09-02T09:55:00.000Z", "watermark: %q", after)

	// A changed file replaces the stored one; the bill stays.
	before := e.bills(t)
	d := e.fake.docs[2]
	d.Modified, d.Original = "2026-09-03T10:00:00+00:00", billPDF("Example Water Ltd", "81.00")
	r = e.sync(t)
	check(t, r.Updated == 1, "changed file: %+v", r)
	after2 := e.bills(t)
	check(t, len(after2) == len(before), "bill count changed")
}

func TestDeletedAndNoLongerABill(t *testing.T) {
	e := setup(t)
	e.fake.add(1, billPDF("Example Energy Ltd", "120.50"))
	e.fake.add(2, billPDF("Example Water Ltd", "80.00"))
	e.fake.add(3, billPDF("Example Phone Ltd", "60.00"))
	e.connect(t)
	if r := e.sync(t); r.Imported != 3 {
		t.Fatalf("%+v", r)
	}
	deleted := *e.linkOf(t, 1).BillID
	if err := bills.Delete(e.ctx, e.user, deleted); err != nil {
		t.Fatal(err)
	}
	e.fake.docs[1].Modified = "2026-09-05T10:00:00+00:00"
	r := e.sync(t)
	check(t, r.Imported == 0 && len(e.bills(t)) == 2, "the deleted bill came back: %+v", r)

	// A payment on bill 3 keeps it; bill 2 has none and goes with its tag.
	paid := *e.linkOf(t, 3).BillID
	account, err := db.Insert(e.ctx, "accounts", db.Values{"user_id": e.user, "name": "Everyday", "type": "checking", "currency": "CHF"})
	if err != nil {
		t.Fatal(err)
	}
	payment, err := db.Insert(e.ctx, "transactions", db.Values{"user_id": e.user, "account_id": account, "source": "import",
		"external_id": "p1", "booking_date": "2026-09-06", "amount": -6000, "currency": "CHF"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bills.Allocate(e.ctx, e.user, paid, payment, 6000, "user"); err != nil {
		t.Fatal(err)
	}
	e.fake.docs[2].Tags, e.fake.docs[3].Tags = nil, nil
	r = e.sync(t)
	check(t, r.Removed == 1 && r.Flagged == 1, "reconcile: %+v", r)
	left := e.bills(t)
	check(t, len(left) == 1 && left[0].Notes != nil && strings.HasPrefix(*left[0].Notes, NoLongerABill), "left: %+v", left)
	r = e.sync(t)
	check(t, r.Flagged == 0 && r.Removed == 0, "flagged twice: %+v", r)

	// Disconnecting and connecting again neither duplicates nor revives.
	delete(e.fake.docs, 3)
	e.fake.docs[2].Tags = []int64{1}
	if err := DeleteConnection(e.ctx, e.user); err != nil {
		t.Fatal(err)
	}
	e.connect(t)
	r = e.sync(t)
	check(t, r.Imported == 0 && len(e.bills(t)) == 1, "reconnect: %+v", r)
}

func TestNewServerStartsOver(t *testing.T) {
	e := setup(t)
	e.fake.add(1, billPDF("Example Energy Ltd", "120.50"))
	e.connect(t)
	e.sync(t)
	row, _ := GetConnectionRow(e.ctx, e.user)
	key := *row.InstanceKey
	check(t, key == InstanceKey(e.fake.URL), "first key %s", key)
	save := SaveConnectionInput{BaseURL: e.fake.URL, AllowPrivateNetwork: true, DifferentInstance: true}
	if _, err := SaveConnection(e.ctx, e.user, save); err != nil {
		t.Fatal(err)
	}
	row, _ = GetConnectionRow(e.ctx, e.user)
	check(t, *row.InstanceKey != key && len(*row.InstanceKey) == 12 && row.LastSyncModified == nil, "not reset: %+v", row)
	r := e.sync(t)
	check(t, r.Imported == 1 && len(e.bills(t)) == 2, "after the reset: %+v", r)
}

func TestAddressChangeIsVerified(t *testing.T) {
	e := setup(t)
	e.fake.add(1, billPDF("Example Energy Ltd", "120.50"))
	e.connect(t)
	e.sync(t)
	other := newFake(t)
	move := SaveConnectionInput{BaseURL: other.URL, Token: new("test-token"), AllowPrivateNetwork: true}
	_, err := SaveConnectionVerified(e.ctx, e.user, move)
	check(t, err != nil && err.Error() == differentServerHint, "empty server: %v", err)
	other.token = "else"
	_, err = SaveConnectionVerified(e.ctx, e.user, move)
	check(t, err != nil && err.Error() == "Kept could not check the new address: Paperless rejected the access token.", "bad token: %v", err)
	other.token = "test-token"
	other.add(1, e.fake.docs[1].Original)
	if _, err = SaveConnectionVerified(e.ctx, e.user, move); err != nil {
		t.Fatal(err)
	}
	b := e.bills(t)[0]
	check(t, *b.ExternalURL == other.URL+"/documents/1/details", "bill url %s", *b.ExternalURL)
}

func TestPushWritesMappedFields(t *testing.T) {
	e := setup(t)
	e.fake.add(1, billPDF("Example Energy Ltd", "120.50"))
	e.connect(t)
	if _, err := SetFieldMapping(e.ctx, e.user, FieldMapping{Amount: new(int64(10)), Status: new(int64(9))}); err != nil {
		t.Fatal(err)
	}
	e.sync(t)
	edits := e.fake.to("bulk_edit")
	want := `{"documents":[1],"method":"modify_custom_fields","parameters":{"add_custom_fields":{"9":"open","10":"CHF120.50"},"remove_custom_fields":[]}}`
	check(t, len(edits) == 1 && edits[0].Body == want, "edits: %+v", edits)
	bill := e.bills(t)[0].ID
	r, err := PushBill(e.ctx, e.user, bill)
	check(t, err == nil && r.Status == "unchanged", "%+v %v", r, err)
	// Our own write does not import the document again.
	e.fake.forget()
	s := e.sync(t)
	check(t, s.Updated == 0 && len(e.fake.to("/download/")) == 0, "%+v", s)

	// Paying the bill pushes the new status through the listener.
	stop := Start()
	defer stop()
	check(t, fmt.Sprintf("%p", Start()) == fmt.Sprintf("%p", stop), "started twice")
	if _, err := bills.SetCancelled(e.ctx, e.user, bill, true); err != nil {
		t.Fatal(err)
	}
	bg.Drain(10 * time.Second)
	check(t, e.fake.docs[1].Fields["9"] == "cancelled", "fields: %v", e.fake.docs[1].Fields)

	// A read-only document is remembered, not asked about again.
	e.fake.docs[1].ReadOnly = true
	if _, err := bills.SetCancelled(e.ctx, e.user, bill, false); err != nil {
		t.Fatal(err)
	}
	bg.Drain(10 * time.Second)
	e.fake.forget()
	r, err = PushBill(e.ctx, e.user, bill)
	check(t, err == nil && r.Reason != nil && *r.Reason == "read_only" && len(e.fake.to("/")) == 0, "%+v %v", r, err)

	// Failures are recorded by code.
	e.fake.docs[1].ReadOnly = false
	e.fake.token = "changed"
	if _, err := SetFieldMapping(e.ctx, e.user, FieldMapping{Amount: new(int64(11))}); err != nil {
		t.Fatal(err)
	}
	check(t, PushBillSafely(e.ctx, e.user, bill) == nil, "a failed push")
	row, _ := GetConnectionRow(e.ctx, e.user)
	check(t, row.LastError != nil && *row.LastError == "push_unauthorized", "last error %v", row.LastError)
}

func TestFailuresAndRetries(t *testing.T) {
	e := setup(t)
	for i := range int64(5) {
		e.fake.add(i+1, billPDF("Example Energy Ltd", fmt.Sprintf("%d.00", i+10)))
	}
	e.fake.failures[1] = 503
	e.fake.failures[2] = 403
	e.connect(t)
	r := e.sync(t)
	check(t, r.Imported == 3 && r.Pending == 1 && r.Failed == 1 && r.Error == nil, "%+v", r)
	row, _ := GetConnectionRow(e.ctx, e.user)
	check(t, row.LastSyncModified == nil, "the watermark passed a pending document")
	check(t, *e.linkOf(t, 2).Error == "Paperless did not allow reading this document.", "reason")
	for range maxDocumentAttempts - 2 {
		check(t, e.sync(t).Pending == 1, "still pending")
	}
	r = e.sync(t)
	check(t, r.Pending == 0 && r.Failed == 1, "gave up: %+v", r)
	check(t, *e.linkOf(t, 1).Error == gaveUpMessage, "reason")
	row, _ = GetConnectionRow(e.ctx, e.user)
	check(t, row.LastSyncModified != nil, "the watermark did not move")

	e.fake.token = "changed"
	r = e.sync(t)
	row, _ = GetConnectionRow(e.ctx, e.user)
	check(t, r.Error != nil && *r.Error == "unauthorized" && *row.LastError == "unauthorized", "%+v", r)
	e.fake.Close()
	check(t, *e.sync(t).Error == "network", "closed server")
}

func TestSavedViewsAndLookups(t *testing.T) {
	e := setup(t)
	e.fake.add(1, billPDF("Example Energy Ltd", "120.50"))
	e.fake.views[5] = `[{"rule_type":6,"value":"1"}]`
	e.fake.views[6] = `[{"rule_type":20,"value":"x"}]`
	e.fake.accepted = []string{"10"}
	e.connect(t)

	tags, err := ListTags(e.ctx, e.user)
	check(t, err == nil && len(tags) == 1 && *tags[0].DocumentCount == 2, "%+v %v", tags, err)
	accepts := e.fake.to("/api/tags/")
	check(t, len(accepts) == 2 && accepts[1].Accept == "application/json; version=10" && accepts[1].RawQuery == "ordering=name&page_size=100", "%+v", accepts)
	row, _ := GetConnectionRow(e.ctx, e.user)
	check(t, *row.ApiVersion == 10 && *row.ServerVersion == "2.20.3", "server info")
	fields, err := ListCustomFields(e.ctx, e.user)
	check(t, err == nil && len(fields) == 2 && len(fields[0].Options) == 0 && fields[1].Options[0].Label == "Open", "%+v %v", fields, err)
	views, err := ListSavedViews(e.ctx, e.user)
	check(t, err == nil && len(views) == 2, "%+v %v", views, err)
	source, err := ResolveSource(e.ctx, e.user, "saved_view", 6)
	check(t, err == nil && !source.Translation.OK, "%+v %v", source, err)
	_, err = ResolveSource(e.ctx, e.user, "saved_view", 99)
	check(t, hasCode(err, "not_found"), "%v", err)
	result, err := TestConnection(e.ctx, e.user)
	check(t, err == nil && result.APIVersion == 10 && *result.MaxAPIVersion == 10 && len(result.Warnings) == 0, "%+v %v", result, err)

	for id, code := range map[int64]string{6: "source_unsupported", 99: "source_missing", 5: ""} {
		if _, err := SetBillSourceRow(e.ctx, e.user, BillSource{Kind: "saved_view", ID: id, Label: "View"}); err != nil {
			t.Fatal(err)
		}
		r := e.sync(t)
		if code == "" {
			check(t, r.Error == nil && r.Imported == 1, "view: %+v", r)
		} else {
			check(t, r.Error != nil && *r.Error == code, "view %d: %+v", id, r)
		}
	}
}

func TestShapeErrors(t *testing.T) {
	s := &shape{}
	readPage(s, value{v: map[string]any{"results": []any{map[string]any{"id": "x"}}}, present: true}, readID)
	check(t, s.bad && s.at == "results.0.id", "%+v", s)
}

func TestWebhook(t *testing.T) {
	e := setup(t)
	e.fake.add(5, billPDF("Example Energy Ltd", "120.50"))
	saved := e.connect(t)
	token, secret := saved.Connection.WebhookToken, *saved.WebhookSecret
	post := func(token, secret, body string) WebhookOutcome {
		out, err := HandleWebhook(e.ctx, token, secret, []byte(body))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	check(t, post("nope", secret, `{"document_id":5}`).Status == 404, "unknown token")
	check(t, post(token, "wrong", `{"document_id":5}`).Status == 401, "wrong secret")
	for _, body := range []string{"", "x", `{}`, `{"document_id":0}`, `{"document_id":"5a"}`, `{"document_id":1.5}`} {
		check(t, post(token, secret, body).Status == 400, "body %q", body)
	}
	for range 2 {
		out := post(token, secret, `{"document_id":" 5 "}`)
		check(t, out.Status == 202, "%+v", out)
		<-out.Done
	}
	check(t, len(e.bills(t)) == 1, "one bill")
	for range failedPerMinute {
		post(token, "wrong", "")
	}
	check(t, post(token, secret, `{"document_id":5}`).Status == 429, "rate limit")
}

func TestUploadReport(t *testing.T) {
	e := setup(t)
	e.connect(t)
	delays := PollDelays
	PollDelays = []time.Duration{0}
	t.Cleanup(func() { PollDelays = delays })
	in := ReportUploadInput{Bytes: []byte("%PDF-report"), FileName: "kept-bills-2026-09-01.pdf", Title: "Bills", Created: "2026-09-01", Kind: "bills"}

	e.fake.taskSteps = []string{"pending"}
	r, err := UploadReport(e.ctx, e.user, in)
	check(t, err == nil && r.Status == "pending", "%+v %v", r, err)
	e.fake.taskSteps = []string{"success"}
	n, err := ResolvePendingUploads(e.ctx, e.user)
	check(t, err == nil && n == 1, "%d %v", n, err)
	r, err = UploadReport(e.ctx, e.user, in)
	check(t, err == nil && r.AlreadyUploaded && *r.PaperlessDocumentID == 900, "%+v %v", r, err)
	check(t, len(e.fake.uploads) == 1, "uploaded %d times", len(e.fake.uploads))
	u := e.fake.uploads[0]
	check(t, u["title"] == "Bills" && u["created"] == "2026-09-01" && u["file"] == in.FileName && u["type"] == "application/pdf" && u["size"] == "11", "%v", u)

	in.Bytes = []byte("%PDF-other")
	e.fake.uploadState = 403
	_, err = UploadReport(e.ctx, e.user, in)
	check(t, hasCode(err, "forbidden"), "%v", err)
	e.fake.uploadState, e.fake.taskSteps = 0, []string{"duplicate"}
	r, err = UploadReport(e.ctx, e.user, in)
	check(t, err == nil && r.Status == "success" && *r.PaperlessDocumentID == 7, "%+v %v", r, err)
	list, err := ListUploads(e.ctx, e.user)
	check(t, err == nil && len(list) == 2, "%+v %v", list, err)
}

func TestSyncRunsOneAtATime(t *testing.T) {
	e := setup(t)
	e.connect(t)
	gate := make(chan struct{})
	e.fake.gate = gate
	first, second := make(chan struct{}), make(chan struct{})
	go func() { defer close(first); _, _ = SyncConnection(e.ctx, e.user) }()
	for !IsSyncing(e.user) || len(e.fake.to("/")) == 0 {
		time.Sleep(time.Millisecond)
	}
	// The pass skips a connection that is already syncing.
	if err := RunCatchUp(e.ctx, 0); err != nil {
		t.Fatal(err)
	}
	go func() { defer close(second); _, _ = SyncConnection(e.ctx, e.user) }()
	time.Sleep(20 * time.Millisecond)
	check(t, len(e.fake.to("/")) == 1, "a second run started: %d requests", len(e.fake.to("/")))
	close(gate)
	<-first
	<-second
	check(t, !IsSyncing(e.user), "still syncing")
}

func TestSavingTwiceAtOnce(t *testing.T) {
	e := setup(t)
	errc := make(chan error)
	for range 2 {
		go func() {
			_, err := SaveConnection(e.ctx, e.user, SaveConnectionInput{BaseURL: e.fake.URL, Token: new("test-token"), AllowPrivateNetwork: true})
			errc <- err
		}()
	}
	for range 2 {
		if err := <-errc; err != nil && !errs.Is(err, errs.Conflict) {
			t.Error(err)
		}
	}
}

func TestCatchUp(t *testing.T) {
	e := setup(t)
	e.fake.add(1, billPDF("Example Energy Ltd", "120.50"))
	e.connect(t)
	broken := newUser(t, e.ctx, "other")
	if _, err := SaveConnection(e.ctx, broken, SaveConnectionInput{BaseURL: "http://127.0.0.1:1", Token: new("t"), AllowPrivateNetwork: true}); err != nil {
		t.Fatal(err)
	}
	if err := RunCatchUp(e.ctx, 0); err != nil {
		t.Fatal(err)
	}
	check(t, len(e.bills(t)) == 1, "imported")
}

func TestClassifyFetchError(t *testing.T) {
	for _, c := range []struct {
		err     error
		message string
	}{
		{&tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}, messages["tls"]},
		{errors.New("connect: connection refused"), "Paperless could not be reached (the connection failed)."},
		{fmt.Errorf("get: %w", context.DeadlineExceeded), "Paperless could not be reached (the request timed out)."},
	} {
		check(t, ClassifyFetchError(c.err).Message == c.message, "%v: %s", c.err, ClassifyFetchError(c.err).Message)
	}
	check(t, slices.Contains([]string{"Updating Paperless failed: " + messages["network"]}, MessageForCode("push_network")), "push code")
}

func TestStart(t *testing.T) {
	stop := Start()
	again := Start()
	again()
	stop()
}
