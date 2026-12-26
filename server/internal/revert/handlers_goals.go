package revert

import (
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/goals"
)

func goalState(c *revertCtx) (*state, error) {
	found, err := goals.FindGoal(c, c.userID, c.entry.EntityID)
	if err != nil || found == nil {
		return nil, err
	}
	deleted := goals.State(found.SavingsGoal, found.Currency)
	deleted["seq"], deleted["createdAt"] = found.Seq, found.CreatedAt.Ms()
	return &state{found.ID, goals.State(found.SavingsGoal, found.Currency), deleted, &found.Name}, nil
}

// goalValues are the saved values as columns, on an account that can still take them.
func goalValues(c *revertCtx, saved *Snapshot) (db.Values, error) {
	account, err := db.First[struct {
		Type     string `db:"type"`
		Currency string `db:"currency"`
	}](c, "SELECT type, currency FROM accounts WHERE user_id = ? AND id = ? LIMIT 1", c.userID, saved.str("accountId"))
	switch {
	case err != nil:
		return nil, err
	case account == nil:
		return nil, conflict("The account of this goal no longer exists.")
	case account.Currency != saved.str("currency"):
		return nil, conflict("The account has another currency now.")
	case !goals.IsGoalAccountType(account.Type):
		return nil, conflict("The account can no longer have a savings goal.")
	}
	return db.Values{"account_id": saved.str("accountId"), "name": saved.str("name"), "target": saved.num("target"), "target_date": saved.strPtr("targetDate")}, nil
}

var goalEntity = entity{
	what: "The savings goal",
	find: goalState,
	remove: func(c *revertCtx, current *state) error {
		_, err := db.Delete(c, "savings_goals", "user_id = ? AND id = ?", c.userID, current.id)
		return err
	},
	update: func(c *revertCtx, current *state, values *Snapshot) (*state, error) {
		next, err := asSnapshot(values.over(current.fields))
		if err != nil {
			return nil, err
		}
		v, err := goalValues(c, next)
		if err != nil {
			return nil, err
		}
		if _, err := db.Update(c, "savings_goals", v, "user_id = ? AND id = ?", c.userID, current.id); err != nil {
			return nil, err
		}
		return goalState(c)
	},
	restore: func(c *revertCtx, saved *Snapshot) (*state, error) {
		v, err := goalValues(c, saved)
		if err != nil {
			return nil, err
		}
		if err := goals.AssertGoalRoom(c, c.userID); err != nil {
			return nil, asConflict(err)
		}
		v["id"], v["user_id"] = c.entry.EntityID, c.userID
		keep(v, saved, "seq", "createdAt")
		if _, err := db.Insert(c, "savings_goals", v); err != nil {
			return nil, err
		}
		return goalState(c)
	},
}
