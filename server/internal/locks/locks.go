// Package locks names the per-user locks of cross-row invariants, for db.TxLock.
// A transaction takes one key and no other.
package locks

import (
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/db"
)

// Ledger covers everything another ledger write relies on: an account's
// currency and the rows that pin it (transactions, balances, trades,
// portfolios), transfer links and mirrors, securities and their prices, and the
// removal of accounts, transactions and balances.
func Ledger(userID string) string { return "ledger:" + userID }

func Bills(userID string) string         { return "bills:" + userID }
func Categories(userID string) string    { return "categories:" + userID }
func Preferences(userID string) string   { return "preferences:" + userID }
func Recurring(userID string) string     { return "recurring:" + userID }
func APITokens(userID string) string     { return "api-tokens:" + userID }
func ExternalLinks(userID string) string { return "external-links:" + userID }

// TransactionRow takes a transaction's write lock before it is read: PostgreSQL
// would otherwise let a concurrent change commit between the read and the write.
func TransactionRow(ctx context.Context, userID, id string) error {
	_, err := db.Exec(ctx, "UPDATE transactions SET updated_at = updated_at WHERE user_id = ? AND id = ?", userID, id)
	return err
}

// TransactionRows does it for many rows, ids sorted, so a caller that touches
// several never takes row locks incrementally.
func TransactionRows(ctx context.Context, userID string, ids []string) error {
	sorted := slices.Compact(slices.Sorted(slices.Values(ids)))
	for _, chunk := range db.Chunks(sorted, 500) {
		if _, err := db.Exec(ctx, "UPDATE transactions SET updated_at = updated_at WHERE user_id = ? AND id IN (?)", userID, chunk); err != nil {
			return err
		}
	}
	return nil
}
