package pillar3a

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

// PortfolioDepositReferences are the normalized deposit references of the
// user's portfolios. Used to treat outgoing payments carrying one of them as
// internal transfers.
func PortfolioDepositReferences(ctx context.Context, userID string) (jsonx.Set, error) {
	refs, err := db.All[string](ctx, "SELECT deposit_reference FROM portfolios WHERE user_id = ? AND deposit_reference IS NOT NULL", userID)
	if err != nil {
		return nil, err
	}
	return jsonx.NewSet(refs...), nil
}

// Payment is what tells whether a transaction is a 3a contribution.
type Payment struct {
	Amount    int64   `json:"amount"`
	Currency  string  `json:"currency"`
	Reference *string `json:"reference"`
	// Source is the transaction's, "" when unknown.
	Source string `json:"source"`
}

// IsContributionPayment: an outgoing CHF payment that carries a portfolio's
// deposit reference is a 3a contribution. A mirror copies its source's
// reference and is never the paying side, exactly as in the detected
// contributions.
func IsContributionPayment(references jsonx.Set, tx Payment) bool {
	return len(references) > 0 &&
		tx.Source != "mirror" &&
		tx.Amount < 0 &&
		tx.Currency == "CHF" &&
		tx.Reference != nil &&
		references.Has(MatchReference(*tx.Reference))
}
