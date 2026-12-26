package transfers

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/model"
)

// FindReplacements decides which rows of an incoming statement for accountID
// take over a mirror: row key -> mirror id (see MatchMirrors). Rows are matched
// by amount, date, counterparty and, for rows without a counterparty IBAN,
// reference or text; they are not in the database yet. It joins the caller's
// transaction, if any.
func FindReplacements(ctx context.Context, userID, accountID string, rows []IncomingRow) (map[string]string, error) {
	if len(rows) == 0 {
		return map[string]string{}, nil
	}
	first, last := rows[0].BookingDate, rows[0].BookingDate
	for _, r := range rows {
		first, last = min(first, r.BookingDate), max(last, r.BookingDate)
	}
	mirrors, err := db.All[MirrorRow](ctx, "SELECT id, booking_date, amount, counterparty_iban, reference, description FROM transactions WHERE user_id = ? AND account_id = ? AND source = 'mirror' AND booking_date >= ? AND booking_date <= ?",
		userID, accountID, ShiftDate(first, -LinkWindowDays), ShiftDate(last, LinkWindowDays))
	if err != nil {
		return nil, err
	}
	return MatchMirrors(rows, mirrors), nil
}

// TakeOverMirror: a real row replaces a mirror. The transfer keeps pointing at
// the same account pair, now at the real row (method paired); the mirror's note
// and category move to the real row; the mirror is deleted. False when the
// mirror no longer exists, in which case nothing changed. It runs inside the
// caller's transaction.
func TakeOverMirror(ctx context.Context, userID, mirrorID, realID string) (bool, error) {
	type kept struct {
		Note       *string `db:"note"`
		CategoryID *string `db:"category_id"`
	}
	mirror, err := db.First[kept](ctx, "SELECT note, category_id FROM transactions WHERE user_id = ? AND id = ? AND source = 'mirror' LIMIT 1", userID, mirrorID)
	if err != nil || mirror == nil {
		return false, err
	}
	row, err := db.First[model.Transfer](ctx, "SELECT * FROM transfers WHERE user_id = ? AND (out_transaction_id = ? OR in_transaction_id = ?) LIMIT 1", userID, mirrorID, mirrorID)
	if err != nil {
		return false, err
	}
	if row != nil {
		out, in := row.OutTransactionID, row.InTransactionID
		if out != nil && *out == mirrorID {
			out = &realID
		}
		if in != nil && *in == mirrorID {
			in = &realID
		}
		if _, err := db.Update(ctx, "transfers", db.Values{"method": "paired", "out_transaction_id": out, "in_transaction_id": in}, "id = ?", row.ID); err != nil {
			return false, err
		}
	}
	if mirror.Note != nil || mirror.CategoryID != nil {
		keep, err := db.First[kept](ctx, "SELECT note, category_id FROM transactions WHERE id = ? LIMIT 1", realID)
		if err != nil {
			return false, err
		}
		if keep == nil {
			keep = &kept{}
		}
		note, category := keep.Note, mirror.CategoryID
		if note == nil {
			note = mirror.Note
		}
		if category == nil {
			category = keep.CategoryID
		}
		if _, err := db.Update(ctx, "transactions", db.Values{"note": note, "category_id": category}, "user_id = ? AND id = ?", userID, realID); err != nil {
			return false, err
		}
	}
	_, err = db.Delete(ctx, "transactions", "user_id = ? AND id = ?", userID, mirrorID)
	return err == nil, err
}
