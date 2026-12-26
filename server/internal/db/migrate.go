package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/errs"
)

// The migrations are Drizzle's: the same files, the same history table and the
// same rule for what is pending, so a database can move between this server
// and the earlier one.
//
//go:embed migrations/sqlite/*.sql migrations/sqlite/meta/_journal.json
//go:embed migrations/postgres/*.sql migrations/postgres/meta/_journal.json
var migrationFiles embed.FS

type migration struct {
	when       int64
	hash       string
	statements []string
}

func readMigrations(dialect string) ([]migration, error) {
	raw, err := migrationFiles.ReadFile("migrations/" + dialect + "/meta/_journal.json")
	if err != nil {
		return nil, err
	}
	var journal struct {
		Entries []struct {
			When int64
			Tag  string
		}
	}
	if err := json.Unmarshal(raw, &journal); err != nil {
		return nil, err
	}
	out := make([]migration, 0, len(journal.Entries))
	for _, e := range journal.Entries {
		text, err := migrationFiles.ReadFile("migrations/" + dialect + "/" + e.Tag + ".sql")
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(text)
		out = append(out, migration{e.When, hex.EncodeToString(sum[:]), strings.Split(string(text), "--> statement-breakpoint")})
	}
	return out, nil
}

// Migrate applies the pending migrations. Runs at startup, before any query.
func (d *DB) Migrate(ctx context.Context) error {
	if d.Config.Postgres {
		return d.migratePostgres(ctx)
	}
	c, err := d.rw.Conn(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	if _, err := c.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS "__drizzle_migrations" (
				id SERIAL PRIMARY KEY,
				hash text NOT NULL,
				created_at numeric
			)`); err != nil {
		return err
	}
	if _, err := c.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	if err := applyMigrations(ctx, c, "sqlite", `"__drizzle_migrations"`, "?", "?"); err != nil {
		_, rb := c.ExecContext(ctx, "ROLLBACK")
		return errors.Join(err, rb)
	}
	_, err = c.ExecContext(ctx, "COMMIT")
	return err
}

func applyMigrations(ctx context.Context, c interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, dialect, table, p1, p2 string) error {
	all, err := readMigrations(dialect)
	if err != nil {
		return err
	}
	var last sql.NullInt64
	err = c.QueryRowContext(ctx, "SELECT created_at FROM "+table+" ORDER BY created_at DESC LIMIT 1").Scan(&last)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	for _, m := range all {
		if last.Valid && last.Int64 >= m.when {
			continue
		}
		for _, s := range m.statements {
			if _, err := c.ExecContext(ctx, s); err != nil {
				return fmt.Errorf("migration %d: %w", m.when, err)
			}
		}
		if _, err := c.ExecContext(ctx, `INSERT INTO `+table+` ("hash", "created_at") VALUES (`+p1+`, `+p2+`)`, m.hash, m.when); err != nil {
			return err
		}
	}
	return nil
}

const migrationLockTimeoutMs = 300_000

func (d *DB) migratePostgres(ctx context.Context) error {
	side, err := d.SideConnection("-migrate", 1)
	if err != nil {
		return err
	}
	defer side.Close()
	tx, err := side.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var version int
	if err := tx.QueryRowContext(ctx, "select current_setting('server_version_num')::int").Scan(&version); err != nil {
		return err
	}
	if d.Config.TransactionTimeoutMs > 0 && version < 170000 {
		return errors.New("PostgreSQL 17 or newer is required, or set KEPT_DB_TRANSACTION_TIMEOUT_MS=0")
	}
	if _, err := tx.ExecContext(ctx, "select set_config('lock_timeout', $1, true)", fmt.Sprintf("%dms", migrationLockTimeoutMs)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "select pg_advisory_xact_lock(hashtextextended($1, 0))", "kept:migrate"); err != nil {
		if errs.SQLState(err) == "55P03" {
			return fmt.Errorf("Timed out after %dms waiting for another instance to finish its database migrations; if none is running, check for a stuck transaction holding the migration lock", migrationLockTimeoutMs)
		}
		return err
	}
	for _, s := range []string{
		"select set_config('lock_timeout', '0', true)",
		`CREATE SCHEMA IF NOT EXISTS "drizzle"`,
		`CREATE TABLE IF NOT EXISTS "drizzle"."__drizzle_migrations" (
				id SERIAL PRIMARY KEY,
				hash text NOT NULL,
				created_at bigint
			)`,
	} {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return err
		}
	}
	if err := applyMigrations(ctx, tx, "postgres", `"drizzle"."__drizzle_migrations"`, "$1", "$2"); err != nil {
		return err
	}
	return tx.Commit()
}
