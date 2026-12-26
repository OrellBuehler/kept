package bills

import (
	"context"
	"log"

	"github.com/OrellBuehler/kept/server/internal/errs"
)

// AutoMatchQuietly runs automatic matching for a save path (bill saved, import
// confirmed) where a matching failure must never fail the save itself. It logs
// only an error code and returns nil then.
func AutoMatchQuietly(ctx context.Context, userID string) *AutoMatchResult {
	r, err := RunAutoMatching(ctx, userID, nil)
	if err != nil {
		log.Printf("auto-matching failed %s", errs.Describe(err))
		return nil
	}
	return &r
}
