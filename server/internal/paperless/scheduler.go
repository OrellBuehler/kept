package paperless

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/events"
	"github.com/OrellBuehler/kept/server/internal/jobs"
)

const (
	catchUpInterval = 30 * time.Minute
	catchUpJitter   = time.Minute
	firstRunDelay   = time.Minute
)

// RunCatchUp makes one pass over every enabled connection: new and changed
// documents, report uploads still processing, bills whose values drifted from
// Paperless. A connection that is already syncing is skipped.
func RunCatchUp(ctx context.Context, jitter time.Duration) error {
	rows, err := listEnabledConnections(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if IsSyncing(row.UserID) {
			continue
		}
		if err := clock.WaitRandom(ctx, jitter); err != nil {
			return err
		}
		result, err := SyncConnection(ctx, row.UserID)
		if err == nil && result.Error == nil {
			if _, err = ResolvePendingUploads(ctx, row.UserID); err == nil {
				_, err = PushAllLinked(ctx, row.UserID)
			}
		}
		if err != nil {
			log.Printf("paperless catch-up failed %s", errorCode(err))
		}
	}
	return nil
}

var (
	startMu sync.Mutex
	stop    func()
)

// Start wires the integration into the app: bill changes are pushed to Paperless
// and the periodic catch-up sync runs. Starting twice does nothing more.
func Start() (stopAll func()) {
	startMu.Lock()
	defer startMu.Unlock()
	if stop != nil {
		return stop
	}
	unsubscribe := events.OnBillChanged(func(ctx context.Context, userID, billID string) error {
		PushBillSafely(ctx, userID, billID)
		return nil
	})
	stopTicker := jobs.Ticker{Name: "paperless sync", Every: catchUpInterval, FirstAfter: firstRunDelay,
		Run: func(ctx context.Context) error { return RunCatchUp(ctx, catchUpJitter) }}.Start()
	stop = func() {
		startMu.Lock()
		defer startMu.Unlock()
		unsubscribe()
		stopTicker()
		stop = nil
	}
	return stop
}
