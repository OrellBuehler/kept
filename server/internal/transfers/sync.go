package transfers

import (
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/model"
)

func findPlanRow(ctx context.Context, userID, id string) (*PlanTransaction, error) {
	return db.First[PlanTransaction](ctx, "SELECT "+planColumns+" FROM transactions t WHERE t.user_id = ? AND t.id = ? LIMIT 1", userID, id)
}

func samePointed(a, b *string) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func deleteTransfer(ctx context.Context, id string) error {
	_, err := db.Delete(ctx, "transfers", "id = ?", id)
	return err
}

// ResyncSource keeps the transfer of a manual transaction in step after it was
// edited (previousIBAN is its counterparty IBAN before the edit): a mirror
// follows the source's amount, dates and text; one that no longer fits is
// removed; a changed counterparty forgets an earlier unlink. A pair or manual
// link with another row that no longer fits (other amount, date, counterparty
// or sign) is removed, both rows staying; a link that still fits stays. Then
// the row is linked again where it can be. previousDate is given ("" otherwise)
// when the bank's date replaced the typed one (or back): it is the same
// payment, so a link that fitted before the move stays. It runs inside the
// transaction that made the edit.
func ResyncSource(ctx context.Context, userID, transactionID string, previousIBAN *string, previousDate string) (LinkResult, error) {
	var none LinkResult
	source, err := findPlanRow(ctx, userID, transactionID)
	if err != nil || source == nil || source.Source == "mirror" {
		return none, err
	}
	var before, after *string
	if previousIBAN != nil {
		v := iban.Normalize(*previousIBAN)
		before = &v
	}
	if source.CounterpartyIBAN != nil {
		v := iban.Normalize(*source.CounterpartyIBAN)
		after = &v
	}
	ibanChanged := !samePointed(before, after)

	rows, err := db.All[model.Transfer](ctx, "SELECT * FROM transfers WHERE user_id = ? AND (out_transaction_id = ? OR in_transaction_id = ?)", userID, transactionID, transactionID)
	if err != nil {
		return none, err
	}
	plan, err := LoadPlanAccounts(ctx, userID)
	if err != nil {
		return none, err
	}
	home := accountByID(plan, source.AccountID)
	var target *PlanAccount
	if source.CounterpartyIBAN != nil && *source.CounterpartyIBAN != "" {
		target = accountsByIBAN(plan)[iban.Normalize(*source.CounterpartyIBAN)]
	}

	for _, t := range rows {
		isOut := t.OutTransactionID != nil && *t.OutTransactionID == transactionID
		mirrorID := t.OutTransactionID
		if isOut {
			mirrorID = t.InTransactionID
		}
		switch {
		case t.Status == "dismissed":
			// Only a dismissed mirror is about the IBAN: it is a new question when the
			// IBAN now names another account of the user. A dismissed pair names both rows.
			dismissedTarget := t.FromAccountID
			if isOut {
				dismissedTarget = t.ToAccountID
			}
			if ibanChanged && mirrorID == nil && target != nil && target.ID != dismissedTarget {
				if err := deleteTransfer(ctx, t.ID); err != nil {
					return none, err
				}
			}
		case t.Status == "needs_amount":
			if err := deleteTransfer(ctx, t.ID); err != nil {
				return none, err
			}
		case t.Method != "mirrored" && mirrorID != nil:
			peer, err := findPlanRow(ctx, userID, *mirrorID)
			if err != nil {
				return none, err
			}
			var peerAccount *PlanAccount
			if peer != nil {
				peerAccount = accountByID(plan, peer.AccountID)
			}
			dates := []string{source.BookingDate, source.BookingDate}
			if previousDate != "" {
				dates[1] = previousDate
			}
			fits := home != nil && peerAccount != nil && slices.ContainsFunc(dates, func(date string) bool {
				row := *source
				row.BookingDate = date
				if t.Method == "manual" {
					return manualLinkIsConsistent(row, *home, *peer, *peerAccount, plan)
				}
				return PairIsConsistent(row, *home, *peer, *peerAccount)
			})
			if !fits {
				if err := deleteTransfer(ctx, t.ID); err != nil {
					return none, err
				}
			}
		case t.Method == "mirrored" && mirrorID != nil:
			if err := resyncMirror(ctx, t, *mirrorID, *source, home, target); err != nil {
				return none, err
			}
		}
	}
	return LinkAfterWrite(ctx, userID, source.AccountID, []string{transactionID}, []string{source.BookingDate})
}

func resyncMirror(ctx context.Context, t model.Transfer, mirrorID string, source PlanTransaction, home, target *PlanAccount) error {
	mirror, err := db.First[PlanTransaction](ctx, "SELECT "+planColumns+" FROM transactions t WHERE t.id = ? AND t.source = 'mirror' LIMIT 1", mirrorID)
	if err != nil || mirror == nil {
		return err
	}
	// Unknown for a foreign-currency mirror whose amount was entered by hand: it keeps that amount.
	amount := mirror.Amount
	if target != nil {
		if derived := CounterAmount(source, *target); derived != nil {
			amount = *derived
		}
	}
	if home == nil || target == nil || amount == 0 || target.ID != mirror.AccountID ||
		sign(amount) != -sign(source.Amount) || !canMirrorOnto(*target, source.BookingDate) {
		_, err := db.Delete(ctx, "transactions", "id = ?", mirror.ID)
		return err
	}
	if _, err := db.Update(ctx, "transactions", db.Values{
		"booking_date": source.BookingDate, "value_date": source.ValueDate, "amount": amount,
		"counterparty_name": home.Name, "counterparty_iban": home.IBAN, "description": source.Description,
		"reference": source.Reference, "reference_type": source.ReferenceType,
	}, "id = ?", mirror.ID); err != nil {
		return err
	}
	// The out side is the debit: a source that changed sign swaps the transfer's sides.
	if (t.OutTransactionID != nil && *t.OutTransactionID == source.ID) != (source.Amount < 0) {
		_, err = db.Update(ctx, "transfers", db.Values{
			"out_transaction_id": t.InTransactionID, "in_transaction_id": t.OutTransactionID,
			"from_account_id": t.ToAccountID, "to_account_id": t.FromAccountID,
		}, "id = ?", t.ID)
	}
	return err
}

// MovedPayment is a payment whose typed date and text became the bank's, or the
// other way round.
type MovedPayment struct {
	ID           string  `json:"id"`
	PreviousIBAN *string `json:"previousIban"`
	PreviousDate string  `json:"previousDate"`
}

// ResyncMoved is ResyncSource for the payments among moved that belong to a transfer.
func ResyncMoved(ctx context.Context, userID string, moved []MovedPayment) (LinkResult, error) {
	var total LinkResult
	if len(moved) == 0 {
		return total, nil
	}
	taken, pending, err := TransferClaims(ctx, userID)
	if err != nil {
		return total, err
	}
	for _, m := range moved {
		if !taken.Has(m.ID) && !pending.Has(m.ID) {
			continue
		}
		done, err := ResyncSource(ctx, userID, m.ID, m.PreviousIBAN, m.PreviousDate)
		if err != nil {
			return total, err
		}
		total.add(done)
	}
	return total, nil
}

// RevalidateLinks runs after an account's IBAN changed: it removes the
// automatic links of the account that the new IBAN no longer supports. A mirror
// or pending amount needs its source to name the receiving account; a pair
// needs both rows to still fit (see PairIsConsistent). Links made by hand stay.
// It returns how many went.
func RevalidateLinks(ctx context.Context, userID, accountID string) (int, error) {
	plan, err := LoadPlanAccounts(ctx, userID)
	if err != nil {
		return 0, err
	}
	byIBAN := accountsByIBAN(plan)
	rows, err := db.All[model.Transfer](ctx, "SELECT * FROM transfers WHERE user_id = ? AND status <> 'dismissed' AND method <> 'manual' AND (from_account_id = ? OR to_account_id = ?)", userID, accountID, accountID)
	if err != nil {
		return 0, err
	}
	var ids []string
	seen := jsonx.Set{}
	for _, r := range rows {
		for _, id := range []*string{r.OutTransactionID, r.InTransactionID} {
			if id != nil && !seen.Has(*id) {
				seen.Add(*id)
				ids = append(ids, *id)
			}
		}
	}
	loaded := map[string]*PlanTransaction{}
	for _, part := range db.Chunks(ids, chunk) {
		found, err := db.All[PlanTransaction](ctx, "SELECT "+planColumns+" FROM transactions t WHERE t.user_id = ? AND t.id IN (?)", userID, part)
		if err != nil {
			return 0, err
		}
		for i, t := range found {
			loaded[t.ID] = &found[i]
		}
	}
	removed := 0
	for _, t := range rows {
		var out, into *PlanTransaction
		if t.OutTransactionID != nil {
			out = loaded[*t.OutTransactionID]
		}
		if t.InTransactionID != nil {
			into = loaded[*t.InTransactionID]
		}
		valid := false
		if t.Method == "paired" {
			if out != nil && into != nil {
				outAccount, inAccount := accountByID(plan, out.AccountID), accountByID(plan, into.AccountID)
				valid = outAccount != nil && inAccount != nil && PairIsConsistent(*out, *outAccount, *into, *inAccount)
			}
		} else {
			// Mirrored or waiting for an amount: the real row is the source, and it must name the receiving account.
			source, receiving := into, t.FromAccountID
			if out != nil && out.Source != "mirror" {
				source, receiving = out, t.ToAccountID
			}
			if source != nil && source.Source != "mirror" && source.CounterpartyIBAN != nil {
				owner := byIBAN[iban.Normalize(*source.CounterpartyIBAN)]
				valid = owner != nil && owner.ID == receiving
			}
		}
		if valid {
			continue
		}
		if err := deleteTransfer(ctx, t.ID); err != nil {
			return 0, err
		}
		for _, m := range []*PlanTransaction{out, into} {
			if m != nil && m.Source == "mirror" {
				if _, err := db.Delete(ctx, "transactions", "id = ?", m.ID); err != nil {
					return 0, err
				}
			}
		}
		removed++
	}
	return removed, nil
}
