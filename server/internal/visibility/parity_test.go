package visibility_test

import (
	"context"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/parity"
	"github.com/OrellBuehler/kept/server/internal/visibility"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"ledger/visibility.isRestricted":    (*visibility.Visibility).Restricted,
		"ledger/visibility.accountAllowed":  (*visibility.Visibility).AccountAllowed,
		"ledger/visibility.categoryAllowed": (*visibility.Visibility).CategoryAllowed,
		// The recorded calls are of an unrestricted credential, which adds no condition.
		"ledger/visibility.transactionVisibility": func(v *visibility.Visibility) *string {
			if cond, _ := v.Transactions("t"); cond != "" {
				return &cond
			}
			return nil
		},
		"ledger/visibility.visibleTransactionIds": func(ctx context.Context, userID string, v *visibility.Visibility, ids []string) (jsonx.Set, error) {
			return v.TransactionIDs(ctx, userID, ids)
		},
		"ledger/visibility.assertTransactionVisible": func(ctx context.Context, userID string, v *visibility.Visibility, id string) error {
			return v.RequireTransaction(ctx, userID, id)
		},
	}, nil)
}
