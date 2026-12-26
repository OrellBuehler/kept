package transfers

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/model"
)

// TransferRef is the transfer a transaction belongs to; dismissed transfers are not shown.
type TransferRef struct {
	ID string `json:"id"`
	// Status is linked or needs_amount: the other side is not booked yet (an FX
	// transfer waiting for the received amount).
	Status string `json:"status"`
	Method string `json:"method"`
	// Direction is the side of the transfer this transaction is: out or in.
	Direction       string `json:"direction"`
	PeerAccountID   string `json:"peerAccountId"`
	PeerAccountName string `json:"peerAccountName"`
	// PeerTransactionID is nil while needs_amount.
	PeerTransactionID *string `json:"peerTransactionId"`
}

// MirrorRef is the transaction a mirror was created from.
type MirrorRef struct {
	TransactionID string `json:"transactionId"`
	AccountID     string `json:"accountId"`
	AccountName   string `json:"accountName"`
	// NoBankCounterpart: an imported statement of the account covers this date
	// (its period, or its balance dates), but no real row replaced the mirror.
	NoBankCounterpart bool `json:"noBankCounterpart"`
}

type MirrorSource struct {
	ID         string  `json:"id"`
	MirrorOfID *string `json:"mirrorOfId"`
}

const viewChunk = 400

// TransferRefs maps transaction id to its transfer.
func TransferRefs(ctx context.Context, userID string, transactionIDs []string) (map[string]TransferRef, error) {
	out := map[string]TransferRef{}
	if len(transactionIDs) == 0 {
		return out, nil
	}
	names, err := accountNames(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, ids := range db.Chunks(transactionIDs, viewChunk) {
		rows, err := db.All[model.Transfer](ctx, "SELECT * FROM transfers WHERE user_id = ? AND status <> 'dismissed' AND (out_transaction_id IN (?) OR in_transaction_id IN (?))", userID, ids, ids)
		if err != nil {
			return nil, err
		}
		wanted := jsonx.NewSet(ids...)
		for _, r := range rows {
			status := "linked"
			if r.Status == "needs_amount" {
				status = r.Status
			}
			add := func(id *string, direction, peerAccountID string, peer *string) {
				if id == nil || !wanted.Has(*id) {
					return
				}
				out[*id] = TransferRef{ID: r.ID, Status: status, Method: r.Method, Direction: direction,
					PeerAccountID: peerAccountID, PeerAccountName: names[peerAccountID], PeerTransactionID: peer}
			}
			add(r.OutTransactionID, "out", r.ToAccountID, r.InTransactionID)
			add(r.InTransactionID, "in", r.FromAccountID, r.OutTransactionID)
		}
	}
	return out, nil
}

func accountNames(ctx context.Context, userID string) (map[string]string, error) {
	type account struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	rows, err := db.All[account](ctx, "SELECT id, name FROM accounts WHERE user_id = ?", userID)
	out := map[string]string{}
	for _, a := range rows {
		out[a.ID] = a.Name
	}
	return out, err
}

// MirrorRefs maps the id of each mirror to the transaction it was created from.
func MirrorRefs(ctx context.Context, userID string, mirrors []MirrorSource) (map[string]MirrorRef, error) {
	out := map[string]MirrorRef{}
	var mirrorIDs, sourceIDs []string
	seen := jsonx.Set{}
	for _, m := range mirrors {
		if m.MirrorOfID == nil {
			continue
		}
		mirrorIDs = append(mirrorIDs, m.ID)
		if !seen.Has(*m.MirrorOfID) {
			seen.Add(*m.MirrorOfID)
			sourceIDs = append(sourceIDs, *m.MirrorOfID)
		}
	}
	if len(mirrorIDs) == 0 {
		return out, nil
	}
	type source struct {
		ID          string `db:"id"`
		AccountID   string `db:"account_id"`
		AccountName string `db:"name"`
	}
	sources := map[string]source{}
	for _, ids := range db.Chunks(sourceIDs, viewChunk) {
		rows, err := db.All[source](ctx, "SELECT t.id, t.account_id, a.name FROM transactions t INNER JOIN accounts a ON a.id = t.account_id WHERE t.user_id = ? AND t.id IN (?)", userID, ids)
		if err != nil {
			return nil, err
		}
		for _, s := range rows {
			sources[s.ID] = s
		}
	}
	insideImportedPeriod := jsonx.Set{}
	for _, ids := range db.Chunks(mirrorIDs, viewChunk) {
		// The earliest of the statement start and the opening balance date is
		// <= the booking date when either one is, and likewise for the end:
		// no scalar min()/max(), which only SQLite has.
		rows, err := db.All[string](ctx, `SELECT t.id FROM transactions t WHERE t.user_id = ? AND t.id IN (?) AND exists (select 1 from imports i where i.account_id = t.account_id and (i.statement_from <= t.booking_date or i.opening_balance_date <= t.booking_date) and (i.statement_to >= t.booking_date or i.closing_balance_date >= t.booking_date))`, userID, ids)
		if err != nil {
			return nil, err
		}
		for _, id := range rows {
			insideImportedPeriod.Add(id)
		}
	}
	for _, m := range mirrors {
		if m.MirrorOfID == nil {
			continue
		}
		if s, ok := sources[*m.MirrorOfID]; ok {
			out[m.ID] = MirrorRef{TransactionID: s.ID, AccountID: s.AccountID, AccountName: s.AccountName, NoBankCounterpart: insideImportedPeriod.Has(m.ID)}
		}
	}
	return out, nil
}
