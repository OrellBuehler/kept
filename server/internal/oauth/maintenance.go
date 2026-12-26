package oauth

import (
	"context"
	"sync"
	"time"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/jobs"
)

const (
	sweepEvery      = time.Hour
	sweepFirstAfter = 5 * time.Minute
)

// SweepOAuth is the hourly housekeeping: connections whose last usable token has
// lapsed are marked expired, expired tokens and old requests and codes are
// deleted, connections that ended long ago leave the settings page, and clients
// nobody connected through are dropped.
func SweepOAuth(ctx context.Context) error {
	now := clock.Now()
	if _, err := db.Update(ctx, "mcp_connections", db.Values{"expires_at": now},
		`revoked_at IS NULL AND (expires_at IS NULL OR expires_at > ?) AND NOT EXISTS
		(SELECT 1 FROM oauth_tokens t WHERE t.connection_id = mcp_connections.id AND t.expires_at > ? AND t.used_at IS NULL)`, now, now); err != nil {
		return err
	}
	if _, err := db.Delete(ctx, "oauth_tokens", "expires_at < ?", now.Add(-ExpiredTokenRetentionMs)); err != nil {
		return err
	}
	if err := SweepAuthorizations(ctx); err != nil {
		return err
	}
	ended := now.Add(-DeadConnectionRetentionMs)
	if _, err := db.Delete(ctx, "mcp_connections", "revoked_at < ? OR expires_at < ?", ended, ended); err != nil {
		return err
	}
	return SweepUnusedClients(ctx)
}

var sweep struct {
	sync.Mutex
	stop func()
}

// RegisterSweep starts the hourly sweep, once; the result stops it.
func RegisterSweep() (stop func()) {
	sweep.Lock()
	defer sweep.Unlock()
	if sweep.stop == nil {
		cancel := jobs.Ticker{Name: "oauth-sweep", Every: sweepEvery, FirstAfter: sweepFirstAfter, Run: SweepOAuth}.Start()
		sweep.stop = func() {
			sweep.Lock()
			defer sweep.Unlock()
			cancel()
			sweep.stop = nil
		}
	}
	return sweep.stop
}
