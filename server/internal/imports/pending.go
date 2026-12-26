package imports

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"regexp"
	"strings"
	"sync"

	"github.com/OrellBuehler/kept/server/internal/bg"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/crypto"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/importers"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/storage"
)

const (
	MaxUploadBytes = 20 * 1024 * 1024
	// PendingTTL is in milliseconds.
	PendingTTL     = 2 * 60 * 60 * 1000
	PurgeBatchSize = 50

	blobPrefix          = "pending-imports/"
	orphanSweepInterval = PendingTTL
)

var pendingID = regexp.MustCompile(`^[A-Za-z0-9_-]{32}$`)

// PendingMeta describes an upload that waits to be imported. Instants are epoch
// milliseconds; the upload is gone after ExpiresAt.
type PendingMeta struct {
	ID        string `json:"id"`
	UserID    string `json:"userId"`
	AccountID string `json:"accountId"`
	FileName  string `json:"fileName"`
	Format    string `json:"format"`
	Size      int64  `json:"size"`
	Sha256    string `json:"sha256"`
	CreatedAt int64  `json:"createdAt"`
	ExpiresAt int64  `json:"expiresAt"`
}

func toMeta(row model.PendingImport) PendingMeta {
	return PendingMeta{
		ID: row.ID, UserID: row.UserID, AccountID: row.AccountID, FileName: row.FileName, Format: row.Format,
		Size: row.Size, Sha256: row.Sha256, CreatedAt: row.CreatedAt.Ms(), ExpiresAt: row.ExpiresAt.Ms(),
	}
}

func PendingBlobKey(userID, id string) string { return blobPrefix + userID + "/" + id }

// checkID: a malformed id can never exist, so it is not found without a query.
func checkID(id string) error {
	if !pendingID.MatchString(id) {
		return errs.NotFound("Upload")
	}
	return nil
}

func cleanFileName(name string) string {
	base := name[strings.LastIndexAny(name, `\/`)+1:]
	cleaned := js.Trim(strings.Map(func(r rune) rune {
		if r <= 0x1f || r == 0x7f {
			return -1
		}
		return r
	}, base))
	if cleaned = js.Head(cleaned, 200); cleaned != "" {
		return cleaned
	}
	return "upload"
}

var (
	swiftStart = regexp.MustCompile(`\{4:[\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]*:20:`)
	camtType   = regexp.MustCompile(`(?i)camt\.(053|054)\b`)
)

// An MT940 message starts with its first field `:20:`, optionally behind SWIFT
// block headers and a byte order mark.
func looksLikeMt940(head string) bool {
	text := strings.TrimLeftFunc(strings.TrimPrefix(head, "\ufeff"), js.IsSpace)
	if strings.HasPrefix(text, "{") {
		return swiftStart.MatchString(text)
	}
	return strings.HasPrefix(text, ":20:")
}

// DetectFormat goes by the content, never by the extension: camt.053 and
// camt.054 XML, MT940 text, xlsx (zip) and any other text (csv).
func DetectFormat(data []byte) (string, error) {
	if len(data) == 0 {
		return "", errs.ForField(errs.Invalid, "The file is empty.", "file")
	}
	if len(data) >= 4 && string(data[:4]) == "PK\x03\x04" {
		return "xlsx", nil
	}
	utf16 := len(data) >= 2 && (data[0] == 0xff && data[1] == 0xfe || data[0] == 0xfe && data[1] == 0xff)
	var text string
	if utf16 {
		var err error
		if text, err = importers.DecodeText(data[:min(len(data), 8192)]); err != nil {
			return "", err
		}
	} else {
		text = importers.DecodeUTF8(data[:min(len(data), 4096)])
		if head := strings.TrimLeftFunc(text, js.IsSpace); strings.HasPrefix(head, "<") {
			if camt := camtType.FindStringSubmatch(head); camt != nil {
				return "camt" + camt[1], nil
			}
			return "", errs.ForField(errs.Invalid, "This XML file is not a camt.053 statement or camt.054 notification (other message types such as pain are not supported).", "file")
		}
	}
	if looksLikeMt940(text) {
		return "mt940", nil
	}
	return "csv", nil
}

// PurgeExpired removes expired uploads (row and blob) of all users, at most one
// batch per call. A blob that cannot be removed is logged and left to
// SweepOrphanedPending; its row goes regardless, so failing blobs cannot fill
// the batch forever.
func PurgeExpired(ctx context.Context, now int64) error {
	expired, err := db.All[model.PendingImport](ctx, "SELECT "+db.Cols[model.PendingImport]("")+
		" FROM pending_imports WHERE expires_at < ? ORDER BY expires_at LIMIT ?", db.Instant(now), PurgeBatchSize)
	if err != nil {
		return err
	}
	store, err := storage.Get()
	if err != nil {
		return err
	}
	for _, row := range expired {
		if err := store.Delete(ctx, PendingBlobKey(row.UserID, row.ID)); err != nil {
			log.Printf("could not delete expired pending import %s: %s", row.ID, errs.Describe(err))
		}
		if _, err := db.Delete(ctx, "pending_imports", "id = ?", row.ID); err != nil {
			return err
		}
	}
	return nil
}

// SweepOrphanedPending removes blobs below pending-imports/ that no row owns:
// leftovers of deleted users or accounts, failed uploads and files of the old
// sidecar layout. A blob younger than the TTL is never touched, as its row may
// not be written yet.
func SweepOrphanedPending(ctx context.Context, now int64) (int, error) {
	store, err := storage.Get()
	if err != nil {
		return 0, err
	}
	blobs, err := store.List(ctx, blobPrefix)
	if err != nil {
		return 0, err
	}
	var orphans []string
	for _, blob := range blobs {
		if now-blob.ModifiedAt <= PendingTTL {
			continue
		}
		userID, id, found := strings.Cut(strings.TrimPrefix(blob.Key, blobPrefix), "/")
		owned := false
		if found && pendingID.MatchString(id) {
			row, err := db.First[string](ctx, "SELECT id FROM pending_imports WHERE id = ? AND user_id = ? LIMIT 1", id, userID)
			if err != nil {
				return 0, err
			}
			owned = row != nil
		}
		if !owned {
			orphans = append(orphans, blob.Key)
		}
	}
	removed := 0
	for _, key := range orphans {
		if err := store.Delete(ctx, key); err != nil {
			log.Printf("pending import orphan delete failed: %s", errs.Describe(err))
			continue
		}
		removed++
	}
	return removed, nil
}

var housekeeping struct {
	sync.Mutex
	running         bool
	lastOrphanSweep int64
}

// maintainInBackground keeps housekeeping off the upload path; failures are
// logged and retried by the next upload.
func maintainInBackground(ctx context.Context, now int64) {
	housekeeping.Lock()
	defer housekeeping.Unlock()
	if housekeeping.running {
		return
	}
	housekeeping.running = true
	bg.Go(ctx, func(ctx context.Context) error {
		err := maintain(ctx, now)
		housekeeping.Lock()
		defer housekeeping.Unlock()
		housekeeping.running = false
		if err != nil {
			housekeeping.lastOrphanSweep = 0
			log.Printf("pending import cleanup failed: %s", errs.Describe(err))
		}
		return nil
	})
}

func maintain(ctx context.Context, now int64) error {
	if err := PurgeExpired(ctx, now); err != nil {
		return err
	}
	housekeeping.Lock()
	due := now-housekeeping.lastOrphanSweep >= orphanSweepInterval
	if due {
		housekeeping.lastOrphanSweep = now
	}
	housekeeping.Unlock()
	if !due {
		return nil
	}
	_, err := SweepOrphanedPending(ctx, now)
	return err
}

// StartPendingSweep is the housekeeping at startup.
func StartPendingSweep(ctx context.Context) {
	maintainInBackground(ctx, clock.Now().Ms())
}

// NewUpload is a file to keep until it is imported.
type NewUpload struct {
	AccountID string `json:"accountId"`
	FileName  string `json:"fileName"`
	Bytes     []byte `json:"bytes"`
}

func tooLarge() error {
	return errs.ForField(errs.Invalid, fmt.Sprintf("The file is larger than %d MB.", MaxUploadBytes/1024/1024), "file")
}

func StorePending(ctx context.Context, userID string, input NewUpload) (PendingMeta, error) {
	var none PendingMeta
	if len(input.Bytes) > MaxUploadBytes {
		return none, tooLarge()
	}
	format, err := DetectFormat(input.Bytes)
	if err != nil {
		return none, err
	}
	now := clock.Now().Ms()
	maintainInBackground(ctx, now)
	id := crypto.Token(24)
	key := PendingBlobKey(userID, id)
	store, err := storage.Get()
	if err != nil {
		return none, err
	}
	if err := store.Put(ctx, key, input.Bytes, ""); err != nil {
		return none, err
	}
	sum := sha256.Sum256(input.Bytes)
	meta := PendingMeta{
		ID: id, UserID: userID, AccountID: input.AccountID, FileName: cleanFileName(input.FileName), Format: format,
		Size: int64(len(input.Bytes)), Sha256: hex.EncodeToString(sum[:]), CreatedAt: now, ExpiresAt: now + PendingTTL,
	}
	_, err = db.Insert(ctx, "pending_imports", db.Values{
		"id": meta.ID, "user_id": meta.UserID, "account_id": meta.AccountID, "file_name": meta.FileName,
		"format": meta.Format, "size": meta.Size, "sha256": meta.Sha256,
		"created_at": db.Instant(meta.CreatedAt), "expires_at": db.Instant(meta.ExpiresAt),
	})
	if err != nil {
		if cleanup := store.Delete(ctx, key); cleanup != nil {
			// The orphan sweep reclaims the blob; the insert error is the one to report.
			log.Printf("could not remove the file of a failed upload: %s", errs.Describe(cleanup))
		}
		return none, err
	}
	return meta, nil
}

// GetPendingMeta describes a pending upload; not found when missing, expired or not owned.
func GetPendingMeta(ctx context.Context, userID, id string) (PendingMeta, error) {
	return pendingMetaAt(ctx, userID, id, clock.Now().Ms())
}

func pendingMetaAt(ctx context.Context, userID, id string, now int64) (PendingMeta, error) {
	var none PendingMeta
	if err := checkID(id); err != nil {
		return none, err
	}
	row, err := db.First[model.PendingImport](ctx, "SELECT "+db.Cols[model.PendingImport]("")+
		" FROM pending_imports WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
	if err != nil {
		return none, err
	}
	if row == nil || row.ExpiresAt.Ms() < now {
		return none, errs.NotFound("Upload")
	}
	return toMeta(*row), nil
}

// PendingFile is a pending upload with its content.
type PendingFile struct {
	Meta  PendingMeta `json:"meta"`
	Bytes []byte      `json:"bytes"`
}

func ReadPending(ctx context.Context, userID, id string) (PendingFile, error) {
	var none PendingFile
	meta, err := GetPendingMeta(ctx, userID, id)
	if err != nil {
		return none, err
	}
	store, err := storage.Get()
	if err != nil {
		return none, err
	}
	data, err := store.Get(ctx, PendingBlobKey(userID, meta.ID))
	if err != nil {
		return none, err
	}
	if data == nil {
		return none, errs.NotFound("Upload")
	}
	return PendingFile{Meta: meta, Bytes: data}, nil
}

// DeletePendingRow deletes the row only; false when this user has no such
// upload. Follow with DeletePendingBlob.
func DeletePendingRow(ctx context.Context, userID, id string) (bool, error) {
	account, err := DeletePendingRowReturningAccount(ctx, userID, id)
	return account != nil, err
}

// DeletePendingRowReturningAccount is for the transaction that confirms an
// import: it returns the upload's account, or nil when the upload is gone.
func DeletePendingRowReturningAccount(ctx context.Context, userID, id string) (*string, error) {
	if err := checkID(id); err != nil {
		return nil, err
	}
	return db.First[string](ctx, "DELETE FROM pending_imports WHERE user_id = ? AND id = ? RETURNING account_id", userID, id)
}

func DeletePendingBlob(ctx context.Context, userID, id string) error {
	if err := checkID(id); err != nil {
		return err
	}
	store, err := storage.Get()
	if err != nil {
		return err
	}
	return store.Delete(ctx, PendingBlobKey(userID, id))
}

// DeletePending removes the upload; not found when it does not exist for this user.
func DeletePending(ctx context.Context, userID, id string) error {
	removed, err := DeletePendingRow(ctx, userID, id)
	if err != nil {
		return err
	}
	if !removed {
		return errs.NotFound("Upload")
	}
	if err := DeletePendingBlob(ctx, userID, id); err != nil {
		// The row is gone, so the cancel succeeded; the orphan sweep removes the file.
		log.Printf("could not delete pending import file %s: %s", id, errs.Describe(err))
	}
	return nil
}
