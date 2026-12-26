package revert

import (
	"fmt"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/receipts"
)

var receiptHandler = handler{
	lock:    lockedBy(locks.Ledger),
	blocker: unblocked,
	revert: func(c *revertCtx) (inverse, error) {
		if audit.OpOf(c.entry.Action) == audit.Create {
			return revertReceiptAdd(c)
		}
		return revertReceiptRemove(c)
	},
}

func revertReceiptAdd(c *revertCtx) (inverse, error) {
	out := inverse{action: "receipt.delete", entityID: c.entry.EntityID}
	saved, err := savedOf(c.entry.After, "state")
	if err != nil {
		return out, err
	}
	removed, err := db.All[string](c, "DELETE FROM transaction_documents WHERE user_id = ? AND id = ? RETURNING document_id",
		c.userID, c.entry.EntityID)
	if err != nil {
		return out, err
	}
	if len(removed) == 0 {
		return out, conflict("The receipt no longer exists.")
	}
	if _, err := receipts.HoldDocument(c, c.userID, removed[0]); err != nil {
		return out, err
	}
	name := saved.str("fileName")
	out.summary, out.before = &name, saved.values()
	return out, nil
}

func revertReceiptRemove(c *revertCtx) (inverse, error) {
	out := inverse{action: "receipt.create", entityID: c.entry.EntityID}
	saved, err := savedOf(c.entry.Before, "state")
	if err != nil {
		return out, err
	}
	transactionID, documentID := saved.str("transactionId"), saved.str("documentId")
	if found, err := exists(c, "transactions", c.userID, transactionID); err != nil {
		return out, err
	} else if !found {
		return out, conflict("The payment no longer exists.")
	}
	if held, err := receipts.HoldDocument(c, c.userID, documentID); err != nil {
		return out, err
	} else if !held {
		return out, conflict("The file has been deleted for good, so this cannot be undone.")
	}
	attached, err := db.First[string](c, "SELECT id FROM transaction_documents WHERE user_id = ? AND transaction_id = ? AND document_id = ? LIMIT 1",
		c.userID, transactionID, documentID)
	if err != nil {
		return out, err
	}
	if attached != nil {
		return out, conflict("This file is attached again already.")
	}
	n, err := receipts.Count(c, c.userID, transactionID)
	if err != nil {
		return out, err
	}
	if n >= receipts.MaxPerPayment {
		return out, conflict(fmt.Sprintf("A payment can have at most %d files.", receipts.MaxPerPayment))
	}
	row := db.Values{"id": c.entry.EntityID, "user_id": c.userID, "transaction_id": transactionID, "document_id": documentID}
	keep(row, saved, "createdAt")
	if _, err := db.Insert(c, "transaction_documents", row); err != nil {
		return out, err
	}
	name := saved.str("fileName")
	out.summary, out.after = &name, saved.values()
	return out, nil
}
