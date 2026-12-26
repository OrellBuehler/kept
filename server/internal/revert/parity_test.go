package revert_test

import (
	"context"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/parity"
	"github.com/OrellBuehler/kept/server/internal/revert"
)

type recorded struct {
	UserID   string         `json:"userId"`
	Action   string         `json:"action"`
	EntityID string         `json:"entityId"`
	Summary  *string        `json:"summary"`
	Before   audit.Snapshot `json:"before"`
	After    audit.Snapshot `json:"after"`
}

type filters struct {
	revert.ChangeFilters
	Limit *float64 `json:"limit"`
}

type summarised struct {
	CounterpartyName *string `json:"counterpartyName"`
	BookingDate      string  `json:"bookingDate"`
}

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"audit/list.getChange": revert.GetChange,
		"audit/list.listChanges": func(ctx context.Context, userID string, f filters) (revert.ChangePage, error) {
			// A fraction is not representable in ChangeFilters; it is as invalid as 0.
			if f.Limit != nil {
				limit := int(*f.Limit)
				if float64(limit) != *f.Limit {
					limit = 0
				}
				f.ChangeFilters.Limit = &limit
			}
			return revert.ListChanges(ctx, userID, f.ChangeFilters)
		},
		"audit/record.recordChange": func(ctx context.Context, r recorded) (string, error) {
			return audit.Record(ctx, audit.Entry{UserID: r.UserID, Action: r.Action, EntityID: r.EntityID, Summary: r.Summary, Before: r.Before, After: r.After})
		},
		"audit/refs.collectReferenceIds": revert.CollectReferenceIDs,
		"audit/refs.listChangeActors":    revert.ListChangeActors,
		"audit/refs.resolveReferences":   revert.ResolveReferences,
		"audit/revert.isRevertible":      revert.IsRevertible,
		"audit/revert.revertChange":      revert.RevertChange,
		"audit/revert.revertChanges": func(ctx context.Context, userID string, ids []string) (jsonx.Object, error) {
			batch, err := revert.RevertChanges(ctx, userID, ids)
			var stopped any
			if s := batch.StoppedAt; s != nil {
				stopped = jsonx.Object{{Key: "entryId", Value: s.EntryID}, {Key: "error", Value: jsonx.Object{
					{Key: "$error", Value: s.Error.Name}, {Key: "message", Value: s.Error.Message}, {Key: "code", Value: s.Error.Code}}}}
			}
			return jsonx.Object{{Key: "results", Value: batch.Results}, {Key: "stoppedAt", Value: stopped}}, err
		},
		"audit/snapshots.transactionSummary": func(s summarised) *string {
			return audit.TransactionSummary(s.CounterpartyName, s.BookingDate)
		},
	}, parity.Skip{})
}
