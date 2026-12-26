package imports

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/OrellBuehler/kept/server/internal/bg"
	"github.com/OrellBuehler/kept/server/internal/clock"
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
		"imports/manual-match.matchManual":       MatchManual,
		"imports/manual-match.nameWords":         NameWords,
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
		"5TnzFZ5t5JmsF2Wi3Ba-UxLI": "counts cache entries made by unrecorded calls with the test's own compute function",
		"qpYLbeJ7yNeTd0-TLDCvb31G": "the test made the blob delete fail",
		"b9yDZme14VO2SIq1OGKWGQRc": "the test made the blob delete fail",
		"JU1Adk9O9pdLy2Qcg84ycVjU": "the test made the blob delete fail",
		"HylYbjhX2onHSmw89trnFYs5": "the test made the blob delete fail",
		"fh4rkfc1Cih3ZkfCu6raVJ2T": "the test made one blob delete fail",
		"8o2DRO-fyoOjKT9G0Ma_7OcM": "the test made the blob delete fail",
		"iGX7VhnMhDNqHp5SL7mVtNlL": "recorded without the upload's blob",
		"ultkb_vgE5jDtE2jb3JEFGY7": "recorded without the upload's blob",
		"g0S9HtDUNroRXKdDROUepGzP": "recorded without the upload's blob",
		"hd-oKAEfnnNQqFkURhy2pcXx": "recorded without the upload's blob",
	})
}

func moment(now *int64) int64 {
	if now != nil {
		return *now
	}
	return clock.Now().Ms()
}
