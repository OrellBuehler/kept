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
		"bills/bills.createBill":                 Create,
		"bills/bills.deleteBill":                 Delete,
		"bills/bills.deleteDocumentIfUnused":     DeleteDocumentIfUnused,
		"bills/bills.getBill":                    Get,
		"bills/bills.listBills":                  List,
		"bills/bills.setBillCancelled":           SetCancelled,
		"bills/bills.setBillExtraction":          SetExtraction,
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
		"bills/documents.getDocumentMeta":        GetDocumentMeta,
		"bills/documents.hasPdfMagic":            HasPDFMagic,
		"bills/documents.readDocument":           ReadDocument,
		"bills/documents.sanitizeFileName":       SanitizeFileName,
		"bills/documents.startDocumentSweep":     func() { StartDocumentSweep() },
		"bills/documents.storeDocument":          StoreDocument,
		"bills/documents.sweepOrphanedDocuments": SweepOrphanedDocuments,

		"bills/draft.billFromExtraction":        FromExtraction,
		"bills/extraction.clearExtractionCache": ClearExtractionCache,
		"bills/extraction.draftForDocument":     DraftForDocument,

		"bills/held-documents.registerHeldDocumentSweep": func() { stopSweep = StartHeldDocumentSweep() },
		"bills/held-documents.sweepHeldDocuments":        SweepHeldDocuments,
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

		"lib/bill-display.dueHint":          DueHint,
		"lib/bill-display.mergeRereadDraft": MergeRereadDraft,
		"lib/bill-slips.slipsWarning":       qrbill.SlipsWarning,
	}, parity.Skip{
		"PQC9eLHAJAE9DUsOtUBzHSwN": "the test forces a database failure inside the insert",
		"3XoQX3OG8benbuexg_f1KTmm": "a race of the recorder: a running paperless sync timer updates its connection row during the call",
		"vRZLsjyE8ToGJHmGV836WHM6": "the test spies on the database to attach a bill between the sweep's select and delete",
		"WM8hYV3PEazo0G6M9BdKbNmh": "the test stubs the store so that the delete fails",
		"ivXBQwSiym79ZFPWcinM1luT": "the test stubs the store so that every delete fails",
		"m2-u8wafOxxWFia9yzlMJxjj": "the test stubs the store so that one delete fails",
		"Xae0AqqzdSPXNFjoWJyUYJdL": "the test stubs the store to delete the row during the dedupe check",
		"859dqZ86Z1-qL7nTp7AH50i_": "the test stubs the store so that the cleanup after a failed insert fails",
		"PnYFD4NpTmO8p0aE5E6-8-73": "the test reads from its own directory on disk, whose files are not recorded",
		"7wpGIfktwyWDHWKOrzeUALB5": "the test writes to its own directory on disk, whose files are not recorded",
		"Lz5rcIBoUCei_YGWHZ_36DZX": "the test writes to the default store on disk, whose files are not recorded",
	})
}
