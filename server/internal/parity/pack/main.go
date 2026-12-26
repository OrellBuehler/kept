// Command pack turns the recorder's files into one SQLite file the replay reads:
//
//	go run ./internal/parity/pack <recorded dir> <corpus.db>
package main

import (
	"bufio"
	"compress/gzip"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"

	_ "modernc.org/sqlite"
)

var ids = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: pack <recorded dir> <corpus.db>")
	}
	if err := run(os.Args[1], os.Args[2]); err != nil {
		log.Fatal(err)
	}
}

func run(dir, out string) error {
	_ = os.Remove(out)
	db, err := sql.Open("sqlite", out)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, s := range []string{
		"PRAGMA journal_mode = OFF", "PRAGMA synchronous = OFF",
		"CREATE TABLE data(id TEXT PRIMARY KEY, body TEXT NOT NULL) WITHOUT ROWID",
		"CREATE TABLE cases(name TEXT NOT NULL, id TEXT NOT NULL, body TEXT NOT NULL)",
	} {
		if _, err := db.Exec(s); err != nil {
			return err
		}
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.jsonl.gz"))
	if err != nil {
		return err
	}
	n := 0
	for _, f := range files {
		if err := func() error {
			h, err := os.Open(f)
			if err != nil {
				return err
			}
			defer h.Close()
			z, err := gzip.NewReader(h)
			if err != nil {
				return err
			}
			lines := bufio.NewReaderSize(z, 1<<20)
			for {
				line, err := lines.ReadBytes('\n')
				if len(line) > 1 {
					var head struct {
						Kind, ID, Name string
						Data           json.RawMessage
					}
					if err := json.Unmarshal(line, &head); err != nil {
						return fmt.Errorf("%s: %w", f, err)
					}
					switch head.Kind {
					case "table", "blob":
						_, err := tx.Exec("INSERT OR IGNORE INTO data VALUES (?, ?)", head.ID, string(head.Data))
						if err != nil {
							return err
						}
					case "case":
						n++
						if _, err := tx.Exec("INSERT INTO cases VALUES (?, ?, ?)", ids.ReplaceAllString(head.Name, ":id"), head.ID, string(line)); err != nil {
							return err
						}
					}
				}
				if err != nil {
					return nil
				}
			}
		}(); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if _, err := db.Exec("CREATE INDEX by_name ON cases(name)"); err != nil {
		return err
	}
	fmt.Printf("%d cases from %d files\n", n, len(files))
	return nil
}
