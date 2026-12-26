// Package visibility narrows queries to what a restricted credential (an API
// token, an MCP connection) may see.
package visibility

import (
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

// Visibility: a nil list means everything of the user. An empty list is not
// nil: it sees nothing.
type Visibility struct {
	CategoryIDs []string `json:"categoryIds"`
	AccountIDs  []string `json:"accountIds"`
	// HiddenFields are groups of fields the credential must never receive (see
	// redaction). Not a row restriction.
	HiddenFields []string `json:"hiddenFields"`
}

var Unrestricted = Visibility{}

func (v *Visibility) Restricted() bool {
	return v != nil && (v.CategoryIDs != nil || v.AccountIDs != nil)
}

// Transactions is the condition that keeps a query on transactions (under the
// alias) inside the visibility, starting with " AND", or nothing. Every
// transaction read of a restricted credential goes through it: a payment
// without a category is invisible to a category restriction.
func (v *Visibility) Transactions(alias string) (string, []any) {
	var cond string
	var args []any
	if v == nil {
		return "", nil
	}
	if v.AccountIDs != nil {
		cond += " AND " + alias + ".account_id IN (?)"
		args = append(args, v.AccountIDs)
	}
	if v.CategoryIDs != nil {
		cond += " AND " + alias + ".category_id IN (?)"
		args = append(args, v.CategoryIDs)
	}
	return cond, args
}

// Accounts is the same for a query on accounts.
func (v *Visibility) Accounts(alias string) (string, []any) {
	if v == nil || v.AccountIDs == nil {
		return "", nil
	}
	return " AND " + alias + ".id IN (?)", []any{v.AccountIDs}
}

func (v *Visibility) AccountAllowed(id string) bool {
	return v == nil || v.AccountIDs == nil || slices.Contains(v.AccountIDs, id)
}

func (v *Visibility) CategoryAllowed(id *string) bool {
	return v == nil || v.CategoryIDs == nil || id != nil && slices.Contains(v.CategoryIDs, *id)
}

// TransactionIDs returns which of ids are the user's own transactions inside the visibility.
func (v *Visibility) TransactionIDs(ctx context.Context, userID string, ids []string) (jsonx.Set, error) {
	out := jsonx.Set{}
	cond, extra := v.Transactions("t")
	for _, part := range db.Chunks(jsonx.NewSet(ids...).Sorted(), 500) {
		found, err := db.All[string](ctx, "SELECT t.id FROM transactions t WHERE t.user_id = ? AND t.id IN (?)"+cond,
			append([]any{userID, part}, extra...)...)
		if err != nil {
			return nil, err
		}
		for _, id := range found {
			out.Add(id)
		}
	}
	return out, nil
}

// RequireTransaction fails with "Transaction not found." for a payment of
// another user or outside the visibility.
func (v *Visibility) RequireTransaction(ctx context.Context, userID, id string) error {
	seen, err := v.TransactionIDs(ctx, userID, []string{id})
	if err != nil {
		return err
	}
	if !seen.Has(id) {
		return errs.NotFound("Transaction")
	}
	return nil
}
