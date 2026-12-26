package bills

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/OrellBuehler/kept/server/internal/bg"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/jobs"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/storage"
)

const (
	MaxDocumentBytes = 20 * 1024 * 1024
	PDFMime          = "application/pdf"
)

// DocumentMeta is a stored file. StorageKey is only filled where the file itself is read.
type DocumentMeta struct {
	ID         string  `json:"id"`
	FileName   string  `json:"fileName"`
	MimeType   string  `json:"mimeType"`
	Size       int64   `json:"size"`
	Sha256     string  `json:"sha256"`
	Source     string  `json:"source"`
	CreatedAt  int64   `json:"createdAt"`
	StorageKey *string `json:"storageKey,omitempty"`
}

type documentRow struct {
	ID         string     `db:"id"`
	FileName   string     `db:"file_name"`
	MimeType   string     `db:"mime_type"`
	Size       int64      `db:"size"`
	Sha256     string     `db:"sha256"`
	Source     string     `db:"source"`
	CreatedAt  db.Instant `db:"created_at"`
	StorageKey string     `db:"storage_key"`
}

func (r documentRow) meta() DocumentMeta {
	m := DocumentMeta{r.ID, r.FileName, r.MimeType, r.Size, r.Sha256, r.Source, r.CreatedAt.Ms(), nil}
	if r.StorageKey != "" {
		m.StorageKey = &r.StorageKey
	}
	return m
}

// findDocument is the document matching a condition, nil for none; its storage
// key is only read when asked for.
func findDocument(ctx context.Context, withKey bool, condition string, args ...any) (*DocumentMeta, error) {
	columns := metaColumns
	if withKey {
		columns += ", storage_key"
	}
	row, err := db.First[documentRow](ctx, "SELECT "+columns+" FROM documents WHERE "+condition+" LIMIT 1", args...)
	if row == nil {
		return nil, err
	}
	return new(row.meta()), nil
}

const metaColumns = "id, file_name, mime_type, size, sha256, source, created_at"

// Blob key of a document; storage_key (<userId>/<id>) is what the documents table keeps.
const blobPrefix = "documents/"

const (
	// DocumentOrphanGrace: a blob younger than this is never swept, its row may not be written yet.
	DocumentOrphanGrace          = 24 * time.Hour
	orphanSweepInterval          = time.Hour
	orphanBatch                  = 500
	ownerLookupChunk             = 200
	maxConsecutiveDeleteFailures = 20
)

var (
	sweepMu         sync.Mutex
	lastOrphanSweep int64
)

// SweepOrphanedDocuments removes blobs below documents/ that no row owns:
// leftovers of deleted users, failed deletes and failed uploads. It deletes at
// most limit blobs per run; the rest follow on the next run. A failed delete is
// logged and retried later. The optional arguments are now in epoch
// milliseconds and the limit.
func SweepOrphanedDocuments(ctx context.Context, nowAndLimit ...int64) (int, error) {
	now, limit := db.Now().Ms(), orphanBatch
	if len(nowAndLimit) > 0 {
		now = nowAndLimit[0]
	}
	if len(nowAndLimit) > 1 {
		limit = int(nowAndLimit[1])
	}
	store, err := storage.Get()
	if err != nil {
		return 0, err
	}
	blobs, err := store.List(ctx, blobPrefix)
	if err != nil {
		return 0, err
	}
	var old []string
	for _, b := range blobs {
		if now-b.ModifiedAt > DocumentOrphanGrace.Milliseconds() {
			old = append(old, b.Key)
		}
	}
	var orphans []string
	for _, chunk := range db.Chunks(old, ownerLookupChunk) {
		keys := make([]string, len(chunk))
		for i, k := range chunk {
			keys[i] = strings.TrimPrefix(k, blobPrefix)
		}
		owned, err := db.All[string](ctx, "SELECT storage_key FROM documents WHERE storage_key IN (?)", keys)
		if err != nil {
			return 0, err
		}
		for _, k := range chunk {
			if !slices.Contains(owned, strings.TrimPrefix(k, blobPrefix)) {
				orphans = append(orphans, k)
			}
		}
		if len(orphans) >= limit {
			break
		}
	}
	removed, failures := 0, 0
	for _, key := range orphans[:min(len(orphans), max(0, limit))] {
		if err := store.Delete(ctx, key); err != nil {
			log.Printf("document orphan delete failed: %s", errs.Describe(err))
			if failures++; failures >= maxConsecutiveDeleteFailures {
				log.Printf("document orphan sweep stopped after %d consecutive delete failures", failures)
				break
			}
			continue
		}
		removed++
		failures = 0
	}
	return removed, nil
}

func maintainDocuments(ctx context.Context, now int64) {
	sweepMu.Lock()
	if now-lastOrphanSweep < orphanSweepInterval.Milliseconds() {
		sweepMu.Unlock()
		return
	}
	lastOrphanSweep = now
	sweepMu.Unlock()
	_, err := jobs.RunExclusive(ctx, "document orphan sweep", func(ctx context.Context) error {
		_, err := SweepOrphanedDocuments(ctx, now)
		return err
	})
	if err != nil {
		// Housekeeping must not fail an upload; the next upload retries.
		sweepMu.Lock()
		lastOrphanSweep = 0
		sweepMu.Unlock()
		log.Printf("document orphan sweep failed: %s", errs.Describe(err))
	}
}

func detachMaintenance(ctx context.Context) {
	now := db.Now().Ms()
	bg.Go(ctx, func(ctx context.Context) error {
		maintainDocuments(ctx, now)
		return nil
	})
}

// StartDocumentSweep does the housekeeping at startup, detached, so shutdown
// drains it. Failures are logged and retried by the next upload. There is
// nothing to stop.
func StartDocumentSweep() (stop func()) {
	detachMaintenance(context.Background())
	return func() {}
}

// DeleteDocumentBlobsOf deletes every blob of a user, for use after the user
// (and with it the document rows) is gone. Returns the number removed; a
// failing delete is returned after the remaining blobs were attempted.
func DeleteDocumentBlobsOf(ctx context.Context, userID string) (int, error) {
	store, err := storage.Get()
	if err != nil {
		return 0, err
	}
	blobs, err := store.List(ctx, blobPrefix+userID+"/")
	if err != nil {
		return 0, err
	}
	removed := 0
	var failure error
	for _, b := range blobs {
		if err := store.Delete(ctx, b.Key); err != nil {
			if failure == nil {
				failure = err
			}
			continue
		}
		removed++
	}
	if failure != nil {
		return 0, failure
	}
	return removed, nil
}

var (
	pathSeparator = regexp.MustCompile(`[\\/]`)
	unsafeInName  = regexp.MustCompile(`[\x00-\x1f\x7f"]`)
)

// SanitizeFileName is the name without a path or control characters;
// "document.pdf" or the given fallback when nothing is left.
func SanitizeFileName(input string, fallback ...string) string {
	parts := pathSeparator.Split(input, -1)
	name := js.Head(js.Trim(unsafeInName.ReplaceAllString(parts[len(parts)-1], "")), 200)
	if name == "" || name == "." || name == ".." {
		if len(fallback) > 0 {
			return fallback[0]
		}
		return "document.pdf"
	}
	return name
}

func HasPDFMagic(data []byte) bool {
	i := 0
	for i < len(data) && i < 64 && (data[i] == ' ' || data[i] == '\t' || data[i] == '\n' || data[i] == '\r') {
		i++
	}
	return strings.HasPrefix(string(data[i:min(len(data), i+5)]), "%PDF-")
}

func findBySha256(ctx context.Context, userID, sum string) (*DocumentMeta, error) {
	return findDocument(ctx, true, "user_id = ? AND sha256 = ?", userID, sum)
}

// receiptFileName always ends the way the content does, whatever the upload said.
func receiptFileName(input, mimeType string) string {
	extension := FileExtensions[mimeType]
	name := SanitizeFileName(input, "receipt"+extension)
	if ExtensionMatches(name, mimeType) {
		return name
	}
	return js.Head(name, 200-len(extension)) + extension
}

// StorePDF stores an uploaded bill for the user. The content decides whether it
// is one, not the declared type.
func StorePDF(ctx context.Context, userID string, data []byte, fileName string) (DocumentMeta, error) {
	if err := checkSize(data); err != nil {
		return DocumentMeta{}, err
	}
	if !HasPDFMagic(data) {
		return DocumentMeta{}, errs.ForField(errs.Invalid, "The file is not a PDF.", "file")
	}
	return storeDocument(ctx, userID, data, SanitizeFileName(fileName), PDFMime, "upload")
}

// StoreReceipt stores an uploaded receipt: a PDF or a photo.
func StoreReceipt(ctx context.Context, userID string, data []byte, fileName string) (DocumentMeta, error) {
	if err := checkSize(data); err != nil {
		return DocumentMeta{}, err
	}
	mimeType, err := SniffReceiptType(data)
	if err != nil {
		return DocumentMeta{}, err
	}
	return storeDocument(ctx, userID, data, receiptFileName(fileName, mimeType), mimeType, "upload")
}

// StoreFromIntegration stores a file as an integration describes it.
func StoreFromIntegration(ctx context.Context, userID string, data []byte, fileName, mimeType string) (DocumentMeta, error) {
	if err := checkSize(data); err != nil {
		return DocumentMeta{}, err
	}
	return storeDocument(ctx, userID, data, SanitizeFileName(fileName), mimeType, "integration")
}

func checkSize(data []byte) error {
	if len(data) == 0 {
		return errs.ForField(errs.Invalid, "The file is empty.", "file")
	}
	if len(data) > MaxDocumentBytes {
		return errs.ForField(errs.Invalid, fmt.Sprintf("The file is larger than %d MB.", MaxDocumentBytes/(1024*1024)), "file")
	}
	return nil
}

// storeDocument keeps identical content (same sha256) once per user.
func storeDocument(ctx context.Context, userID string, data []byte, name, mimeType, source string) (DocumentMeta, error) {
	var none DocumentMeta
	detachMaintenance(ctx)
	hash := sha256.Sum256(data)
	sum := hex.EncodeToString(hash[:])
	store, err := storage.Get()
	if err != nil {
		return none, err
	}
	existing, err := findBySha256(ctx, userID, sum)
	if err != nil {
		return none, err
	}
	if existing != nil {
		key := blobPrefix + *existing.StorageKey
		restored := false
		has, err := store.Has(ctx, key)
		if err != nil {
			return none, err
		}
		if !has {
			if err := store.Put(ctx, key, data, mimeType); err != nil {
				return none, err
			}
			restored = true
		}
		// A concurrent delete may have removed the row while we waited for the store.
		still, err := findBySha256(ctx, userID, sum)
		if err != nil {
			return none, err
		}
		if still != nil && still.ID == existing.ID {
			return *existing, nil
		}
		if restored {
			if err := store.Delete(ctx, key); err != nil {
				return none, err
			}
		}
		if still != nil {
			return *still, nil
		}
		// Gone: fall through and store it as a new document.
	}

	id := db.ID()
	storageKey := userID + "/" + id
	key := blobPrefix + storageKey
	if err := store.Put(ctx, key, data, mimeType); err != nil {
		return none, err
	}
	row, err := db.InsertRow[documentRow](ctx, "documents", db.Values{
		"id": id, "user_id": userID, "file_name": name, "mime_type": mimeType,
		"size": len(data), "sha256": sum, "storage_key": storageKey, "source": source,
	})
	if err != nil {
		if cleanup := store.Delete(ctx, key); cleanup != nil {
			// The sweep reclaims the blob; the insert error below is the one to report.
			log.Printf("could not remove blob after failed insert: %s", errs.Describe(cleanup))
		}
		// A concurrent upload of the same content won the unique (user, sha256) index.
		if errs.IsUniqueViolation(err) {
			if winner, findErr := findBySha256(ctx, userID, sum); findErr != nil {
				return none, findErr
			} else if winner != nil {
				return *winner, nil
			}
		}
		return none, err
	}
	stored := row.meta()
	stored.StorageKey = nil
	return stored, nil
}

func GetDocumentMeta(ctx context.Context, userID, id string) (DocumentMeta, error) {
	row, err := findDocument(ctx, false, "user_id = ? AND id = ?", userID, id)
	if err != nil {
		return DocumentMeta{}, err
	}
	if row == nil {
		return DocumentMeta{}, errs.NotFound("Document")
	}
	return *row, nil
}

type Document struct {
	Meta  DocumentMeta `json:"meta"`
	Bytes []byte       `json:"bytes"`
}

func ReadDocument(ctx context.Context, userID, id string) (Document, error) {
	var none Document
	row, err := findDocument(ctx, true, "user_id = ? AND id = ?", userID, id)
	if err != nil {
		return none, err
	}
	if row == nil {
		return none, errs.NotFound("Document")
	}
	store, err := storage.Get()
	if err != nil {
		return none, err
	}
	data, err := store.Get(ctx, blobPrefix+*row.StorageKey)
	if err != nil {
		return none, err
	}
	if data == nil {
		return none, errs.NotFound("Document file")
	}
	return Document{*row, data}, nil
}

// DeleteDocument removes the file and the row; bills that referenced it keep
// working without a document.
func DeleteDocument(ctx context.Context, userID, id string) error {
	ok, err := DeleteDocumentWhere(ctx, userID, id, "")
	if err == nil && !ok {
		return errs.NotFound("Document")
	}
	return err
}

// DeleteDocumentWhere deletes the row, then its file, only if the condition (SQL
// on documents, "" for none) still holds when the delete runs. A reference check
// passed as the condition is part of the same statement, so a bill attached
// since the caller looked keeps its document. False when there is no such
// document or the condition failed.
func DeleteDocumentWhere(ctx context.Context, userID, id, condition string, args ...any) (bool, error) {
	q := "DELETE FROM documents WHERE user_id = ? AND id = ?"
	if condition != "" {
		q += " AND " + condition
	}
	keys, err := db.All[string](ctx, q+" RETURNING storage_key", append([]any{userID, id}, args...)...)
	if err != nil || len(keys) == 0 {
		return false, err
	}
	// The file goes only once the row is gone for good.
	db.AfterCommit(ctx, func(ctx context.Context) {
		store, err := storage.Get()
		if err == nil {
			err = store.Delete(ctx, blobPrefix+keys[0])
		}
		if err != nil {
			// The row is gone, so the delete succeeded for the user; the sweep reclaims the blob.
			log.Printf("could not delete document blob: %s", errs.Describe(err))
		}
	})
	return true, nil
}
