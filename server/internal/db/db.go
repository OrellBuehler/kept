// Package db is the one way to the database: SQLite or PostgreSQL behind the
// same functions. Queries are written once, with ? placeholders and portable
// SQL. The open transaction travels in the context, so every function that
// takes one joins it.
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite" // the SQLite driver

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/errs"
)

const gateTimeout = 30 * time.Second

// DB is an open database. On SQLite one connection writes and a few read; on
// PostgreSQL both are the same pool.
type DB struct {
	Config Config
	rw, ro *sql.DB
}

var (
	currentMu sync.RWMutex
	current   *DB
)

// Use makes d the process-wide database and returns the one it replaces, nil if there was none.
func Use(d *DB) (previous *DB) {
	currentMu.Lock()
	previous, current = current, d
	currentMu.Unlock()
	if d != nil {
		clock.Postgres.Store(d.Config.Postgres)
	}
	return previous
}

func Current() *DB {
	currentMu.RLock()
	defer currentMu.RUnlock()
	if current == nil {
		panic("db: no database is open")
	}
	return current
}

func IsPostgres() bool { return clock.Postgres.Load() }

func Open(c Config) (*DB, error) {
	if c.Postgres {
		return openPostgres(c)
	}
	memory := c.Path == ":memory:"
	dsn := func(extra string) string {
		target := "file::memory:"
		if !memory {
			target = "file:" + (&url.URL{Path: c.Path}).EscapedPath()
		}
		return target + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)" + extra
	}
	if !memory {
		if err := os.MkdirAll(filepath.Dir(c.Path), 0o777); err != nil {
			return nil, err
		}
	}
	journal := "&_pragma=journal_mode(WAL)"
	if memory {
		journal = ""
	}
	rw, err := sql.Open("sqlite", dsn(journal+"&_txlock=immediate"))
	if err != nil {
		return nil, err
	}
	rw.SetMaxOpenConns(1)
	rw.SetConnMaxLifetime(0)
	rw.SetConnMaxIdleTime(0)
	if err := rw.Ping(); err != nil {
		return nil, err
	}
	d := &DB{Config: c, rw: rw, ro: rw}
	if !memory {
		ro, err := sql.Open("sqlite", dsn("&_pragma=query_only(1)"))
		if err != nil {
			return nil, err
		}
		ro.SetMaxOpenConns(4)
		ro.SetMaxIdleConns(1)
		d.ro = ro
	}
	return d, nil
}

func postgresConfig(c Config, suffix string) (*pgx.ConnConfig, error) {
	pc, err := pgx.ParseConfig(c.URL)
	if err != nil {
		// The parse error can quote the URL, which holds the password.
		return nil, errors.New("DATABASE_URL cannot be used to connect to PostgreSQL")
	}
	name := c.ApplicationName + suffix
	pc.RuntimeParams["application_name"] = name[:min(len(name), 63)]
	if c.StatementTimeoutMs > 0 {
		pc.RuntimeParams["statement_timeout"] = fmt.Sprint(c.StatementTimeoutMs)
	}
	if c.TransactionTimeoutMs > 0 {
		pc.RuntimeParams["transaction_timeout"] = fmt.Sprint(c.TransactionTimeoutMs)
	}
	if !c.Prepare {
		pc.DefaultQueryExecMode = pgx.QueryExecModeExec
	}
	return pc, nil
}

func openPostgres(c Config) (*DB, error) {
	pc, err := postgresConfig(c, "")
	if err != nil {
		return nil, err
	}
	pool := stdlib.OpenDB(*pc)
	pool.SetMaxOpenConns(c.PoolMax)
	pool.SetMaxIdleConns(min(c.PoolMax, 2))
	pool.SetConnMaxIdleTime(5 * time.Minute)
	return &DB{Config: c, rw: pool, ro: pool}, nil
}

// SideConnection opens a small pool of its own without timeouts, for the
// migration run and for job locks. PostgreSQL only.
func (d *DB) SideConnection(suffix string, max int) (*sql.DB, error) {
	c := d.Config
	c.StatementTimeoutMs, c.TransactionTimeoutMs = 0, 0
	pc, err := postgresConfig(c, suffix)
	if err != nil {
		return nil, err
	}
	pool := stdlib.OpenDB(*pc)
	pool.SetMaxOpenConns(max)
	pool.SetMaxIdleConns(1)
	return pool, nil
}

func (d *DB) Close() error {
	var err error
	if d.ro != d.rw {
		err = d.ro.Close()
	}
	return errors.Join(err, d.rw.Close())
}

// Raw is the writing connection pool, for backups and migrations.
func (d *DB) Raw() *sql.DB { return d.rw }

// ---- transactions -------------------------------------------------------------

type txKey struct{}

type hook func(ctx context.Context)

type txState struct {
	tx       *sql.Tx
	readOnly bool
	lockKey  string
	done     bool
	mu       sync.Mutex
	points   int
}

type frame struct {
	*txState
	hooks *[]hook
}

func frameOf(ctx context.Context) *frame {
	f, _ := ctx.Value(txKey{}).(*frame)
	if f != nil && f.done {
		return nil
	}
	return f
}

// InTx reports whether ctx carries an open transaction.
func InTx(ctx context.Context) bool { return frameOf(ctx) != nil }

// Outside returns ctx without its transaction, for work that must not join it.
func Outside(ctx context.Context) context.Context {
	return context.WithValue(ctx, txKey{}, (*frame)(nil))
}

const maxAttempts = 3

// Tx runs fn in a transaction: it commits when fn returns nil and rolls back
// otherwise. Inside another transaction it is a savepoint. Keep the body to
// database work (no network or file I/O); side effects belong in AfterCommit.
// On PostgreSQL a deadlock runs fn again, so it must be safe to repeat.
func Tx(ctx context.Context, fn func(ctx context.Context) error) error {
	return TxLock(ctx, "", fn)
}

// TxLock is Tx holding a cross-row invariant exclusively. SQLite runs one write
// transaction at a time anyway; PostgreSQL takes an advisory lock on key. One
// transaction takes one key.
func TxLock(ctx context.Context, key string, fn func(ctx context.Context) error) error {
	if f := frameOf(ctx); f != nil {
		if f.readOnly {
			return errors.New("a transaction cannot start inside ReadSnapshot")
		}
		return savepoint(ctx, f, key, fn)
	}
	for attempt := 1; ; attempt++ {
		err := topLevel(ctx, key, false, fn)
		if err == nil || !errs.IsRetryableConflict(err) {
			if err != nil && errs.IsForeignKeyViolation(err) {
				// A parent deleted by a concurrent transaction fails the insert here.
				log.Printf("foreign key violation reported as a conflict: %s", errs.Describe(err))
				return errs.ChangedMeanwhile()
			}
			return err
		}
		if attempt >= maxAttempts {
			log.Printf("transaction gave up after %d attempts: %s", attempt, errs.Describe(err))
			return errs.ChangedMeanwhile()
		}
		log.Printf("transaction attempt %d hit a deadlock or serialization failure; retrying: %s", attempt, errs.Describe(err))
		time.Sleep(10*time.Millisecond + clock.Random(time.Duration(40*attempt)*time.Millisecond))
	}
}

// TxValue is Tx for a body with a result.
func TxValue[T any](ctx context.Context, key string, fn func(ctx context.Context) (T, error)) (T, error) {
	var out T
	err := TxLock(ctx, key, func(ctx context.Context) error {
		v, err := fn(ctx)
		if err == nil {
			out = v
		}
		return err
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return out, nil
}

// ReadSnapshot runs fn against one consistent view, for reads that issue
// several queries and must add up. It cannot write.
func ReadSnapshot(ctx context.Context, fn func(ctx context.Context) error) error {
	if frameOf(ctx) != nil {
		return fn(ctx)
	}
	return topLevel(ctx, "", true, fn)
}

func ReadSnapshotValue[T any](ctx context.Context, fn func(ctx context.Context) (T, error)) (T, error) {
	var out T
	err := ReadSnapshot(ctx, func(ctx context.Context) (err error) {
		out, err = fn(ctx)
		return err
	})
	return out, err
}

func topLevel(ctx context.Context, key string, snapshot bool, fn func(ctx context.Context) error) (err error) {
	d := Current()
	limit := time.Duration(d.Config.TransactionTimeoutMs) * time.Millisecond
	txCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if limit > 0 {
		var stop context.CancelFunc
		txCtx, stop = context.WithTimeout(txCtx, limit+500*time.Millisecond)
		defer stop()
	}
	pool := d.rw
	opts := &sql.TxOptions{}
	if snapshot {
		pool = d.ro
		if d.Config.Postgres {
			opts.Isolation, opts.ReadOnly = sql.LevelRepeatableRead, true
		}
	} else if d.Config.Postgres {
		opts.Isolation = sql.LevelReadCommitted
	}
	tx, err := begin(txCtx, pool, opts)
	if err != nil {
		return err
	}
	var hooks []hook
	state := &txState{tx: tx, readOnly: snapshot}
	f := &frame{state, &hooks}
	finished := false
	defer func() {
		if !finished { // fn panicked
			state.done = true
			_ = tx.Rollback()
		}
	}()
	if key != "" {
		err = f.lock(txCtx, key)
	}
	if err == nil {
		err = fn(context.WithValue(txCtx, txKey{}, f))
	}
	finished = true
	state.mu.Lock()
	state.done = true
	state.mu.Unlock()
	if err != nil {
		if rb := tx.Rollback(); rb != nil && !errors.Is(rb, sql.ErrTxDone) {
			log.Printf("transaction rollback failed: %s", errs.Describe(rb))
		}
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	for _, h := range hooks {
		h(Outside(ctx))
	}
	return nil
}

func begin(ctx context.Context, pool *sql.DB, opts *sql.TxOptions) (*sql.Tx, error) {
	// The wait for a connection is bounded; the transaction itself lives as
	// long as ctx, so the bound cannot be a deadline on it.
	type result struct {
		tx  *sql.Tx
		err error
	}
	waitCtx, cancel := context.WithCancel(ctx)
	done := make(chan result, 1)
	go func() {
		tx, err := pool.BeginTx(waitCtx, opts)
		done <- result{tx, err}
	}()
	timer := time.NewTimer(gateTimeout)
	defer timer.Stop()
	select {
	case r := <-done:
		if r.err != nil {
			cancel()
		} else {
			context.AfterFunc(ctx, cancel)
		}
		return r.tx, r.err
	case <-timer.C:
		cancel()
		if r := <-done; r.tx != nil {
			_ = r.tx.Rollback()
		}
		log.Printf("waiting for a database connection timed out after %s", gateTimeout)
		return nil, errs.New(errs.Conflict, "The database is busy. Try again in a moment.")
	}
}

func (f *frame) lock(ctx context.Context, key string) error {
	if f.lockKey != "" && f.lockKey != key {
		return errors.New("A transaction must not take two different lock keys")
	}
	f.lockKey = key
	if !IsPostgres() {
		return nil
	}
	_, err := f.tx.ExecContext(ctx, "select pg_advisory_xact_lock(hashtextextended($1, 0))", "kept:tx:"+key)
	if errs.SQLState(err) == "57014" {
		return errs.New(errs.Conflict, "Another change to the same data is still in progress. Try again in a moment.")
	}
	return err
}

func savepoint(ctx context.Context, parent *frame, key string, fn func(ctx context.Context) error) error {
	parent.mu.Lock()
	parent.points++
	name := fmt.Sprintf("kept_sp_%d", parent.points)
	parent.mu.Unlock()
	if _, err := parent.tx.ExecContext(ctx, "SAVEPOINT "+name); err != nil {
		return err
	}
	var hooks []hook
	f := &frame{parent.txState, &hooks}
	var err error
	if key != "" {
		err = f.lock(ctx, key)
	}
	if err == nil {
		err = fn(context.WithValue(ctx, txKey{}, f))
	}
	if err != nil {
		if _, rb := parent.tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+name); rb != nil {
			log.Printf("savepoint rollback failed: %s", errs.Describe(rb))
			return err
		}
		if _, rb := parent.tx.ExecContext(ctx, "RELEASE SAVEPOINT "+name); rb != nil {
			log.Printf("savepoint rollback failed: %s", errs.Describe(rb))
		}
		return err
	}
	if _, err := parent.tx.ExecContext(ctx, "RELEASE SAVEPOINT "+name); err != nil {
		return err
	}
	parent.mu.Lock()
	*parent.hooks = append(*parent.hooks, hooks...)
	parent.mu.Unlock()
	return nil
}

// AfterCommit runs h once the surrounding transaction has committed, and drops
// it when that rolls back. Outside a transaction it runs at once. Keep hooks
// short; long work belongs in a bg.Go the hook starts.
func AfterCommit(ctx context.Context, h func(ctx context.Context)) {
	f := frameOf(ctx)
	if f == nil {
		h(ctx)
		return
	}
	f.mu.Lock()
	*f.hooks = append(*f.hooks, h)
	f.mu.Unlock()
}
