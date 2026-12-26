// Package jobs runs scheduled work on one instance at a time.
package jobs

import (
	"context"
	"database/sql"
	"log"
	"sync"
	"time"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/bg"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
)

const (
	lockPrefix = "kept:job:"
	// One connection per job lock held at the same time.
	lockPoolMax = 4
)

var (
	mu    sync.Mutex
	locks *sql.DB
)

func lockPool() (*sql.DB, error) {
	mu.Lock()
	defer mu.Unlock()
	if locks == nil {
		pool, err := db.Current().SideConnection("-jobs", lockPoolMax)
		if err != nil {
			return nil, err
		}
		locks = pool
	}
	return locks, nil
}

// RunExclusive runs fn unless another instance is already running the job, and
// reports whether it ran. With SQLite there is only one instance. On PostgreSQL
// the lock is a transaction-scoped advisory lock on a connection of its own.
func RunExclusive(ctx context.Context, name string, fn func(ctx context.Context) error) (bool, error) {
	if !db.IsPostgres() {
		return true, fn(ctx)
	}
	pool, err := lockPool()
	if err != nil {
		return false, err
	}
	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	// A server-side idle timeout would drop the lock while fn works on other connections.
	if _, err := tx.ExecContext(ctx, "set local idle_in_transaction_session_timeout = 0"); err != nil {
		return false, err
	}
	var locked bool
	if err := tx.QueryRowContext(ctx, "select pg_try_advisory_xact_lock(hashtextextended($1, 0))", lockPrefix+name).Scan(&locked); err != nil || !locked {
		return false, err
	}
	return true, fn(ctx)
}

// CloseLocks closes the lock connections, on shutdown after the jobs have stopped.
func CloseLocks() error {
	mu.Lock()
	defer mu.Unlock()
	if locks == nil {
		return nil
	}
	err := locks.Close()
	locks = nil
	return err
}

type Ticker struct {
	// Name of the job in logs and in its lock key.
	Name       string
	Every      time.Duration
	FirstAfter time.Duration
	Run        func(ctx context.Context) error
}

// Start runs the job after FirstAfter and then every interval, never
// overlapping itself. A failing run is logged by code only. The result stops
// the timer; a run already going on finishes.
func (t Ticker) Start() (stop func()) {
	done := make(chan struct{})
	var once sync.Once
	var running sync.Mutex
	tick := func() {
		if !running.TryLock() {
			return
		}
		bg.Go(context.Background(), func(ctx context.Context) error {
			defer running.Unlock()
			// Scheduled work is the system's.
			ctx = audit.AsSystem(ctx, t.Name)
			if _, err := RunExclusive(ctx, t.Name, t.Run); err != nil {
				log.Printf("%s tick failed: %s", t.Name, errs.Describe(err))
			}
			return nil
		})
	}
	go func() {
		first := time.NewTimer(t.FirstAfter)
		every := time.NewTicker(t.Every)
		defer first.Stop()
		defer every.Stop()
		for {
			select {
			case <-done:
				return
			case <-first.C:
				tick()
			case <-every.C:
				tick()
			}
		}
	}()
	return func() { once.Do(func() { close(done) }) }
}
