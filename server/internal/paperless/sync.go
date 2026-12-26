package paperless

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/pdfread"
)

const (
	externalSource  = "paperless"
	ReviewNote      = "Imported from Paperless — please check."
	NoLongerABill   = "The Paperless document is no longer marked as a bill — please check."
	watermarkMargin = 5 * time.Minute
	// A document Paperless cannot serve is retried this many times, or for this
	// long, before it is marked failed.
	maxDocumentAttempts = 5
	maxDocumentRetry    = 24 * time.Hour
	// This many downloads in a row failing to connect, without any success in
	// between, mean the connection is down.
	networkStreakLimit = 3
	pageSize           = "100"
	documentFields     = "id,modified,mime_type,original_file_name,archived_file_name"
	gaveUpMessage      = "Paperless repeatedly failed to serve this document; it is retried when the document changes."
)

type document struct {
	id               int64
	modified         string
	mimeType         *string
	originalFileName *string
	archivedFileName *string
}

func readDocument(s *shape, v value) document {
	get := s.object(v)
	d := document{}
	if s.bad {
		return d
	}
	d.id = s.int(get("id"))
	d.modified = s.string(get("modified"))
	d.mimeType = s.nullishString(get("mime_type"))
	d.originalFileName = s.nullishString(get("original_file_name"))
	d.archivedFileName = s.nullishString(get("archived_file_name"))
	return d
}

// SyncResult counts what a sync did.
type SyncResult struct {
	Listed    int `json:"listed"`
	Imported  int `json:"imported"`
	Updated   int `json:"updated"`
	Unchanged int `json:"unchanged"`
	Skipped   int `json:"skipped"`
	Failed    int `json:"failed"`
	// Pending: documents Paperless could not serve right now; retried on the next run.
	Pending int `json:"pending"`
	// Removed: bills deleted because their document stopped being a bill and no payment was linked.
	Removed int `json:"removed"`
	// Flagged: bills kept but flagged for review for that reason, because a payment is linked.
	Flagged int `json:"flagged"`
	// Missing: requested ids Paperless does not (yet) show; the webhook retries these.
	Missing []int64 `json:"missing"`
	// Error is the code of a connection-level failure, when the run was cut short.
	Error *string `json:"error"`
}

type sourceError string

func (e sourceError) Error() string { return string(e) }

func sourceQuery(ctx context.Context, c *Client, source *BillSource) (Query, error) {
	if source.Kind == "tag" {
		return Query{{"tags__id__all", strconv.FormatInt(source.ID, 10)}}, nil
	}
	view, err := fetch(ctx, c, "saved_views/"+strconv.FormatInt(source.ID, 10), request{}, readSavedView)
	if hasCode(err, "not_found") {
		return nil, sourceError("source_missing")
	}
	if err != nil {
		return nil, err
	}
	t := TranslateFilterRules(view.rules)
	if !t.OK {
		return nil, sourceError("source_unsupported")
	}
	return t.Query, nil
}

func parseModified(d document) (int64, error) {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999Z0700"} {
		if t, err := time.Parse(layout, d.modified); err == nil {
			return t.UnixMilli(), nil
		}
	}
	if t, err := time.ParseInLocation("2006-01-02T15:04:05.999999999", d.modified, time.Local); err == nil {
		return t.UnixMilli(), nil
	}
	if t, err := time.Parse(time.DateOnly, d.modified); err == nil {
		return t.UnixMilli(), nil
	}
	return 0, newError("invalid_response", "bad date")
}

// One sync per user (one connection each); later requests wait for it.
type queue struct {
	sync.Mutex
	users int
}

var (
	queuesMu sync.Mutex
	queues   = map[string]*queue{}
)

// inOrder runs fn after the earlier calls with the same key in m.
func inOrder(mu *sync.Mutex, m map[string]*queue, key string, fn func()) {
	mu.Lock()
	q := m[key]
	if q == nil {
		q = &queue{}
		m[key] = q
	}
	q.users++
	mu.Unlock()
	defer func() {
		mu.Lock()
		if q.users--; q.users == 0 {
			delete(m, key)
		}
		mu.Unlock()
	}()
	q.Lock()
	defer q.Unlock()
	fn()
}

// IsSyncing says whether a sync of the user's connection is running or waiting.
func IsSyncing(userID string) bool {
	queuesMu.Lock()
	defer queuesMu.Unlock()
	return queues[userID] != nil
}

type SyncOptions struct {
	DocumentIDs []int64 `json:"documentIds"`
}

// SyncConnection imports new and changed documents. A failure of the connection
// is part of the result, not an error.
func SyncConnection(ctx context.Context, userID string, options ...SyncOptions) (result *SyncResult, err error) {
	var o SyncOptions
	if len(options) > 0 {
		o = options[0]
	}
	inOrder(&queuesMu, queues, userID, func() { result, err = runSync(ctx, userID, o) })
	return result, err
}

type run struct {
	userID string
	row    *ConnectionRow
	client *Client
	result *SyncResult
	// Documents whose downloads failed in a row to connect or timed out.
	streak []int64
}

func runSync(ctx context.Context, userID string, o SyncOptions) (*SyncResult, error) {
	row, err := requireConnectionRow(ctx, userID)
	if err != nil {
		return nil, err
	}
	r := &run{userID: userID, row: row, result: &SyncResult{Missing: []int64{}}}
	r.client, err = clientForRow(ctx, row, 0)
	if err == nil {
		err = r.sync(ctx, o)
	}
	if err != nil {
		code := ""
		var source sourceError
		if errors.As(err, &source) {
			code = string(source)
		} else if e := asError(err); e != nil {
			code = e.Code
		} else {
			return nil, err
		}
		log.Printf("paperless sync stopped %s", code)
		r.result.Error = &code
	}
	// New or changed bills may match payments that are already booked.
	if r.result.Imported+r.result.Updated > 0 {
		bills.AutoMatchQuietly(ctx, userID)
	}
	if r.client != nil {
		if err := rememberServerInfo(ctx, row, r.client); err != nil {
			return nil, err
		}
	}
	err = recordConnectionState(ctx, row, db.Values{"last_error": r.result.Error, "last_sync_at": db.Now()})
	return r.result, err
}

func (r *run) sync(ctx context.Context, o SyncOptions) (err error) {
	source, err := billSource(r.row)
	if err != nil {
		return err
	}
	if source == nil {
		return sourceError("no_source")
	}
	base, err := sourceQuery(ctx, r.client, source)
	if err != nil {
		return err
	}
	if o.DocumentIDs != nil {
		return r.syncListed(ctx, base, o.DocumentIDs)
	}

	query := append(slices.Clone(base), Query{{"ordering", "modified"}, {"page_size", pageSize}, {"fields", documentFields}}...)
	if m := r.row.LastSyncModified; m != nil {
		query = append(query, [2]string{"modified__gt", db.Instant(*m - watermarkMargin.Milliseconds()).ISO()})
	}
	highWater, held := r.row.LastSyncModified, false
	err = pages(ctx, r.client, "documents", query, readDocument, func(page []document) error {
		for _, d := range page {
			before := r.result.Pending
			if err := r.handle(ctx, d); err != nil {
				return err
			}
			// A document left pending keeps the watermark in front of it.
			held = held || r.result.Pending > before
			if held {
				continue
			}
			ms, err := parseModified(d)
			if err != nil {
				return err
			}
			if highWater == nil || ms > *highWater {
				highWater = &ms
			}
		}
		return nil
	})
	// Only documents that were handled move the watermark; a halted run retries the rest.
	if highWater != r.row.LastSyncModified && (r.row.LastSyncModified == nil || *highWater != *r.row.LastSyncModified) {
		if stored := recordConnectionState(ctx, r.row, db.Values{"last_sync_modified": *highWater}); stored != nil {
			return stored
		}
	}
	if err != nil {
		return err
	}
	// Reached only when the whole listing succeeded: a failed run never reconciles.
	return r.reconcile(audit.AsSystem(ctx, "paperless"), base)
}

func (r *run) syncListed(ctx context.Context, base Query, ids []int64) error {
	visible := []string{}
	seen := map[int64]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		_, err := fetch(ctx, r.client, "documents/"+strconv.FormatInt(id, 10), request{query: Query{{"fields", documentFields}}}, readDocument)
		switch {
		case err == nil:
			visible = append(visible, strconv.FormatInt(id, 10))
		case hasCode(err, "not_found", "forbidden"):
			r.result.Missing = append(r.result.Missing, id)
		default:
			return err
		}
	}
	if len(visible) == 0 {
		return nil
	}
	query := append(slices.Clone(base), Query{{"id__in", strings.Join(visible, ",")}, {"page_size", pageSize}, {"fields", documentFields}}...)
	return pages(ctx, r.client, "documents", query, readDocument, func(page []document) error {
		for _, d := range page {
			if err := r.handle(ctx, d); err != nil {
				return err
			}
		}
		return nil
	})
}

type link = model.PaperlessDocument

var linkColumns = db.Cols[link]("")

// reconcile finds linked documents that are no longer in the bill source, or no
// longer exist, and deals with their bills: deleted when no payment is linked
// (the document stays dismissed, so it is not imported again), otherwise flagged
// for review once.
//
// Only a positive answer counts. The source is queried for the linked ids in
// chunks and every page is read; an id missing from a complete answer is then
// asked for on its own, and only a 200 (still there, outside the source) or a
// 404 (gone) lets the bill go. Any other failure ends the reconciliation with
// nothing further touched. Links made before the source last changed are left
// alone until the source is seen to hold their document again.
func (r *run) reconcile(ctx context.Context, base Query) error {
	links, err := db.All[link](ctx, "SELECT "+linkColumns+" FROM paperless_documents WHERE user_id = ? AND connection_id = ? AND bill_id IS NOT NULL ORDER BY paperless_id", r.userID, r.row.ID)
	if err != nil {
		return err
	}
	for _, chunk := range db.Chunks(links, 100) {
		ids := make([]string, len(chunk))
		for i, l := range chunk {
			ids[i] = strconv.FormatInt(l.PaperlessID, 10)
		}
		inSource := map[int64]bool{}
		query := append(slices.Clone(base), Query{{"id__in", strings.Join(ids, ",")}, {"page_size", pageSize}, {"fields", "id"}}...)
		err := pages(ctx, r.client, "documents", query, readID, func(page []int64) error {
			for _, id := range page {
				inSource[id] = true
			}
			return nil
		})
		if err != nil {
			return err
		}
		for _, l := range chunk {
			switch {
			case inSource[l.PaperlessID]:
				if err := r.confirmInSource(ctx, l); err != nil {
					return err
				}
			case !l.SourceUnverified:
				// Gone (404) or still there, outside the source; "forbidden" tells neither.
				_, err := fetch(ctx, r.client, "documents/"+strconv.FormatInt(l.PaperlessID, 10), request{query: Query{{"fields", "id"}}}, readID)
				if hasCode(err, "forbidden") {
					continue
				}
				if err != nil && !hasCode(err, "not_found") {
					return err
				}
				if err := r.retire(ctx, l); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func updateLink(ctx context.Context, userID, id string, set db.Values) error {
	_, err := db.Update(ctx, "paperless_documents", set, "user_id = ? AND id = ?", userID, id)
	return err
}

func (r *run) confirmInSource(ctx context.Context, l link) error {
	if !l.SourceUnverified && l.StaleFlaggedAt == nil {
		return nil
	}
	return updateLink(ctx, r.userID, l.ID, db.Values{"source_unverified": false, "stale_flagged_at": nil})
}

// retire re-checks the link and the bill under the bills lock, then deletes or flags the bill.
func (r *run) retire(ctx context.Context, l link) error {
	outcome, err := db.TxValue(ctx, locks.Bills(r.userID), func(ctx context.Context) (string, error) {
		current, err := db.First[link](ctx, "SELECT "+linkColumns+" FROM paperless_documents WHERE user_id = ? AND id = ? AND bill_id IS NOT NULL AND source_unverified = ? LIMIT 1", r.userID, l.ID, false)
		if err != nil || current == nil {
			return "", err
		}
		removed, err := bills.DeleteIfUnallocated(ctx, r.userID, *current.BillID)
		if err != nil {
			return "", err
		}
		if removed {
			// The link stays, with no bill and its document: the same "dismissed"
			// state, and the same stored file, as after a bill the user deleted, so a
			// revert restores both.
			return "removed", updateLink(ctx, r.userID, l.ID, db.Values{"stale_flagged_at": nil})
		}
		if current.StaleFlaggedAt != nil {
			return "", nil
		}
		noted, err := bills.PrependNote(ctx, r.userID, *current.BillID, NoLongerABill)
		// Notes with no room for the note are left as they are and not counted.
		if err != nil || noted == "too_long" {
			return "", err
		}
		return "flagged", updateLink(ctx, r.userID, l.ID, db.Values{"stale_flagged_at": db.Now()})
	})
	switch outcome {
	case "flagged":
		r.result.Flagged++
	case "removed":
		r.result.Removed++
	}
	return err
}

func findLink(ctx context.Context, row *ConnectionRow, paperlessID int64) (*link, error) {
	return db.First[link](ctx, "SELECT "+linkColumns+" FROM paperless_documents WHERE user_id = ? AND connection_id = ? AND paperless_id = ? LIMIT 1", row.UserID, row.ID, paperlessID)
}

// saveLink is an upsert on the unique (connection, document) index: atomic, so
// no read precedes it. extra holds the columns set only when known: bill_id,
// document_id, content_sha256.
func saveLink(ctx context.Context, row *ConnectionRow, paperlessID, modified int64, status string, problem *string, extra db.Values) error {
	v := db.Values{
		"user_id": row.UserID, "connection_id": row.ID, "paperless_id": paperlessID,
		"modified": modified, "status": status, "error": problem, "created_at": db.Now(), "updated_at": db.Now(),
	}
	set := []string{"modified", "status", "error", "updated_at"}
	for _, k := range []string{"bill_id", "document_id", "content_sha256"} {
		if x, ok := extra[k]; ok {
			v[k] = x
			set = append(set, k)
		}
	}
	for i, k := range set {
		set[i] = k + " = excluded." + k
	}
	_, err := db.InsertOn(ctx, "paperless_documents", v, "ON CONFLICT (connection_id, paperless_id) DO UPDATE SET "+strings.Join(set, ", "))
	return err
}

func findBillByRef(ctx context.Context, userID, ref string) (*bills.View, error) {
	id, err := db.First[string](ctx, "SELECT id FROM bills WHERE user_id = ? AND external_source = ? AND external_ref = ? LIMIT 1", userID, externalSource, ref)
	if err != nil || id == nil {
		return nil, err
	}
	bill, err := bills.Get(ctx, userID, *id)
	return &bill, err
}

// releaseDocument deletes a stored integration document once nothing refers to
// it. The reference checks are part of the delete statement, so a bill or link
// created since the caller looked keeps its document.
func releaseDocument(ctx context.Context, userID, documentID string) error {
	_, err := bills.DeleteDocumentWhere(ctx, userID, documentID,
		"source = 'integration'"+
			" AND "+bills.Unreferenced+
			" AND NOT EXISTS (SELECT 1 FROM paperless_documents p WHERE p.user_id = ? AND p.document_id = documents.id)",
		userID)
	return err
}

type built struct {
	input  bills.Input
	review bool
	// reason says why no bill can be made.
	reason string
}

// buildBillInput turns an extraction draft into a bill, dropping fields that do
// not validate.
func buildBillInput(d bills.Draft) built {
	values := map[string]string{
		"kind": d.Kind, "creditorName": d.CreditorName, "creditorIban": d.CreditorIBAN, "creditorStreet": d.CreditorStreet,
		"creditorHouseNumber": d.CreditorHouseNumber, "creditorPostalCode": d.CreditorPostalCode, "creditorTown": d.CreditorTown,
		"creditorCountry": d.CreditorCountry, "amount": d.Amount,
		"currency": d.Currency, "issueDate": d.IssueDate, "dueDate": d.DueDate, "reference": d.Reference,
		"referenceType": d.ReferenceType, "message": d.Message, "invoiceNumber": d.InvoiceNumber,
		"expectedAccountId": "", "notes": "", "taxYear": "",
	}
	blankable := []string{"amount", "reference", "referenceType", "creditorIban", "dueDate", "issueDate", "message", "invoiceNumber"}
	invalid := built{reason: "The document data is not a valid bill."}
	dropped := false
	for range 4 {
		f := &form.Form{}
		for _, name := range bills.FormFields {
			f.Add(name, values[name])
		}
		p := form.Parse(f)
		input := bills.ParseBill(p)
		if p.OK() {
			review := input.Amount == nil && input.Reference == nil || dropped
			if review {
				input.Notes = new(ReviewNote)
			}
			return built{input: input, review: review}
		}
		failed := map[string]bool{}
		for _, issue := range p.Issues() {
			name, _, _ := strings.Cut(issue.Path, ".")
			failed[name] = true
		}
		if failed["creditorName"] || failed["kind"] {
			return built{reason: "No sender name or IBAN was found in the document."}
		}
		blanked := false
		for _, name := range blankable {
			if failed[name] && values[name] != "" {
				values[name], blanked = "", true
			}
		}
		if !blanked {
			return invalid
		}
		if failed["reference"] {
			values["referenceType"] = ""
		}
		dropped = true
	}
	return invalid
}

// fetchPDF is nil when the document has no PDF version.
func fetchPDF(ctx context.Context, c *Client, id int64, mimeType, archivedFileName *string) ([]byte, error) {
	path := "documents/" + strconv.FormatInt(id, 10) + "/download"
	if mimeType != nil && strings.ToLower(*mimeType) == "application/pdf" {
		return c.Download(ctx, path, Query{{"original", "true"}})
	}
	// Images are served as their OCR'd PDF when Paperless made an archive version.
	if archivedFileName != nil && *archivedFileName != "" {
		return c.Download(ctx, path, nil)
	}
	return nil, nil
}

var documentReasons = map[string]struct{ status, message string }{
	"not_found":        {"skipped", "The document is no longer available in Paperless."},
	"too_large":        {"skipped", "The file is larger than 25 MB."},
	"wrong_type":       {"skipped", "The file is not a PDF."},
	"forbidden":        {"failed", "Paperless did not allow reading this document."},
	"bad_request":      {"failed", "Paperless rejected the request for this document."},
	"invalid_response": {"failed", "Paperless sent an unreadable response for this document."},
}

// recordAttempt counts a failed attempt; true once the document has used up its
// attempts or its time.
func recordAttempt(ctx context.Context, row *ConnectionRow, paperlessID int64) (bool, error) {
	now := db.Now()
	return db.TxValue(ctx, "", func(ctx context.Context) (bool, error) {
		_, err := db.InsertOn(ctx, "paperless_pending", db.Values{
			"user_id": row.UserID, "connection_id": row.ID, "paperless_id": paperlessID, "attempts": 1,
			"first_failed_at": now, "created_at": now, "updated_at": now,
		}, "ON CONFLICT (connection_id, paperless_id) DO UPDATE SET attempts = paperless_pending.attempts + 1, updated_at = excluded.updated_at")
		if err != nil {
			return false, err
		}
		saved, err := db.First[model.PaperlessPending](ctx, "SELECT "+db.Cols[model.PaperlessPending]("")+" FROM paperless_pending WHERE connection_id = ? AND paperless_id = ?", row.ID, paperlessID)
		if err != nil || saved == nil {
			return false, err
		}
		return saved.Attempts >= maxDocumentAttempts || now.Ms()-saved.FirstFailedAt.Ms() >= maxDocumentRetry.Milliseconds(), nil
	})
}

func clearAttempts(ctx context.Context, row *ConnectionRow, paperlessID int64) error {
	_, err := db.Delete(ctx, "paperless_pending", "user_id = ? AND connection_id = ? AND paperless_id = ?", row.UserID, row.ID, paperlessID)
	return err
}

func (r *run) count(outcome string) {
	switch outcome {
	case "imported":
		r.result.Imported++
	case "updated":
		r.result.Updated++
	case "unchanged":
		r.result.Unchanged++
	case "skipped":
		r.result.Skipped++
	default:
		r.result.Failed++
	}
}

// handle imports one document. Only problems with the connection itself are
// returned and stop the run; a document Paperless cannot serve is recorded and
// the run continues. The list request already succeeded, so a single download
// that fails to connect belongs to its document; only a streak of them means the
// connection is down.
func (r *run) handle(ctx context.Context, d document) error {
	r.result.Listed++
	outcome, err := r.process(ctx, d)
	if err == nil {
		if outcome != "unchanged" {
			r.streak = nil
		}
		err = clearAttempts(ctx, r.row, d.id)
		if err == nil {
			r.count(outcome)
			return nil
		}
	}
	if hasCode(err, "network") {
		r.streak = append(r.streak, d.id)
		if len(r.streak) >= networkStreakLimit {
			// The connection is down, so the earlier documents in the streak were
			// not at fault: their attempts must not count toward the cap.
			for _, id := range r.streak {
				if stored := clearAttempts(ctx, r.row, id); stored != nil {
					return stored
				}
			}
			return err
		}
	} else {
		r.streak = nil
		if hasCode(err, "unauthorized", "network", "tls", "redirect", "version") {
			return err
		}
	}
	if isTransient(err) {
		gaveUp, stored := recordAttempt(ctx, r.row, d.id)
		if stored != nil {
			return stored
		}
		if !gaveUp {
			// No link is saved: the document stays pending and the watermark holds,
			// so the next run tries it again.
			log.Printf("paperless document will be retried %s", errorCode(err))
			r.result.Pending++
			return nil
		}
		// Out of attempts: fail it like any other document Paperless cannot serve,
		// which also lets the watermark move on.
		log.Printf("paperless document gave up %s", errorCode(err))
		return r.fail(ctx, d, "failed", gaveUpMessage)
	}
	status, message := "failed", "The document could not be processed."
	if e := asError(err); e != nil && documentReasons[e.Code].status != "" {
		status, message = documentReasons[e.Code].status, documentReasons[e.Code].message
	} else {
		log.Printf("paperless document failed %s", errorCode(err))
	}
	return r.fail(ctx, d, status, message)
}

func (r *run) fail(ctx context.Context, d document, status, message string) error {
	if err := clearAttempts(ctx, r.row, d.id); err != nil {
		return err
	}
	modified, err := parseModified(d)
	if err != nil {
		return err
	}
	r.count(status)
	return saveLink(ctx, r.row, d.id, modified, status, &message, nil)
}

func (r *run) process(ctx context.Context, d document) (string, error) {
	userID, row := r.userID, r.row
	modified, err := parseModified(d)
	if err != nil {
		return "", err
	}
	l, err := findLink(ctx, row, d.id)
	if err != nil {
		return "", err
	}
	if l != nil && l.Modified >= modified {
		return "unchanged", nil
	}
	if l != nil && l.LastPushedHash != nil && strings.HasPrefix(*l.LastPushedHash, "ro:") {
		// The document changed in Paperless: its permissions may have too.
		if err := updateLink(ctx, userID, l.ID, db.Values{"last_pushed_hash": nil}); err != nil {
			return "", err
		}
	}
	touch := func() (string, error) {
		return "unchanged", updateLink(ctx, userID, l.ID, db.Values{"modified": modified})
	}
	imported := l != nil && l.Status == "imported"
	// The user deleted the bill that came from this document: do not bring it back for metadata changes.
	if imported && l.BillID == nil {
		return touch()
	}

	ref := rowExternalRef(row, d.id)
	if l == nil {
		dismissed, err := isDismissed(ctx, userID, ref)
		if err != nil {
			return "", err
		}
		if dismissed {
			return "unchanged", saveLink(ctx, row, d.id, modified, "imported", nil, db.Values{"bill_id": nil})
		}
		existing, err := findBillByRef(ctx, userID, ref)
		if err != nil {
			return "", err
		}
		if existing != nil {
			// Seen before (e.g. after reconnecting): link it instead of importing a duplicate.
			return "unchanged", saveLink(ctx, row, d.id, modified, "imported", nil,
				db.Values{"bill_id": existing.ID, "document_id": existing.DocumentID})
		}
	}

	data, err := fetchPDF(ctx, r.client, d.id, d.mimeType, d.archivedFileName)
	if err != nil {
		return "", err
	}
	if data == nil || !bills.HasPDFMagic(data) {
		return "skipped", saveLink(ctx, row, d.id, modified, "skipped", new("The document is not a PDF."), nil)
	}
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	if imported && l.ContentSha256 != nil && *l.ContentSha256 == sha {
		return touch()
	}

	fileName := "paperless-" + strconv.FormatInt(d.id, 10) + ".pdf"
	if d.originalFileName != nil {
		fileName = *d.originalFileName
	}
	stored, err := bills.StoreFromIntegration(ctx, userID, data, fileName, bills.PDFMime)
	if err != nil {
		return "", err
	}

	// The file of an already imported document changed: swap the stored file, keep the bill.
	if imported {
		bill, err := bills.Get(ctx, userID, *l.BillID)
		if err != nil {
			return "", err
		}
		if _, err := bills.AttachDocument(ctx, userID, bill.ID, stored.ID); err != nil {
			return "", err
		}
		if err := saveLink(ctx, row, d.id, modified, "imported", nil,
			db.Values{"bill_id": bill.ID, "document_id": stored.ID, "content_sha256": sha}); err != nil {
			return "", err
		}
		if p := bill.DocumentID; p != nil && *p != stored.ID {
			if err := releaseDocument(ctx, userID, *p); err != nil {
				return "", err
			}
		}
		return "updated", nil
	}

	unusable := func(reason string) (string, error) {
		if err := releaseDocument(ctx, userID, stored.ID); err != nil {
			return "", err
		}
		return "failed", saveLink(ctx, row, d.id, modified, "failed", &reason, db.Values{"content_sha256": sha})
	}
	extraction, err := pdfread.ExtractBillFromPDF(ctx, data, pdfread.ExtractOptions{})
	if err != nil {
		var unreadable *pdfread.Error
		if !errors.As(err, &unreadable) {
			return "", err
		}
		return unusable(bills.PDFErrorMessage(unreadable.Code))
	}
	draft := bills.FromExtraction(*extraction)
	made := buildBillInput(draft.Draft)
	if made.reason != "" {
		return unusable(made.reason)
	}
	bill, err := bills.Create(ctx, userID, made.input, bills.CreateOptions{
		DocumentID: &stored.ID,
		Extraction: &bills.Extraction{Source: extraction.Source, Warnings: draft.Warnings},
		External: &bills.External{ExternalSource: externalSource, ExternalRef: ref,
			ExternalURL: new(r.client.DocumentURL(d.id))},
	})
	if err != nil {
		return "", err
	}
	if err := saveLink(ctx, row, d.id, modified, "imported", nil,
		db.Values{"bill_id": bill.ID, "document_id": stored.ID, "content_sha256": sha}); err != nil {
		return "", err
	}
	// The link row did not exist yet when the bill-created event fired.
	PushBillSafely(ctx, userID, bill.ID)
	return "imported", nil
}
