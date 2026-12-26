package paperless

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"mime/multipart"
	"net/textproto"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/model"
)

// ReportUploadInput is a finished report to send.
type ReportUploadInput struct {
	Bytes    []byte `json:"bytes"`
	FileName string `json:"fileName"`
	Title    string `json:"title"`
	// Created is YYYY-MM-DD.
	Created string `json:"created"`
	// Kind such as "balance-history"; stored for display.
	Kind string `json:"kind"`
}

// A pending row without a task this young is being uploaded by another call.
const inFlightAge = 2 * time.Minute

type ReportUploadResult struct {
	ID                  string `json:"id"`
	Status              string `json:"status"`
	PaperlessDocumentID *int64 `json:"paperlessDocumentId"`
	// AlreadyUploaded: this exact file had been uploaded before and nothing was sent.
	AlreadyUploaded bool `json:"alreadyUploaded"`
}

// Another call is sending this exact file right now.
func inFlight(id string) *ReportUploadResult {
	return &ReportUploadResult{ID: id, Status: "pending", AlreadyUploaded: true}
}

// PollDelays are the waits between task polls; about a minute in total.
var PollDelays = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second, 30 * time.Second}

type task struct {
	TaskID          *string `json:"task_id"`
	Status          string  `json:"status"`
	Result          *string `json:"result"`
	RelatedDocument any     `json:"related_document"`
	RelatedIDs      []any   `json:"related_document_ids"`
	ResultData      *struct {
		DocumentID  any `json:"document_id"`
		DuplicateOf any `json:"duplicate_of"`
	} `json:"result_data"`
}

// TaskState is "pending", "success" or "failed"; the latter two name the
// document when Paperless did.
type TaskState struct {
	State      string
	DocumentID *int64
}

func (t TaskState) JSONObject() jsonx.Object {
	out := jsonx.Object{{Key: "state", Value: t.State}}
	if t.State != "pending" {
		out = append(out, jsonx.Member{Key: "documentId", Value: t.DocumentID})
	}
	return out
}

var (
	digits      = regexp.MustCompile(`^\d{1,12}$`)
	createdID   = regexp.MustCompile(`\bid (\d+)\b`)
	duplicateID = regexp.MustCompile(`(?i)duplicate of .*\(#(\d+)\)`)
)

func asID(v any) *int64 {
	switch x := v.(type) {
	case float64:
		if x > 0 && x == float64(int64(x)) {
			return new(int64(x))
		}
	case string:
		if digits.MatchString(x) {
			n, err := strconv.ParseInt(x, 10, 64)
			if err == nil {
				return &n
			}
		}
	}
	return nil
}

func firstID(ids ...any) *int64 {
	for _, v := range ids {
		if id := asID(v); id != nil {
			return id
		}
	}
	return nil
}

func matched(re *regexp.Regexp, text *string) any {
	if text != nil {
		if m := re.FindStringSubmatch(*text); m != nil {
			return m[1]
		}
	}
	return nil
}

// InterpretTask reads one task in either API shape.
func InterpretTask(t task) TaskState {
	var documentID, duplicateOf any
	if t.ResultData != nil {
		documentID, duplicateOf = t.ResultData.DocumentID, t.ResultData.DuplicateOf
	}
	switch strings.ToLower(t.Status) {
	case "success":
		var related any
		if len(t.RelatedIDs) > 0 {
			related = t.RelatedIDs[0]
		}
		return TaskState{"success", firstID(t.RelatedDocument, related, documentID, matched(createdID, t.Result))}
	case "failure", "revoked":
		// A duplicate means Paperless already has this exact file.
		return TaskState{"failed", firstID(duplicateOf, matched(duplicateID, t.Result))}
	}
	return TaskState{State: "pending"}
}

func readTask(s *shape, v value) task {
	get := s.object(v)
	t := task{}
	if s.bad {
		return t
	}
	t.TaskID = s.nullishString(get("task_id"))
	t.Status = s.string(get("status"))
	t.Result = s.nullishString(get("result"))
	switch x := get("related_document"); x.v.(type) {
	case nil, string, float64:
		t.RelatedDocument = x.v
	default:
		s.fail(x)
	}
	if x := get("related_document_ids"); x.v != nil {
		for _, id := range s.list(x) {
			t.RelatedIDs = append(t.RelatedIDs, s.number(id))
		}
	}
	if x := get("result_data"); x.v != nil {
		member := s.object(x)
		if s.bad {
			return t
		}
		t.ResultData = &struct {
			DocumentID  any `json:"document_id"`
			DuplicateOf any `json:"duplicate_of"`
		}{}
		if d := member("document_id"); d.v != nil {
			t.ResultData.DocumentID = s.number(d)
		}
		if d := member("duplicate_of"); d.v != nil {
			t.ResultData.DuplicateOf = s.number(d)
		}
	}
	return t
}

// v9 answers with a bare list, v10 with a paginated object. Neither shape names
// the place where it is wrong.
func readTasks(s *shape, v value) []task {
	list := v
	if m, ok := v.v.(map[string]any); ok {
		list = value{v: m["results"], present: true}
	}
	own := &shape{}
	out := []task{}
	for _, item := range own.list(list) {
		out = append(out, readTask(own, item))
	}
	if own.bad {
		s.fail(value{})
	}
	return out
}

func readTaskID(s *shape, v value) string {
	switch x := v.v.(type) {
	case string:
		if x != "" {
			return x
		}
	case map[string]any:
		if id, ok := x["task_id"].(string); ok && id != "" {
			return id
		}
	}
	s.fail(value{})
	return ""
}

func lookupTask(ctx context.Context, c *Client, taskID string) (TaskState, error) {
	tasks, err := fetch(ctx, c, "tasks", request{query: Query{{"task_id", taskID}}}, readTasks)
	// Right after the upload the task can be missing for a moment.
	if err != nil || len(tasks) == 0 {
		return TaskState{State: "pending"}, err
	}
	return InterpretTask(tasks[0]), nil
}

type upload = model.PaperlessReportUpload

var uploadColumns = db.Cols[upload]("")

func findUpload(ctx context.Context, row *ConnectionRow, sum string) (*upload, error) {
	return db.First[upload](ctx, "SELECT "+uploadColumns+" FROM paperless_report_uploads WHERE user_id = ? AND connection_id = ? AND sha256 = ? LIMIT 1", row.UserID, row.ID, sum)
}

func updateUpload(ctx context.Context, userID, id string, set db.Values) error {
	_, err := db.Update(ctx, "paperless_report_uploads", set, "user_id = ? AND id = ?", userID, id)
	return err
}

func settle(ctx context.Context, c *Client, userID, uploadID, taskID string, delays []time.Duration) (*ReportUploadResult, error) {
	state := TaskState{State: "pending"}
	for i := 0; i <= len(delays); i++ {
		var err error
		if state, err = lookupTask(ctx, c, taskID); err != nil {
			return nil, err
		}
		if state.State != "pending" || i == len(delays) {
			break
		}
		time.Sleep(delays[i])
	}
	out := &ReportUploadResult{ID: uploadID, Status: "pending"}
	switch {
	case state.State == "success" || state.State == "failed" && state.DocumentID != nil:
		out.Status, out.PaperlessDocumentID = "success", state.DocumentID
		return out, updateUpload(ctx, userID, uploadID, db.Values{"status": "success", "paperless_document_id": state.DocumentID, "error": nil})
	case state.State == "failed":
		out.Status = "failed"
		return out, updateUpload(ctx, userID, uploadID, db.Values{"status": "failed", "error": "Paperless could not process the file."})
	}
	return out, nil
}

// Line breaks and quotes in a multipart field name or file name, as browsers escape them.
var dispositionEscape = strings.NewReplacer("\r", "%0D", "\n", "%0A", `"`, "%22")

func uploadForm(in ReportUploadInput) (body []byte, contentType string, err error) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	part, err := w.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="document"; filename="` + dispositionEscape.Replace(in.FileName) + `"`},
		"Content-Type":        {"application/pdf"},
	})
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(in.Bytes); err != nil {
		return nil, "", err
	}
	for _, f := range [][2]string{{"title", in.Title}, {"created", in.Created}} {
		if err := w.WriteField(f[0], f[1]); err != nil {
			return nil, "", err
		}
	}
	err = w.Close()
	return b.Bytes(), w.FormDataContentType(), err
}

// UploadReport sends a finished report to Paperless. Idempotent per file
// content: the same bytes are never uploaded twice to one connection. When the
// task has not finished after the polling budget the upload stays pending and a
// later ResolvePendingUploads settles it.
func UploadReport(ctx context.Context, userID string, in ReportUploadInput) (*ReportUploadResult, error) {
	row, c, err := getClient(ctx, userID, 0)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(in.Bytes)
	sum := hex.EncodeToString(digest[:])
	existing, err := findUpload(ctx, row, sum)
	if err != nil {
		return nil, err
	}
	done := func(u *upload) *ReportUploadResult {
		return &ReportUploadResult{ID: u.ID, Status: "success", PaperlessDocumentID: u.PaperlessDocumentID, AlreadyUploaded: true}
	}
	if existing != nil {
		hasTask := existing.TaskID != nil && *existing.TaskID != ""
		switch {
		case existing.Status == "success":
			return done(existing), nil
		case existing.Status == "pending" && !hasTask && db.Now().Ms()-existing.UpdatedAt.Ms() < inFlightAge.Milliseconds():
			return inFlight(existing.ID), nil
		case existing.Status == "pending" && hasTask:
			result, err := settle(ctx, c, userID, existing.ID, *existing.TaskID, PollDelays)
			if err != nil {
				return nil, err
			}
			result.AlreadyUploaded = result.Status != "failed"
			return result, rememberServerInfo(ctx, row, c)
		}
	}

	// Claim the content hash first so concurrent calls cannot both upload. Both
	// ways are one atomic statement: a conditional update of the row as it was
	// read, or an insert guarded by the unique (connection, hash) index. Whoever
	// loses sees the other call's upload as in flight.
	var id string
	if existing != nil {
		claimed, err := db.UpdateRows[string](ctx, "paperless_report_uploads", db.Values{"status": "pending", "error": nil, "task_id": nil},
			"user_id = ? AND id = ? AND status = ? AND updated_at = ?", userID, existing.ID, existing.Status, existing.UpdatedAt)
		if err != nil {
			return nil, err
		}
		if len(claimed) == 0 {
			return inFlight(existing.ID), nil
		}
		id = existing.ID
	} else {
		id = db.ID()
		n, err := db.InsertOn(ctx, "paperless_report_uploads", db.Values{
			"id": id, "user_id": userID, "connection_id": row.ID, "report_kind": in.Kind, "sha256": sum, "status": "pending",
		}, "ON CONFLICT DO NOTHING")
		if err != nil {
			return nil, err
		}
		if n == 0 {
			winner, err := findUpload(ctx, row, sum)
			if err != nil {
				return nil, err
			}
			if winner == nil {
				return nil, errs.New(errs.Conflict, "The upload was changed at the same time. Try again.")
			}
			if winner.Status == "success" {
				return done(winner), nil
			}
			return inFlight(winner.ID), nil
		}
	}

	body, contentType, err := uploadForm(in)
	if err != nil {
		return nil, err
	}
	taskID, err := fetch(ctx, c, "documents/post_document",
		request{method: "POST", body: body, contentType: contentType, timeout: time.Minute}, readTaskID)
	if err != nil {
		if e := asError(err); e != nil {
			if stored := updateUpload(ctx, userID, id, db.Values{"status": "failed", "error": e.Code}); stored != nil {
				return nil, stored
			}
		}
		return nil, err
	}
	if err := updateUpload(ctx, userID, id, db.Values{"task_id": taskID}); err != nil {
		return nil, err
	}
	result, err := settle(ctx, c, userID, id, taskID, PollDelays)
	if err != nil {
		return nil, err
	}
	return result, rememberServerInfo(ctx, row, c)
}

// ResolvePendingUploads re-checks uploads whose processing had not finished and
// returns how many settled. Without delays each task is asked for once.
func ResolvePendingUploads(ctx context.Context, userID string, delays ...time.Duration) (int, error) {
	row, err := GetConnectionRow(ctx, userID)
	if err != nil || row == nil {
		return 0, err
	}
	pending, err := db.All[upload](ctx, "SELECT "+uploadColumns+" FROM paperless_report_uploads WHERE user_id = ? AND connection_id = ? AND status = 'pending' AND task_id <> '' ORDER BY created_at, id", userID, row.ID)
	if err != nil || len(pending) == 0 {
		return 0, err
	}
	_, c, err := getClient(ctx, userID, 0)
	if err != nil {
		return 0, err
	}
	settled := 0
	for _, u := range pending {
		r, err := settle(ctx, c, userID, u.ID, *u.TaskID, delays)
		if err != nil {
			return settled, err
		}
		if r.Status != "pending" {
			settled++
		}
	}
	return settled, nil
}

type UploadView struct {
	ID                  string  `json:"id"`
	ReportKind          string  `json:"reportKind"`
	Status              string  `json:"status"`
	PaperlessDocumentID *int64  `json:"paperlessDocumentId"`
	Error               *string `json:"error"`
	CreatedAt           int64   `json:"createdAt"`
}

// ListUploads is the latest report uploads, 20 unless a limit is given.
func ListUploads(ctx context.Context, userID string, limit ...int) ([]UploadView, error) {
	n := 20
	if len(limit) > 0 {
		n = limit[0]
	}
	rows, err := db.All[upload](ctx, "SELECT "+uploadColumns+" FROM paperless_report_uploads WHERE user_id = ? ORDER BY created_at DESC, id LIMIT ?", userID, n)
	if err != nil {
		return nil, err
	}
	out := make([]UploadView, len(rows))
	for i, u := range rows {
		out[i] = UploadView{u.ID, u.ReportKind, u.Status, u.PaperlessDocumentID, u.Error, u.CreatedAt.Ms()}
	}
	return out, nil
}
