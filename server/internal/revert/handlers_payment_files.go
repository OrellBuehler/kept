package revert

import (
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/paymentfiles"
)

func paymentFileState(c *revertCtx) (*state, error) {
	file, err := paymentfiles.Get(c, c.userID, c.entry.EntityID)
	if file == nil {
		return nil, err
	}
	name, err := paymentfiles.AccountName(c, *file)
	if err != nil {
		return nil, err
	}
	if name == nil {
		name = new("")
	}
	fields, err := paymentfiles.Snapshot(c, *file)
	return &state{id: file.ID, fields: fields, deleted: fields, summary: name}, err
}

// A payment file is only created and discarded, so there is no update to undo.
var paymentFileHandler = func() handler {
	h := entity{
		what: "The payment file",
		find: paymentFileState,
		remove: func(c *revertCtx, current *state) error {
			_, err := db.Delete(c, "payment_files", "user_id = ? AND id = ?", c.userID, current.id)
			return err
		},
		restore: func(c *revertCtx, saved *Snapshot) (*state, error) {
			accountID, fileID := saved.str("accountId"), c.entry.EntityID
			if ok, err := exists(c, "accounts", c.userID, accountID); err != nil {
				return nil, err
			} else if !ok {
				return nil, conflict("The account of the file no longer exists.")
			}
			items, err := into[[]savedFileItem](saved.Get("items"))
			if err != nil {
				return nil, err
			}
			file := db.Values{"id": fileID, "user_id": c.userID, "account_id": accountID, "message_id": saved.str("messageId"),
				"execution_date": saved.strPtr("executionDate"), "debtor_name": saved.str("debtorName"), "count": saved.num("count")}
			keep(file, saved, "createdAt")
			if _, err := db.Insert(c, "payment_files", file); err != nil {
				return nil, err
			}
			lost := false
			for _, i := range items {
				ok, err := exists(c, "bills", c.userID, i.BillID)
				if err != nil {
					return nil, err
				}
				if !ok {
					lost = true
					continue
				}
				if _, err := db.Insert(c, "payment_file_items", i.values(c.userID, fileID, i.BillID)); err != nil {
					return nil, err
				}
			}
			if lost {
				c.warnings = append(c.warnings, "Some bills of this file have been deleted since.")
			}
			return paymentFileState(c)
		},
	}.handler()
	h.lock = lockedBy(locks.Bills)
	return h
}()
