package storage_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	fakeKey    = "AKIDEXAMPLE0000"
	fakeSecret = "SECRETEXAMPLE0000"
	fakeBucket = "bkt"
)

// fakeS3 is a bucket in memory that accepts only requests with a correct AWS
// Signature Version 4.
type fakeS3 struct {
	mu      sync.Mutex
	objects map[string][]byte
	types   map[string]string
	// pages counts list requests.
	pages int
	// fail answers every request with this error code and status.
	fail   string
	status int
}

func newFakeS3() *fakeS3 { return &fakeS3{objects: map[string][]byte{}, types: map[string]string{}} }

func mac(key []byte, s string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(s))
	return h.Sum(nil)
}

// uriEncode is the encoding the signature specification asks for.
func uriEncode(s string, slash bool) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.IndexByte("-._~", c) >= 0 || c == '/' && slash {
			b.WriteByte(c)
		} else {
			b.WriteString("%" + strings.ToUpper(hex.EncodeToString([]byte{c})))
		}
	}
	return b.String()
}

func signed(r *http.Request, body []byte) bool {
	auth, ok := strings.CutPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ")
	if !ok {
		return false
	}
	fields := map[string]string{}
	for _, p := range strings.Split(auth, ", ") {
		k, v, _ := strings.Cut(p, "=")
		fields[k] = v
	}
	credential := strings.Split(fields["Credential"], "/")
	if len(credential) != 5 || credential[0] != fakeKey {
		return false
	}
	sum := sha256.Sum256(body)
	payload := r.Header.Get("X-Amz-Content-Sha256")
	if payload != hex.EncodeToString(sum[:]) {
		return false
	}
	query := []string{}
	for k, vs := range r.URL.Query() {
		for _, v := range vs {
			query = append(query, uriEncode(k, false)+"="+uriEncode(v, false))
		}
	}
	slices.Sort(query)
	headers := ""
	for _, h := range strings.Split(fields["SignedHeaders"], ";") {
		v := r.Header.Get(h)
		if h == "host" {
			v = r.Host
		}
		headers += h + ":" + strings.TrimSpace(v) + "\n"
	}
	// The path on the wire must already be in its canonical encoding.
	path := uriEncode(r.URL.Path, true)
	if path != r.URL.EscapedPath() {
		return false
	}
	canonical := strings.Join([]string{r.Method, path, strings.Join(query, "&"), headers, fields["SignedHeaders"], payload}, "\n")
	digest := sha256.Sum256([]byte(canonical))
	scope := strings.Join(credential[1:], "/")
	key := mac(mac(mac(mac([]byte("AWS4"+fakeSecret), credential[1]), credential[2]), credential[3]), credential[4])
	want := mac(key, "AWS4-HMAC-SHA256\n"+r.Header.Get("X-Amz-Date")+"\n"+scope+"\n"+hex.EncodeToString(digest[:]))
	return hmac.Equal([]byte(hex.EncodeToString(want)), []byte(fields["Signature"]))
}

func answer(w http.ResponseWriter, status int, code string) {
	w.WriteHeader(status)
	_, _ = io.WriteString(w, "<Error><Code>"+code+"</Code><Message>secret detail "+fakeSecret+"</Message></Error>")
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != "" {
		answer(w, f.status, f.fail)
		return
	}
	if !signed(r, body) {
		answer(w, 403, "SignatureDoesNotMatch")
		return
	}
	// Virtual-hosted style names the bucket in the host.
	path := strings.TrimPrefix(r.URL.Path, "/")
	if !strings.HasPrefix(r.Host, fakeBucket+".") {
		var bucket string
		bucket, path, _ = strings.Cut(path, "/")
		if bucket != fakeBucket {
			answer(w, 404, "NoSuchBucket")
			return
		}
	}
	if path == "" {
		f.list(w, r)
		return
	}
	data, ok := f.objects[path]
	switch r.Method {
	case http.MethodPut:
		f.objects[path], f.types[path] = body, r.Header.Get("Content-Type")
	case http.MethodDelete:
		delete(f.objects, path)
		w.WriteHeader(204)
	case http.MethodGet, http.MethodHead:
		if !ok {
			answer(w, 404, "NoSuchKey")
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = w.Write(data)
	}
}

func (f *fakeS3) list(w http.ResponseWriter, r *http.Request) {
	f.pages++
	q := r.URL.Query()
	max, _ := strconv.Atoi(q.Get("max-keys"))
	keys := []string{}
	for k := range f.objects {
		if strings.HasPrefix(k, q.Get("prefix")) && k > q.Get("start-after") {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	type object struct {
		Key          string
		Size         int
		LastModified string
	}
	out := struct {
		XMLName     xml.Name `xml:"ListBucketResult"`
		IsTruncated bool
		Contents    []object
	}{}
	if len(keys) > max {
		keys, out.IsTruncated = keys[:max], true
	}
	for _, k := range keys {
		out.Contents = append(out.Contents, object{k, len(f.objects[k]), time.Now().UTC().Format("2006-01-02T15:04:05.000Z")})
	}
	_ = xml.NewEncoder(w).Encode(out)
}
