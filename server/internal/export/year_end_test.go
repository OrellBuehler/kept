package export

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/storage"
)

func TestYearEndFolder(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(db.Config{Path: filepath.Join(t.TempDir(), "kept.db"), TransactionTimeoutMs: 60_000})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	db.Use(d)
	store := storage.NewMemory()
	storage.Use(store)

	user, err := db.Insert(ctx, "users", db.Values{"username": "alice", "password_hash": "x", "role": "member"})
	if err != nil {
		t.Fatal(err)
	}
	added := db.Instant(1_750_000_000_000)
	bill := func(creditor, date, content string) {
		t.Helper()
		// The folder lists the bills in the order they were added.
		added++
		values := db.Values{"user_id": user, "kind": "invoice", "creditor_name": creditor, "currency": "CHF",
			"issue_date": date, "tax_year": 2025, "created_at": added}
		if content != "" {
			document, err := bills.StorePDF(ctx, user, []byte("%PDF-"+content), "scan.pdf")
			if err != nil {
				t.Fatal(err)
			}
			values["document_id"] = document.ID
		}
		if _, err := db.Insert(ctx, "bills", values); err != nil {
			t.Fatal(err)
		}
	}
	bill("Steueramt Zürich", "2025-03-01", "first")
	bill("Steueramt Zürich", "2025-03-01", "second")
	bill("No file", "2025-04-01", "")
	bill("Lost", "2025-05-01", "lost")
	bill("Large", "2025-06-01", strings.Repeat("x", 2<<20))
	key, err := db.Value[string](ctx, "SELECT d.storage_key FROM documents d JOIN bills b ON b.document_id = d.id WHERE b.creditor_name = 'Lost'")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx, "documents/"+key); err != nil {
		t.Fatal(err)
	}

	folder, err := YearEndFolder(ctx, user, 2025, YearEndOptions{Today: "2025-07-01", MaxDocumentBytes: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	if folder.FileName != "kept-year-end-2025-2025-07-01.zip" {
		t.Errorf("file name %s", folder.FileName)
	}
	var out bytes.Buffer
	if err := folder.Write(&out); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	var order []string
	for _, f := range archive.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name], order = string(data), append(order, f.Name)
	}
	want := []string{"tax-payments-2025.pdf", "deductions-2025.pdf", "deductions-2025.csv", "balances-2025-07-01.csv",
		"pillar-3a-2025.csv", "documents/2025-03-01 Steueramt Zürich.pdf", "documents/2025-03-01 Steueramt Zürich (2).pdf", "README.txt"}
	if !slices.Equal(order, want) {
		t.Fatalf("files %q of %q", order, slices.Collect(maps.Keys(files)))
	}
	if files[want[6]] != "%PDF-second" {
		t.Errorf("document %q", files[want[6]])
	}
	readme := strings.Join([]string{
		"Year-end folder 2025",
		"Made by Kept on 2025-07-01.",
		"",
		"In this folder",
		"- tax-payments-2025.pdf: tax payments and what the tax office counted",
		"- deductions-2025.pdf: deductions by type",
		"- deductions-2025.csv: the deductions, one row per payment or part of a split payment",
		"- balances-2025-07-01.csv: the balance of each account on 2025-07-01",
		"- pillar-3a-2025.csv: contributions to pillar 3a",
		"- documents: 2 from bills for tax payments or deductions",
		"",
		"Notes",
		"- 2025 is not over: balances are as of 2025-07-01.",
		"",
		"Missing: these documents could not be read",
		"- documents/2025-05-01 Lost.pdf",
		"",
		"Missing: the folder holds at most 1 MB of documents",
		"- documents/2025-06-01 Large.pdf",
		"",
		"Bills without a document in Kept",
		"- 2025-04-01 No file",
		"",
	}, "\r\n")
	if files["README.txt"] != readme {
		t.Errorf("README:\n%s", files["README.txt"])
	}
}
