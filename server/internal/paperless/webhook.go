package paperless

import (
	"context"
	"encoding/json"
	"log"
	"math"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/OrellBuehler/kept/server/internal/bg"
	"github.com/OrellBuehler/kept/server/internal/js"
)

const (
	SecretHeader = "x-kept-secret"
	// Wrong-secret attempts per connection and minute before answering 429.
	failedPerMinute = 20
	// A generous cap for valid deliveries (a bulk import of many documents).
	validPerMinute = 600
)

// RetryDelays are the waits before re-checking a document that is not visible
// yet (Paperless may fire before commit).
var RetryDelays = []time.Duration{5 * time.Second, 15 * time.Second, 45 * time.Second}

var (
	webhookMu      sync.Mutex
	failures       = map[string][]int64{}
	accepted       = map[string][]int64{}
	webhookPending = map[string]chan struct{}{}
)

// ResetWebhookState forgets the rate limits and pending jobs. Tests only.
func ResetWebhookState() {
	webhookMu.Lock()
	defer webhookMu.Unlock()
	clear(failures)
	clear(accepted)
	clear(webhookPending)
}

func recent(m map[string][]int64, key string, now int64) []int64 {
	m[key] = slices.DeleteFunc(m[key], func(t int64) bool { return now-t >= 60_000 })
	return m[key]
}

// WebhookOutcome is the status to answer with; Done is closed when the sync
// started by an accepted delivery has finished.
type WebhookOutcome struct {
	Status int
	Done   <-chan struct{}
}

func runJob(ctx context.Context, userID string, documentID int64) error {
	for attempt := 0; ; attempt++ {
		result, err := SyncConnection(ctx, userID, SyncOptions{DocumentIDs: []int64{documentID}})
		if err != nil {
			return err
		}
		retry := slices.Contains(result.Missing, documentID) ||
			result.Error != nil && slices.Contains([]string{"network", "server", "busy", "tls"}, *result.Error)
		if !retry || attempt >= len(RetryDelays) {
			return nil
		}
		time.Sleep(RetryDelays[attempt])
	}
}

var numericID = regexp.MustCompile(`^\d{1,12}$`)

// documentID reads the announced id. Paperless renders every placeholder as a
// string, so numeric strings are accepted too.
func documentID(body []byte) (int64, bool) {
	var v struct {
		DocumentID any `json:"document_id"`
	}
	if !json.Valid(body) || json.Unmarshal(body, &v) != nil {
		return 0, false
	}
	switch x := v.DocumentID.(type) {
	case float64:
		return int64(x), x > 0 && x == math.Trunc(x) && x <= 1<<53-1
	case string:
		s := js.Trim(x)
		n, err := strconv.ParseInt(s, 10, 64)
		return n, numericID.MatchString(s) && err == nil && n > 0
	}
	return 0, false
}

// HandleWebhook authenticates a workflow webhook delivery and starts a
// background sync of the announced document. The payload is only a hint: the
// document is fetched from Paperless with the stored token. Duplicate deliveries
// for a document that is already being handled share one job.
func HandleWebhook(ctx context.Context, token, secret string, body []byte) (WebhookOutcome, error) {
	row, err := GetConnectionByWebhookToken(ctx, token)
	if err != nil {
		return WebhookOutcome{}, err
	}
	if row == nil || !row.Enabled {
		return WebhookOutcome{Status: 404}, nil
	}
	now := time.Now().UnixMilli()
	webhookMu.Lock()
	defer webhookMu.Unlock()
	failed := recent(failures, row.ID, now)
	if len(failed) >= failedPerMinute {
		return WebhookOutcome{Status: 429}, nil
	}
	if secret == "" || !SecretMatches(row, secret) {
		failures[row.ID] = append(failed, now)
		return WebhookOutcome{Status: 401}, nil
	}
	ok := recent(accepted, row.ID, now)
	if len(ok) >= validPerMinute {
		return WebhookOutcome{Status: 429}, nil
	}
	accepted[row.ID] = append(ok, now)
	id, valid := documentID(body)
	if !valid {
		return WebhookOutcome{Status: 400}, nil
	}

	key := row.ID + ":" + strconv.FormatInt(id, 10)
	done := webhookPending[key]
	if done == nil {
		done = make(chan struct{})
		webhookPending[key] = done
		userID := row.UserID
		bg.Go(ctx, func(ctx context.Context) error {
			defer func() {
				webhookMu.Lock()
				delete(webhookPending, key)
				webhookMu.Unlock()
				close(done)
			}()
			if err := runJob(ctx, userID, id); err != nil {
				log.Printf("paperless webhook sync failed %s", errorCode(err))
			}
			return nil
		})
	}
	return WebhookOutcome{Status: 202, Done: done}, nil
}
