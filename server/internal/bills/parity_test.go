package bills

import (
	"context"
	"net/url"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/parity"
	"github.com/OrellBuehler/kept/server/internal/qrbill"
)

type on struct {
	Today string `json:"today"`
}

func TestParity(t *testing.T) {
	var stopSweep func()
	parity.Run(t, parity.Funcs{
		"bills/allocations.allocate":            Allocate,
		"bills/allocations.allocateFromInput":   AllocateFromInput,
		"bills/allocations.listBillAllocations": ListAllocations,

		"bills/bills.attachDocument": AttachDocument,
		"bills/bills.billsLock": func(userID string) map[string]string {
			return map[string]string{"lock": locks.Bills(userID)}
		},
		"bills/bills.createBill":             Create,
		"bills/bills.deleteBill":             Delete,
		"bills/bills.deleteDocumentIfUnused": DeleteDocumentIfUnused,
		"bills/bills.getBill":                Get,
		"bills/bills.listBills":              List,
		"bills/bills.setBillCancelled":       SetCancelled,
		"bills/bills.setBillExtraction":      SetExtraction,
		"bills/bills.setCreditorAddress": func(ctx context.Context, userID, id string, address Address) (bool, error) {
			return SetCreditorAddress(ctx, userID, id, address, func(View) bool { return false })
		},
		"bills/bills.sweepUnreferencedDocuments": SweepUnreferencedDocuments,
		"bills/bills.updateBill":                 Update,

		"bills/candidates.candidateTransactions": CandidateTransactions,
		"bills/dates.todayLocal": func(now ...int64) string {
			if len(now) > 0 {
				return TodayLocal(db.Instant(now[0]))
			}
			return TodayLocal(db.Now())
		},

		"bills/documents.deleteDocument":        DeleteDocument,
		"bills/documents.deleteDocumentBlobsOf": DeleteDocumentBlobsOf,
		"bills/documents.deleteDocumentWhere": func(ctx context.Context, userID, id string) (bool, error) {
			return DeleteDocumentWhere(ctx, userID, id, "")
		},
		"bills/documents.getDocumentMeta":    GetDocumentMeta,
		"bills/documents.hasPdfMagic":        HasPDFMagic,
		"bills/documents.readDocument":       ReadDocument,
		"bills/documents.sanitizeFileName":   SanitizeFileName,
		"bills/documents.startDocumentSweep": func() { StartDocumentSweep() },
		"bills/documents.storeDocument": func(ctx context.Context, userID string, data []byte, fileName, mimeType, source, accept string) (DocumentMeta, error) {
			switch {
			case source == "integration":
				return StoreFromIntegration(ctx, userID, data, fileName, mimeType)
			case accept == "receipt":
				return StoreReceipt(ctx, userID, data, fileName)
			}
			return StorePDF(ctx, userID, data, fileName)
		},
		"bills/documents.sweepOrphanedDocuments": SweepOrphanedDocuments,

		"bills/draft.billFromExtraction":        FromExtraction,
		"bills/extraction.clearExtractionCache": ClearExtractionCache,
		"bills/extraction.draftForDocument":     DraftForDocument,

		"bills/held-documents.registerHeldDocumentSweep": func() { stopSweep = StartHeldDocumentSweep() },
		"bills/held-documents.sweepHeldDocuments":        SweepHeldDocuments,
		"bills/held-documents.sweepAbandonedDocuments":   SweepAbandonedDocuments,
		"bills/file-types.extensionMatches":              ExtensionMatches,
		"bills/file-types.sniffReceiptType":              SniffReceiptType,
		"bills/held-documents.unregisterHeldDocumentSweep": func() {
			if stopSweep != nil {
				stopSweep()
			}
		},

		"bills/list.filterBills":        Filter,
		"bills/list.paginateBills":      Paginate,
		"bills/list.parseBillListQuery": func(q url.Values) ListQuery { return ParseListQuery(q) },

		"bills/matching.autoConfirmable":     AutoConfirmable,
		"bills/matching.billDirectionAmount": DirectionAmount,
		"bills/matching.computeBillStatus": func(bill MatchBill, a []Allocation) StatusResult {
			return ComputeStatus(bill, a)
		},
		"bills/matching.isOverdue": func(bill MatchBill, status, today string) bool {
			return IsOverdue(bill.DueDate, status, today)
		},
		"bills/matching.suggestMatches":    SuggestMatches,
		"bills/matching.unallocatedAmount": UnallocatedAmount,
		"bills/matching.validateAllocation": func(b MatchBill, tx MatchTransaction, amount int64, a []Allocation) *string {
			if p := ValidateAllocation(b, tx, amount, a); p != "" {
				return &p
			}
			return nil
		},

		"bills/status.billView": func(ctx context.Context, userID, id string, o on) (WithStatus, error) {
			return ViewOf(ctx, userID, id, o.Today)
		},
		"bills/status.billViews": func(ctx context.Context, userID string, o on) ([]WithStatus, error) {
			return Views(ctx, userID, o.Today)
		},
		"bills/status.daysBetween": DaysBetween,
		"bills/status.groupBills":  func(views []WithStatus, o on) Groups { return Group(views, o.Today) },

		"bills/suggestions.dismissSuggestion": DismissSuggestion,
		"bills/suggestions.getSuggestions":    GetSuggestions,
		"bills/suggestions.listDismissed":     ListDismissed,
		"bills/suggestions.removeAllocation":  RemoveAllocation,
		"bills/suggestions.runAutoMatching": func(ctx context.Context, userID string) (AutoMatchResult, error) {
			return RunAutoMatching(ctx, userID, nil)
		},
		"bills/suggestions.undismissSuggestion": UndismissSuggestion,
		"bills/suggestions.writeAutoMatches":    WriteAutoMatches,

		"lib/bill-slips.slipsWarning": qrbill.SlipsWarning,
	}, parity.Skip{
		"bills/bills.createBill @ check-then-write > does not turn other database failures into the duplicate message":                                 "the test forces a database failure inside the insert",
		"bills/bills.listBills @ scheduler > runs on a timer and can be stopped #2":                                                                    "a race of the recorder: a running paperless sync timer updates its connection row during the call",
		"bills/bills.sweepUnreferencedDocuments @ documents > a sweep does not delete a document attached after it selected the stale ones":            "the test spies on the database to attach a bill between the sweep's select and delete",
		"bills/documents.deleteDocument @ document blob cleanup > deleting a document succeeds and logs when the blob cannot be removed":               "the test stubs the store so that the delete fails",
		"bills/documents.sweepOrphanedDocuments @ document blob cleanup > sweepOrphanedDocuments > stops after 20 consecutive delete failures":         "the test stubs the store so that every delete fails",
		"bills/documents.sweepOrphanedDocuments @ document blob cleanup > sweepOrphanedDocuments > logs a failed delete and continues":                 "the test stubs the store so that one delete fails",
		"bills/documents.storeDocument @ documents > re-inserts a document that was deleted while its dedupe hit was being checked #2":                 "the test stubs the store to delete the row during the dedupe check",
		"bills/documents.storeDocument @ document blob cleanup > keeps the original error when the insert fails and the cleanup fails too":             "the test stubs the store so that the cleanup after a failed insert fails",
		"bills/documents.readDocument @ documents stored by earlier versions > stay readable at the same path with the default storage configuration":  "the test reads from its own directory on disk, whose files are not recorded",
		"bills/documents.storeDocument @ documents stored by earlier versions > stay readable at the same path with the default storage configuration": "the test writes to its own directory on disk, whose files are not recorded",
		"bills/documents.storeDocument @ check-then-write > deletes an unreferenced upload but keeps one a bill references, atomically":                "the test writes to the default store on disk, whose files are not recorded",
	})
}
