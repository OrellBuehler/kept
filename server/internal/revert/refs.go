package revert

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

// referenceFields are the snapshot fields that hold the id of another record.
var referenceFields = []struct{ key, kind string }{
	{"categoryId", "category"},
	{"parentId", "category"},
	{"accountId", "account"},
	{"expectedAccountId", "account"},
	{"billId", "bill"},
	{"institutionId", "institution"},
	{"transactionId", "transaction"},
	{"outTransactionId", "transaction"},
	{"inTransactionId", "transaction"},
	{"fromAccountId", "account"},
	{"toAccountId", "account"},
	{"securityId", "security"},
	{"portfolioId", "portfolio"},
	{"refundTransactionId", "transaction"},
	{"personId", "person"},
}

var kindOfEntity = map[string]string{"category": "category", "account": "account", "bill": "bill", "institution": "institution"}

type AccountName struct {
	Name     string `json:"name"`
	Currency string `json:"currency"`
}

type BillName struct {
	Name     *string `json:"name"`
	Currency string  `json:"currency"`
}

type TransactionName struct {
	Name        *string `json:"name"`
	BookingDate string  `json:"bookingDate"`
	Currency    string  `json:"currency"`
}

// References are the names of the records entries point at.
type References struct {
	Categories   map[string]string          `json:"categories"`
	Accounts     map[string]AccountName     `json:"accounts"`
	Bills        map[string]BillName        `json:"bills"`
	Institutions map[string]string          `json:"institutions"`
	Transactions map[string]TransactionName `json:"transactions"`
	Securities   map[string]string          `json:"securities"`
	Portfolios   map[string]string          `json:"portfolios"`
	// People are the ones whose health costs are followed.
	People map[string]string `json:"people"`
}

// CollectReferenceIDs is the ids to look up per kind: the entity of each entry
// and the reference fields of its before and after.
func CollectReferenceIDs(entries []Entry) map[string]jsonx.Set {
	ids := map[string]jsonx.Set{}
	for _, kind := range []string{"category", "account", "bill", "institution", "transaction", "security", "portfolio", "person"} {
		ids[kind] = jsonx.Set{}
	}
	for _, e := range entries {
		if own := kindOfEntity[e.EntityType]; own != "" {
			ids[own].Add(e.EntityID)
		}
		for _, snap := range []*Snapshot{e.Before, e.After} {
			// A payment file lists its bills, and a split payment its parts, one level down.
			rows := []any{}
			if snap != nil {
				rows = append(rows, snap.members)
			}
			for _, list := range []string{"items", "parts"} {
				more, _ := snap.Get(list).([]any)
				rows = append(rows, more...)
			}
			for _, r := range rows {
				row, _ := r.(jsonx.Object)
				for _, f := range referenceFields {
					if v, _ := row.Get(f.key).(string); v != "" {
						ids[f.kind].Add(v)
					}
				}
			}
		}
	}
	return ids
}

type named struct {
	ID            string  `db:"id"`
	Name          *string `db:"name"`
	Currency      string  `db:"currency"`
	InvoiceNumber *string `db:"invoice_number"`
	BookingDate   string  `db:"booking_date"`
}

// ResolveReferences looks up the names behind the ids a page of entries
// mentions, one query per kind. A record that is gone is simply absent.
func ResolveReferences(ctx context.Context, userID string, entries []Entry) (References, error) {
	out := References{map[string]string{}, map[string]AccountName{}, map[string]BillName{}, map[string]string{},
		map[string]TransactionName{}, map[string]string{}, map[string]string{}, map[string]string{}}
	ids := CollectReferenceIDs(entries)
	plain := func(names map[string]string) func(named) {
		return func(r named) {
			if r.Name != nil {
				names[r.ID] = *r.Name
			}
		}
	}
	for _, q := range []struct {
		kind, columns, table string
		add                  func(named)
	}{
		{"category", "id, name", "categories", plain(out.Categories)},
		{"account", "id, name, currency", "accounts", func(r named) {
			if r.Name != nil {
				out.Accounts[r.ID] = AccountName{*r.Name, r.Currency}
			}
		}},
		{"bill", "id, creditor_name AS name, invoice_number, currency", "bills", func(r named) {
			name := r.Name
			if name == nil {
				name = r.InvoiceNumber
			}
			out.Bills[r.ID] = BillName{name, r.Currency}
		}},
		{"institution", "id, name", "institutions", plain(out.Institutions)},
		{"transaction", "id, counterparty_name AS name, booking_date, currency", "transactions", func(r named) {
			out.Transactions[r.ID] = TransactionName{r.Name, r.BookingDate, r.Currency}
		}},
		{"security", "id, name", "securities", plain(out.Securities)},
		{"portfolio", "id, name", "portfolios", plain(out.Portfolios)},
		{"person", "id, name", "health_people", plain(out.People)},
	} {
		for _, chunk := range db.Chunks(ids[q.kind].Sorted(), 200) {
			rows, err := db.All[named](ctx, "SELECT "+q.columns+" FROM "+q.table+" WHERE user_id = ? AND id IN (?)", userID, chunk)
			if err != nil {
				return out, err
			}
			for _, r := range rows {
				q.add(r)
			}
		}
	}
	return out, nil
}

type ActorOption struct {
	Kind    string `db:"actor_kind" json:"kind"`
	TokenID string `db:"actor_token_id" json:"tokenId"`
	// Label is the name the token or connection had when it last acted.
	Label *string `db:"actor_label" json:"label"`
	// Prefix is how an API token starts, to tell it from others of the same name.
	Prefix *string `db:"-" json:"prefix"`
	// Active is false once it was revoked, expired or removed.
	Active bool `db:"-" json:"active"`
}

// ListChangeActors is every token or connection that ever made a change of the
// user's, most recently active first, one row each.
func ListChangeActors(ctx context.Context, userID string) ([]ActorOption, error) {
	type group struct {
		ActorOption
		LastSeq int64 `db:"last_seq"`
	}
	rows, err := db.All[group](ctx, `SELECT actor_kind, actor_token_id, actor_label, max(seq) AS last_seq FROM change_log
		WHERE user_id = ? AND actor_token_id IS NOT NULL GROUP BY actor_kind, actor_token_id, actor_label
		ORDER BY last_seq DESC, actor_token_id DESC`, userID)
	if err != nil {
		return nil, err
	}
	out, seen := []ActorOption{}, jsonx.Set{}
	for _, r := range rows {
		if !seen.Has(r.TokenID) {
			seen.Add(r.TokenID)
			out = append(out, r.ActorOption)
		}
	}
	keys, err := db.All[struct {
		ID        string      `db:"id"`
		Prefix    *string     `db:"prefix"`
		ExpiresAt *db.Instant `db:"expires_at"`
		RevokedAt *db.Instant `db:"revoked_at"`
	}](ctx, `SELECT id, prefix, expires_at, revoked_at FROM api_tokens WHERE user_id = ?
		UNION ALL SELECT id, NULL, expires_at, revoked_at FROM mcp_connections WHERE user_id = ?`, userID, userID)
	if err != nil {
		return nil, err
	}
	now := clock.Now()
	for _, k := range keys {
		for i := range out {
			if out[i].TokenID == k.ID {
				out[i].Prefix, out[i].Active = k.Prefix, k.RevokedAt == nil && (k.ExpiresAt == nil || *k.ExpiresAt > now)
			}
		}
	}
	return out, nil
}
