package imports

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/OrellBuehler/kept/server/internal/bg"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/manualmatch"
	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"imports/cache.clearParseCache":          ClearParseCache,
		"imports/cache.parseCacheSize":           ParseCacheSize,
		"imports/preview.anchoredBalanceAt":      AnchoredBalanceAt,
		"imports/preview.balanceWarningText":     BalanceWarningText,
		"imports/preview.buildPreview":           BuildPreview,
		"imports/confirm.confirmImport":          ConfirmImport,
		"imports/history.getImportImpact":        GetImportImpact,
		"imports/history.getImportImpacts":       GetImportImpacts,
		"imports/history.hasImportImpact":        HasImportImpact,
		"imports/history.listImports":            ListImports,
		"imports/history.listRecentImports":      ListRecentImports,
		"imports/history.undoImport":             UndoImport,
		"imports/manual-match.matchManual":       manualmatch.Match,
		"imports/manual-match.nameWords":         manualmatch.NameWords,
		"imports/mapping-context.guessProfile":   GuessProfile,
		"imports/mapping-context.mappingContext": GetMappingContext,
		"imports/pending.deletePending":          DeletePending,
		"imports/pending.deletePendingRow":       DeletePendingRow,
		"imports/pending.detectFormat":           DetectFormat,
		"imports/pending.getPendingMeta": func(ctx context.Context, userID, id string, now *int64) (PendingMeta, error) {
			return pendingMetaAt(ctx, userID, id, moment(now))
		},
		"imports/pending.pendingBlobKey": PendingBlobKey,
		"imports/pending.purgeExpired": func(ctx context.Context, now *int64) error {
			return PurgeExpired(ctx, moment(now))
		},
		"imports/pending.readPending": ReadPending,
		"imports/pending.startPendingSweep": func(ctx context.Context) {
			StartPendingSweep(ctx)
			bg.Drain(time.Second)
		},
		"imports/pending.storePending": StorePending,
		"imports/pending.sweepOrphanedPending": func(ctx context.Context, now *int64) (int, error) {
			return SweepOrphanedPending(ctx, moment(now))
		},
		"imports/profiles.getCsvProfile":        GetCsvProfile,
		"imports/profiles.listOtherCsvProfiles": ListOtherCsvProfiles,
		"imports/profiles.saveCsvProfile": func(ctx context.Context, userID, accountID, name string, profile json.RawMessage) (*SavedCsvProfile, error) {
			return SaveCsvProfile(ctx, userID, accountID, name, profile)
		},
	}, parity.Skip{
		"imports/cache.parseCacheSize @ parse cache > computes once per key and keeps at most 4 entries (LRU)":                                        "counts cache entries made by unrecorded calls with the test's own compute function",
		"imports/pending.deletePending @ pending uploads > treats a failing blob delete on cancel as success":                                         "the test made the blob delete fail",
		"imports/pending.purgeExpired @ purgeExpired > drops the row even when its blob cannot be deleted, leaving the blob to the orphan sweep":      "the test made the blob delete fail",
		"imports/pending.purgeExpired @ purgeExpired > still purges newer expired rows when the store's deletes always fail":                          "the test made the blob delete fail",
		"imports/pending.sweepOrphanedPending @ sweepOrphanedPending > keeps sweeping when one delete fails":                                          "the test made one blob delete fail",
		"imports/pending.storePending @ pending uploads > rethrows the insert error when removing the blob fails too":                                 "the test made the blob delete fail",
		"imports/confirm.confirmImport @ what the log keeps of everyday changes > records one entry per import and per undo, not one per transaction": "recorded without the upload's blob",
		"imports/confirm.confirmImport @ transfers > take the user's ledger lock > confirmImport and undoImport":                                      "recorded without the upload's blob",
		"imports/pending.storePending @ what the log keeps of everyday changes > records one entry per import and per undo, not one per transaction":  "recorded without the upload's blob",
		"imports/pending.storePending @ transfers > take the user's ledger lock > confirmImport and undoImport":                                       "recorded without the upload's blob",
	})
}

func moment(now *int64) int64 {
	if now != nil {
		return *now
	}
	return clock.Now().Ms()
}
