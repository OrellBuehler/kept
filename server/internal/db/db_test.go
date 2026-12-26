package db_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/db"
	_ "github.com/OrellBuehler/kept/server/internal/model"
)

func open(t *testing.T, path string) *db.DB {
	t.Helper()
	d, err := db.Open(db.Config{Path: path, TransactionTimeoutMs: 60_000})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	db.Use(d)
	t.Cleanup(func() { d.Close() })
	return d
}

func TestMigrationsAreDrizzles(t *testing.T) {
	root := "../../../drizzle"
	if _, err := os.Stat(root); err != nil {
		t.Skip("the TypeScript server's migrations are gone")
	}
	for _, dialect := range []string{"sqlite", "postgres"} {
		theirs, _ := filepath.Glob(filepath.Join(root, dialect, "*.sql"))
		theirs = append(theirs, filepath.Join(root, dialect, "meta/_journal.json"))
		for _, f := range theirs {
			rel, _ := filepath.Rel(root, f)
			want, _ := os.ReadFile(f)
			got, err := os.ReadFile(filepath.Join("migrations", rel))
			if err != nil || string(got) != string(want) {
				t.Errorf("%s differs from drizzle/%s: copy it again", rel, rel)
			}
		}
	}
}

func TestEveryColumnIsKnown(t *testing.T) {
	d := open(t, ":memory:")
	rows, err := d.Raw().Query(`select name from sqlite_master where type = 'table' and name not like 'sqlite_%' and name <> '__drizzle_migrations'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var table string
		_ = rows.Scan(&table)
		if _, ok := db.Tables()[table]; !ok {
			t.Errorf("table %s is not in the model: run server/parity/schema.ts", table)
		}
	}
	rows.Close()
	for table, cols := range db.Tables() {
		rows, err := d.Raw().Query(`select name from pragma_table_info(?)`, table)
		if err != nil {
			t.Fatal(err)
		}
		have := map[string]bool{}
		for rows.Next() {
			var n string
			_ = rows.Scan(&n)
			have[n] = true
		}
		rows.Close()
		if len(have) != len(cols) {
			t.Errorf("%s has %d columns, the model %d", table, len(have), len(cols))
		}
		for _, c := range cols {
			if !have[c.Name] {
				t.Errorf("%s.%s is not in the database", table, c.Name)
			}
		}
	}
}

func user(ctx context.Context, name string) error {
	_, err := db.Insert(ctx, "users", db.Values{"username": name, "password_hash": "x", "role": "member"})
	return err
}

func TestTransactions(t *testing.T) {
	for name, path := range map[string]string{"memory": ":memory:", "file": filepath.Join(t.TempDir(), "a", "kept.db")} {
		t.Run(name, func(t *testing.T) {
			open(t, path)
			ctx := context.Background()
			var events []string
			boom := errors.New("boom")
			err := db.Tx(ctx, func(ctx context.Context) error {
				db.AfterCommit(ctx, func(context.Context) { events = append(events, "outer") })
				if err := user(ctx, "a"); err != nil {
					return err
				}
				if err := db.Tx(ctx, func(ctx context.Context) error {
					db.AfterCommit(ctx, func(context.Context) { events = append(events, "inner") })
					if err := user(ctx, "b"); err != nil {
						return err
					}
					return boom
				}); !errors.Is(err, boom) {
					t.Fatalf("inner: %v", err)
				}
				n, err := db.Value[int](ctx, "SELECT count(*) FROM users")
				if n != 1 || err != nil {
					t.Fatalf("inside: %d %v", n, err)
				}
				return user(ctx, "c")
			})
			if err != nil {
				t.Fatal(err)
			}
			names, err := db.All[string](ctx, "SELECT username FROM users WHERE username IN (?) ORDER BY username", []string{"a", "b", "c"})
			if err != nil || len(names) != 2 || names[1] != "c" {
				t.Fatalf("%v %v", names, err)
			}
			if len(events) != 1 || events[0] != "outer" {
				t.Fatalf("hooks: %v", events)
			}
			if err := db.Tx(ctx, func(ctx context.Context) error { _ = user(ctx, "d"); return boom }); !errors.Is(err, boom) {
				t.Fatal(err)
			}
			n, _ := db.Value[int](ctx, "SELECT count(*) FROM users")
			if n != 2 {
				t.Fatalf("after rollback: %d", n)
			}
		})
	}
}

var _ = sql.ErrNoRows
