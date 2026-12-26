package paperless

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeDoc struct {
	ID       int64
	Modified string
	MimeType string
	Tags     []int64
	ReadOnly bool
	Original []byte
	Fields   map[string]any
}

type fakeRequest struct {
	Method, Path, Accept, Authorization, Body string
	Query                                     url.Values
	RawQuery                                  string
}

// fakePaperless answers like Paperless-ngx 2.16+, with switches for its quirks.
type fakePaperless struct {
	*httptest.Server
	mu          sync.Mutex
	token       string
	accepted    []string
	docs        map[int64]*fakeDoc
	views       map[int64]string
	failures    map[int64]int // download status per document
	pageSize    int
	wrongHost   bool
	uploadState int
	taskSteps   []string
	uploads     []map[string]string
	requests    []fakeRequest
	gate        chan struct{}
}

func newFake(t *testing.T) *fakePaperless {
	f := &fakePaperless{token: "test-token", accepted: []string{"9", "10"}, docs: map[int64]*fakeDoc{},
		views: map[int64]string{}, failures: map[int64]int{}, taskSteps: []string{"success"}}
	f.Server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.Close)
	return f
}

func (f *fakePaperless) add(id int64, pdf []byte) *fakeDoc {
	f.mu.Lock()
	defer f.mu.Unlock()
	d := &fakeDoc{ID: id, Modified: "2026-09-01T10:00:00+00:00", MimeType: "application/pdf", Tags: []int64{1}, Original: pdf, Fields: map[string]any{}}
	f.docs[id] = d
	return d
}

// to lists the requests whose path contains part.
func (f *fakePaperless) to(part string) []fakeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fakeRequest
	for _, r := range f.requests {
		if strings.Contains(r.Path, part) {
			out = append(out, r)
		}
	}
	return out
}

func (f *fakePaperless) forget() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = nil
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func docJSON(d *fakeDoc) map[string]any {
	return map[string]any{"id": d.ID, "title": "Synthetic document", "modified": d.Modified, "mime_type": d.MimeType,
		"original_file_name": fmt.Sprintf("doc-%d.pdf", d.ID), "archived_file_name": nil, "tags": d.Tags, "user_can_change": !d.ReadOnly}
}

func (f *fakePaperless) page(r *http.Request, items []any) map[string]any {
	q := r.URL.Query()
	size := f.pageSize
	if size == 0 {
		size = 100
	}
	page, _ := strconv.Atoi(q.Get("page"))
	page = max(page, 1)
	var next any
	if page*size < len(items) {
		q.Set("page", strconv.Itoa(page+1))
		host := f.URL
		if f.wrongHost {
			host = "http://wrong-host.invalid"
		}
		next = host + r.URL.Path + "?" + q.Encode()
	}
	return map[string]any{"count": len(items), "next": next, "results": items[min((page-1)*size, len(items)):min(page*size, len(items))]}
}

func (f *fakePaperless) handle(w http.ResponseWriter, r *http.Request) {
	var body []byte
	var form map[string]string
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		file, header, err := r.FormFile("document")
		if err == nil {
			data, _ := io.ReadAll(file)
			form = map[string]string{"title": r.FormValue("title"), "created": r.FormValue("created"), "file": header.Filename,
				"type": header.Header.Get("Content-Type"), "size": strconv.Itoa(len(data))}
		}
	} else {
		body, _ = io.ReadAll(r.Body)
	}
	f.mu.Lock()
	f.requests = append(f.requests, fakeRequest{r.Method, r.URL.Path, r.Header.Get("Accept"), r.Header.Get("Authorization"), string(body), r.URL.Query(), r.URL.RawQuery})
	gate := f.gate
	f.mu.Unlock()
	if gate != nil {
		<-gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Token "+f.token {
		reply(w, 401, map[string]string{"detail": "Invalid token."})
		return
	}
	w.Header().Set("X-Version", "2.20.3")
	w.Header().Set("X-Api-Version", "10")
	if _, v, ok := strings.Cut(r.Header.Get("Accept"), "version="); ok && !slices.Contains(f.accepted, v) {
		w.WriteHeader(406)
		return
	}
	parts := append(strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/"), "/"), "/"), "", "")
	id, _ := strconv.ParseInt(parts[1], 10, 64)
	q := r.URL.Query()
	switch {
	case parts[0] == "documents" && parts[1] == "":
		list := []*fakeDoc{}
		for _, d := range f.docs {
			if tag := q.Get("tags__id__all"); tag != "" && !slices.ContainsFunc(d.Tags, func(t int64) bool { return strconv.FormatInt(t, 10) == tag }) {
				continue
			}
			if ids := q.Get("id__in"); ids != "" && !slices.Contains(strings.Split(ids, ","), strconv.FormatInt(d.ID, 10)) {
				continue
			}
			if after := q.Get("modified__gt"); after != "" {
				limit, _ := time.Parse(time.RFC3339Nano, after)
				at, _ := time.Parse(time.RFC3339Nano, d.Modified)
				if !at.After(limit) {
					continue
				}
			}
			list = append(list, d)
		}
		slices.SortFunc(list, func(a, b *fakeDoc) int {
			if q.Get("ordering") == "modified" && a.Modified != b.Modified {
				return strings.Compare(a.Modified, b.Modified)
			}
			return int(a.ID - b.ID)
		})
		items := []any{}
		for _, d := range list {
			items = append(items, docJSON(d))
		}
		reply(w, 200, f.page(r, items))
	case parts[0] == "documents" && parts[1] == "bulk_edit":
		var in struct {
			Documents  []int64 `json:"documents"`
			Parameters struct {
				Add map[string]any `json:"add_custom_fields"`
			} `json:"parameters"`
		}
		_ = json.Unmarshal(body, &in)
		for _, id := range in.Documents {
			if d := f.docs[id]; d != nil {
				for k, v := range in.Parameters.Add {
					d.Fields[k] = v
				}
				at, _ := time.Parse(time.RFC3339Nano, d.Modified)
				d.Modified = at.Add(time.Second).Format(time.RFC3339)
			}
		}
		reply(w, 200, map[string]string{"result": "OK"})
	case parts[0] == "documents" && parts[1] == "post_document":
		if f.uploadState != 0 {
			reply(w, f.uploadState, map[string]string{"error": "rejected"})
			return
		}
		f.uploads = append(f.uploads, form)
		reply(w, 200, "b3f1c0de-0000-4000-8000-000000000001")
	case parts[0] == "documents" && f.docs[id] == nil:
		reply(w, 404, map[string]string{"detail": "Not found."})
	case parts[0] == "documents" && parts[2] == "download":
		if status := f.failures[id]; status != 0 {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write(f.docs[id].Original)
	case parts[0] == "documents":
		reply(w, 200, docJSON(f.docs[id]))
	case parts[0] == "saved_views" && parts[1] != "":
		if rules := f.views[id]; rules != "" {
			reply(w, 200, map[string]any{"id": id, "name": "View", "filter_rules": json.RawMessage(rules)})
			return
		}
		reply(w, 404, map[string]string{"detail": "Not found."})
	case parts[0] == "saved_views":
		items := []any{}
		for id, rules := range f.views {
			items = append(items, map[string]any{"id": id, "name": "View", "filter_rules": json.RawMessage(rules)})
		}
		reply(w, 200, f.page(r, items))
	case parts[0] == "tags":
		tag := map[string]any{"id": 1, "name": "Bills", "document_count": 2}
		if parts[1] != "" {
			reply(w, 200, tag)
			return
		}
		reply(w, 200, f.page(r, []any{tag}))
	case parts[0] == "custom_fields":
		reply(w, 200, f.page(r, []any{
			map[string]any{"id": 10, "name": "Amount", "data_type": "monetary", "extra_data": map[string]any{"select_options": []any{nil}}},
			map[string]any{"id": 13, "name": "State", "data_type": "select", "extra_data": map[string]any{"select_options": []any{map[string]string{"id": "abc", "label": "Open"}}}},
		}))
	case parts[0] == "tasks":
		step := f.taskSteps[0]
		if len(f.taskSteps) > 1 {
			f.taskSteps = f.taskSteps[1:]
		}
		task := map[string]any{"task_id": "t", "status": "PENDING", "result": nil, "related_document": nil}
		switch step {
		case "success":
			task["status"], task["related_document"] = "SUCCESS", "900"
		case "duplicate":
			task["status"], task["result"] = "FAILURE", "Not consuming file.pdf: It is a duplicate of Other (#7)"
		case "failure":
			task["status"], task["result"] = "FAILURE", "boom"
		}
		reply(w, 200, []any{task})
	default:
		reply(w, 404, map[string]string{"detail": "Not found."})
	}
}
