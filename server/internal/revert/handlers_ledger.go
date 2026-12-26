package revert

import (
	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
)

var transferFields = []string{"outTransactionId", "inTransactionId", "fromAccountId", "toAccountId", "status", "method"}

var transferHandler = handler{
	lock: lockedBy(locks.Ledger),
	blocker: func(e Entry) string {
		if e.Action == "transfer.delete" && e.Before.Get("method") == "mirrored" && e.Before.Get("status") == "linked" {
			return "The copied payment was deleted with this link, so the link cannot be restored."
		}
		return ""
	},
	revert: func(c *revertCtx) (inverse, error) {
		var out inverse
		row, err := db.First[model.Transfer](c, "SELECT "+db.Cols[model.Transfer]("")+" FROM transfers WHERE user_id = ? AND id = ? LIMIT 1", c.userID, c.entry.EntityID)
		if err != nil {
			return out, err
		}
		if row == nil {
			return out, conflict("The transfer no longer exists.")
		}
		setStatus := func(status string) error {
			_, err := db.Update(c, "transfers", db.Values{"status": status}, "id = ?", row.ID)
			return err
		}
		current := audit.Pick(*row, transferFields...)
		out = inverse{entityID: row.ID, summary: c.entry.Summary}
		if c.entry.Action == "transfer.create" {
			after, err := savedOf(c.entry.After, "state")
			if err != nil {
				return out, err
			}
			if err := assertUnchanged(current, after, "The transfer"); err != nil {
				return out, err
			}
			// Dismissed, like unlinking it: the pair is not linked again by itself.
			out.action, out.before = "transfer.delete", after.values()
			return out, setStatus("dismissed")
		}
		before, err := savedOf(c.entry.Before, "state")
		if err != nil {
			return out, err
		}
		dismissed := before.without()
		dismissed.set("status", "dismissed")
		if err := assertUnchanged(current, dismissed, "The transfer"); err != nil {
			return out, err
		}
		out.action, out.after = "transfer.create", before.values()
		return out, setStatus(before.str("status"))
	},
}

var balanceFields = []string{"accountId", "date", "amount", "note"}

var balanceHandler = handler{
	lock:    lockedBy(locks.Ledger),
	blocker: unblocked,
	revert: func(c *revertCtx) (inverse, error) {
		userID, id := c.userID, c.entry.EntityID
		out := inverse{entityID: id, summary: c.entry.Summary}
		row, err := db.First[model.BalanceSnapshot](c, "SELECT "+db.Cols[model.BalanceSnapshot]("")+" FROM balance_snapshots WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
		if err != nil {
			return out, err
		}
		if c.entry.Action == "snapshot.create" {
			after, err := savedOf(c.entry.After, "state")
			if err != nil {
				return out, err
			}
			if row == nil {
				return out, conflict("The balance no longer exists.")
			}
			if err := assertUnchanged(audit.Pick(*row, balanceFields...), after, "The balance"); err != nil {
				return out, err
			}
			if _, err := db.Delete(c, "balance_snapshots", "user_id = ? AND id = ?", userID, id); err != nil {
				return out, err
			}
			out.action, out.before = "snapshot.delete", after.values()
			return out, nil
		}
		before, err := savedOf(c.entry.Before, "state")
		if err != nil {
			return out, err
		}
		if row != nil {
			return out, conflict("The balance exists again already.")
		}
		accountID, date, amount, note := before.str("accountId"), before.str("date"), before.num("amount"), before.strPtr("note")
		currency, err := accountCurrency(c, userID, accountID)
		if err != nil {
			return out, err
		}
		if currency == nil {
			return out, conflict("The account of this balance no longer exists.")
		}
		// Older entries did not keep the currency.
		if saved := before.str("currency"); saved != "" && saved != *currency {
			return out, conflict("The account has another currency now.")
		}
		taken, err := db.First[string](c, "SELECT id FROM balance_snapshots WHERE user_id = ? AND account_id = ? AND date = ? AND source = 'manual' LIMIT 1", userID, accountID, date)
		if err != nil {
			return out, err
		}
		if taken != nil {
			return out, conflict("A balance is already recorded for this date.")
		}
		if _, err := db.Insert(c, "balance_snapshots", db.Values{"id": id, "user_id": userID, "source": "manual",
			"account_id": accountID, "date": date, "amount": amount, "note": note}); err != nil {
			return out, err
		}
		out.action, out.after = "snapshot.create", audit.Snapshot{"accountId": accountID, "date": date, "amount": amount, "note": note}
		return out, nil
	},
}

var csvProfileColumns = map[string]string{"accountId": "account_id", "name": "name", "profile": "profile"}

func csvProfileState(c *revertCtx, id string) (*state, error) {
	row, err := db.First[model.CsvProfile](c, "SELECT "+db.Cols[model.CsvProfile]("")+" FROM csv_profiles WHERE user_id = ? AND id = ? LIMIT 1", c.userID, id)
	if err != nil || row == nil {
		return nil, err
	}
	fields := audit.Pick(*row, "accountId", "name", "profile")
	return &state{row.ID, fields, fields, &row.Name}, nil
}

var csvProfileEntity = entity{
	what: "The CSV column mapping",
	find: func(c *revertCtx) (*state, error) { return csvProfileState(c, c.entry.EntityID) },
	remove: func(c *revertCtx, current *state) error {
		_, err := db.Delete(c, "csv_profiles", "user_id = ? AND id = ?", c.userID, current.id)
		return err
	},
	update: func(c *revertCtx, current *state, values *Snapshot) (*state, error) {
		if _, err := db.Update(c, "csv_profiles", present(values, csvProfileColumns), "user_id = ? AND id = ?", c.userID, current.id); err != nil {
			return nil, err
		}
		return csvProfileState(c, current.id)
	},
	restore: func(c *revertCtx, saved *Snapshot) (*state, error) {
		v := present(saved, csvProfileColumns)
		v["id"], v["user_id"] = c.entry.EntityID, c.userID
		if _, err := db.Insert(c, "csv_profiles", v); err != nil {
			return nil, err
		}
		return csvProfileState(c, c.entry.EntityID)
	},
}
