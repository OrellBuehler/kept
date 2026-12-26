package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

const (
	s3Timeout     = 60 * time.Second
	putPerMiB     = 10 * time.Second
	putTimeoutCap = 15 * time.Minute
	s3PageSize    = 1000
)

// bucket keeps blobs as objects of an S3-compatible service, signed with AWS
// Signature Version 4. Errors carry the operation and the S3 code only.
type bucket struct {
	c      S3Config
	prefix string
	base   *url.URL
	client *http.Client
	// Requests give up after timeout; lists ask for pageSize keys at a time.
	timeout  time.Duration
	pageSize int
}

func newS3(c S3Config) *bucket {
	b := &bucket{c: c, client: &http.Client{}, timeout: s3Timeout, pageSize: s3PageSize}
	if c.Prefix != "" {
		b.prefix = c.Prefix + "/"
	}
	endpoint := ClientEndpoint(c.Endpoint, c.Bucket, c.VirtualHosted)
	if endpoint == "" {
		host := "s3." + c.Region + ".amazonaws.com"
		if c.VirtualHosted {
			host = c.Bucket + "." + host
		}
		endpoint = "https://" + host
	}
	b.base, _ = url.Parse(endpoint)
	if !c.VirtualHosted {
		b.base.Path += "/" + c.Bucket
	}
	return b
}

// ClientEndpoint is the address requests go to for a configured endpoint: in
// virtual-hosted style the bucket is put in front of the host, so the setting is
// always the service's address without the bucket. "" (AWS) stays "".
func ClientEndpoint(endpoint, bucket string, virtualHosted bool) string {
	if endpoint == "" || !virtualHosted {
		return endpoint
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return endpoint
	}
	u.Host = bucket + "." + u.Host
	return strings.TrimRight(u.String(), "/")
}

// PutTimeout is the time a put gets: the base plus 10 s per started MiB of
// body, capped at 15 minutes (or the base, when that is longer).
func PutTimeout(bytes int64, base time.Duration) time.Duration {
	mib := time.Duration((bytes + 1<<20 - 1) >> 20)
	return min(max(base, putTimeoutCap), base+mib*putPerMiB)
}

type s3Error struct {
	op, code string
	status   int
}

func (e *s3Error) Error() string { return fmt.Sprintf("S3 %s failed (%s)", e.op, e.code) }

func s3Missing(err error) bool {
	var e *s3Error
	return errors.As(err, &e) && (e.code == "NoSuchKey" || e.code == "NotFound")
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i := range parts {
		parts[i] = strictEscape(parts[i])
	}
	return strings.Join(parts, "/")
}

// strictEscape leaves only the characters AWS leaves.
func strictEscape(s string) string {
	return strings.NewReplacer("!", "%21", "*", "%2A", "'", "%27", "(", "%28", ")", "%29").Replace(js.EncodeURIComponent(s))
}

func hmacSHA256(key []byte, text string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(text))
	return h.Sum(nil)
}

func (b *bucket) do(ctx context.Context, op, method, key string, query map[string]string, body []byte, contentType string, limit time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	path := escapePath(b.base.Path)
	if key != "" {
		path += "/" + escapePath(b.prefix+key)
	}
	if path == "" {
		path = "/"
	}
	pairs := []string{}
	for _, k := range jsonx.SortedKeys(query) {
		pairs = append(pairs, strictEscape(k)+"="+strictEscape(query[k]))
	}
	q := strings.Join(pairs, "&")
	target := b.base.Scheme + "://" + b.base.Host + path
	if q != "" {
		target += "?" + q
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("S3 %s failed", op)
	}
	now := time.Now().UTC()
	stamp, day := now.Format("20060102T150405Z"), now.Format("20060102")
	sum := sha256.Sum256(body)
	payload := hex.EncodeToString(sum[:])
	req.Header.Set("X-Amz-Date", stamp)
	req.Header.Set("X-Amz-Content-Sha256", payload)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	signed := "host;x-amz-content-sha256;x-amz-date"
	canonical := strings.Join([]string{method, path, q,
		"host:" + req.URL.Host + "\nx-amz-content-sha256:" + payload + "\nx-amz-date:" + stamp + "\n", signed, payload}, "\n")
	scope := day + "/" + b.c.Region + "/s3/aws4_request"
	digest := sha256.Sum256([]byte(canonical))
	k := hmacSHA256(hmacSHA256(hmacSHA256(hmacSHA256([]byte("AWS4"+b.c.SecretAccessKey), day), b.c.Region), "s3"), "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(k, "AWS4-HMAC-SHA256\n"+stamp+"\n"+scope+"\n"+hex.EncodeToString(digest[:])))
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+b.c.AccessKeyID+"/"+scope+", SignedHeaders="+signed+", Signature="+signature)

	res, err := b.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("S3 %s timed out", op)
		}
		// The transport's message names the address and key.
		return nil, fmt.Errorf("S3 %s failed (%s)", op, errs.Describe(errors.Unwrap(err)))
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, fmt.Errorf("S3 %s failed (reading the answer)", op)
	}
	if res.StatusCode/100 == 2 {
		return data, nil
	}
	var parsed struct{ Code string }
	code := ""
	if xml.Unmarshal(data, &parsed) == nil {
		code = parsed.Code
	}
	if code == "" {
		code = "UnknownError"
		if res.StatusCode == 404 {
			code = "NotFound"
		}
	}
	return nil, &s3Error{op, code, res.StatusCode}
}

func (b *bucket) Put(ctx context.Context, key string, data []byte, contentType string) error {
	if err := checkKey(key); err != nil {
		return err
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	_, err := b.do(ctx, "put", http.MethodPut, key, nil, data, contentType, PutTimeout(int64(len(data)), b.timeout))
	return err
}

// Get: only "no such key" means missing. Access denied (what S3 answers for a
// missing key when the credentials may not list) is an error.
func (b *bucket) Get(ctx context.Context, key string) ([]byte, error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	data, err := b.do(ctx, "get", http.MethodGet, key, nil, nil, "", b.timeout)
	if s3Missing(err) {
		return nil, nil
	}
	return data, err
}

func (b *bucket) Has(ctx context.Context, key string) (bool, error) {
	if err := checkKey(key); err != nil {
		return false, err
	}
	_, err := b.do(ctx, "has", http.MethodHead, key, nil, nil, "", b.timeout)
	if s3Missing(err) {
		return false, nil
	}
	return err == nil, err
}

func (b *bucket) Delete(ctx context.Context, key string) error {
	if err := checkKey(key); err != nil {
		return err
	}
	_, err := b.do(ctx, "delete", http.MethodDelete, key, nil, nil, "", b.timeout)
	if s3Missing(err) {
		return nil
	}
	return err
}

func (b *bucket) List(ctx context.Context, prefix string) ([]Info, error) {
	if err := checkPrefix(prefix); err != nil {
		return nil, err
	}
	out := []Info{}
	after := ""
	for {
		q := map[string]string{"list-type": "2", "max-keys": fmt.Sprint(b.pageSize), "prefix": b.prefix + prefix}
		if after != "" {
			q["start-after"] = after
		}
		data, err := b.do(ctx, "list", http.MethodGet, "", q, nil, "", b.timeout)
		if err != nil {
			return nil, err
		}
		var page struct {
			IsTruncated bool
			Contents    []struct {
				Key          string
				Size         int64
				LastModified string
			}
		}
		if err := xml.Unmarshal(data, &page); err != nil {
			return nil, errors.New("S3 list returned an unreadable answer")
		}
		for _, o := range page.Contents {
			// Folder markers made in a console end in a slash and are not blobs.
			if strings.HasSuffix(o.Key, "/") {
				continue
			}
			at, err := time.Parse(time.RFC3339, o.LastModified)
			if err != nil {
				return nil, errors.New("S3 list returned an object without a date")
			}
			out = append(out, Info{strings.TrimPrefix(o.Key, b.prefix), o.Size, at.UnixMilli()})
		}
		if !page.IsTruncated {
			break
		}
		if len(page.Contents) == 0 || page.Contents[len(page.Contents)-1].Key == after {
			return nil, errors.New("S3 list pagination did not advance")
		}
		after = page.Contents[len(page.Contents)-1].Key
	}
	slices.SortFunc(out, func(a, b Info) int { return strings.Compare(a.Key, b.Key) })
	return out, nil
}
