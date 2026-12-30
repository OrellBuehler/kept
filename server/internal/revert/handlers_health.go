package revert

import (
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/health"
	"github.com/OrellBuehler/kept/server/internal/model"
)

func healthPersonState(c *revertCtx) (*state, error) {
	found, err := health.FindPerson(c, c.userID, c.entry.EntityID)
	if err != nil || found == nil {
		return nil, err
	}
	deleted := found.State()
	deleted["createdAt"] = found.CreatedAt.Ms()
	return &state{found.ID, found.State(), deleted, &found.Name}, nil
}

func setFranchises(c *revertCtx, saved *Snapshot) error {
	list, err := into[[]health.YearAmount](saved.Get("franchises"))
	if err != nil {
		return err
	}
	return health.ReplaceFranchises(c, c.userID, c.entry.EntityID, list)
}

var healthPersonEntity = entity{
	what: "The person",
	find: healthPersonState,
	remove: func(c *revertCtx, current *state) error {
		if err := health.AssertNoCosts(c, c.userID, current.id); err != nil {
			return asConflict(err)
		}
		_, err := db.Delete(c, "health_people", "user_id = ? AND id = ?", c.userID, current.id)
		return err
	},
	update: func(c *revertCtx, current *state, values *Snapshot) (*state, error) {
		next, err := asSnapshot(values.over(current.fields))
		if err != nil {
			return nil, err
		}
		if err := health.AssertNameFree(c, c.userID, next.str("name"), current.id); err != nil {
			return nil, asConflict(err)
		}
		v := db.Values{"name": next.str("name"), "birth_year": next.Get("birthYear")}
		if _, err := db.Update(c, "health_people", v, "user_id = ? AND id = ?", c.userID, current.id); err != nil {
			return nil, err
		}
		if err := setFranchises(c, next); err != nil {
			return nil, err
		}
		return healthPersonState(c)
	},
	restore: func(c *revertCtx, saved *Snapshot) (*state, error) {
		if err := health.AssertNameFree(c, c.userID, saved.str("name"), ""); err != nil {
			return nil, asConflict(err)
		}
		v := db.Values{"id": c.entry.EntityID, "user_id": c.userID, "name": saved.str("name"), "birth_year": saved.Get("birthYear")}
		keep(v, saved, "createdAt")
		if _, err := db.Insert(c, "health_people", v); err != nil {
			return nil, err
		}
		if err := setFranchises(c, saved); err != nil {
			return nil, err
		}
		return healthPersonState(c)
	},
}

var healthCostColumns = map[string]string{
	"personId": "person_id", "billId": "bill_id", "treatmentDate": "treatment_date", "provider": "provider", "amount": "amount",
	"coverage": "coverage", "payer": "payer", "submittedOn": "submitted_on", "franchisePart": "franchise_part", "coPayment": "co_payment",
	"notCovered": "not_covered", "refundTransactionId": "refund_transaction_id", "refunded": "refunded", "note": "note",
}

func healthCostState(c *revertCtx) (*state, error) {
	found, err := health.FindCost(c, c.userID, c.entry.EntityID)
	if err != nil || found == nil {
		return nil, err
	}
	deleted := health.CostState(*found)
	deleted["createdAt"] = found.CreatedAt.Ms()
	return &state{found.ID, health.CostState(*found), deleted, health.CostSummary(*found)}, nil
}

// checkedHealthCost refuses saved values that do not hold any more, such as a
// person or a payment that is gone. The write is already done: a refusal rolls it back.
func checkedHealthCost(c *revertCtx) (*state, error) {
	found, err := db.First[model.HealthCost](c, "SELECT "+db.Cols[model.HealthCost]("")+" FROM health_costs WHERE user_id = ? AND id = ? LIMIT 1", c.userID, c.entry.EntityID)
	if err != nil {
		return nil, err
	}
	if err := health.Check(c, c.userID, *found); err != nil {
		return nil, asConflict(err)
	}
	return healthCostState(c)
}

// dropMissing leaves out a bill or payment that is gone: the cost is worth restoring without it.
func dropMissing(c *revertCtx, v db.Values) error {
	for _, ref := range []struct{ column, table, warning string }{
		{"bill_id", "bills", "The bill of this cost no longer exists."},
		{"refund_transaction_id", "transactions", "The payment with the refund no longer exists."},
	} {
		if id, ok := v[ref.column].(string); ok {
			ok, err := exists(c, ref.table, c.userID, id)
			if err != nil {
				return err
			}
			if !ok {
				v[ref.column] = nil
				c.warnings = append(c.warnings, ref.warning)
			}
		}
	}
	return nil
}

func assertHealthPerson(c *revertCtx, v db.Values) error {
	id, ok := v["person_id"].(string)
	if !ok {
		return nil
	}
	found, err := exists(c, "health_people", c.userID, id)
	if err == nil && !found {
		err = conflict("The person of this cost no longer exists.")
	}
	return err
}

var healthCostEntity = entity{
	what: "The health cost",
	find: healthCostState,
	remove: func(c *revertCtx, current *state) error {
		_, err := db.Delete(c, "health_costs", "user_id = ? AND id = ?", c.userID, current.id)
		return err
	},
	update: func(c *revertCtx, current *state, values *Snapshot) (*state, error) {
		v := present(values, healthCostColumns)
		if err := assertHealthPerson(c, v); err != nil {
			return nil, err
		}
		if err := dropMissing(c, v); err != nil {
			return nil, err
		}
		if _, err := db.Update(c, "health_costs", v, "user_id = ? AND id = ?", c.userID, current.id); err != nil {
			return nil, err
		}
		return checkedHealthCost(c)
	},
	restore: func(c *revertCtx, saved *Snapshot) (*state, error) {
		v := present(saved, healthCostColumns)
		if err := assertHealthPerson(c, v); err != nil {
			return nil, err
		}
		if err := dropMissing(c, v); err != nil {
			return nil, err
		}
		v["id"], v["user_id"] = c.entry.EntityID, c.userID
		keep(v, saved, "createdAt")
		if _, err := db.Insert(c, "health_costs", v); err != nil {
			return nil, err
		}
		return checkedHealthCost(c)
	},
}
