package revert

import (
	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/pension"
)

func certificateState(c *revertCtx, id string) (*state, error) {
	found, err := pension.FindCertificateInTx(c, c.userID, id)
	if err != nil || found == nil {
		return nil, err
	}
	deleted := pension.CertificateFields(found.Row, found.Early)
	deleted["createdAt"] = int64(found.Row.CreatedAt)
	return &state{found.Row.ID, pension.CertificateFields(found.Row, found.Early), deleted,
		audit.DatedSummary(found.AccountName, found.Row.AsOf)}, nil
}

func certificateValues(s *Snapshot) db.Values {
	return db.Values{
		"account_id": s.str("accountId"), "as_of": s.str("asOf"), "savings": s.num("savings"), "projected": s.num("projected"),
		"interest_bps": s.num("interestBps"), "yearly_pension": s.Get("yearlyPension"), "max_buy_in": s.Get("maxBuyIn"),
		"home_withdrawal": s.Get("homeWithdrawal"),
	}
}

// assertPlace: the account must still take certificates, and have none of that date.
func assertPlace(c *revertCtx, s *Snapshot, exceptID string) error {
	if err := pension.RequireAccountInTx(c, c.userID, s.str("accountId")); err != nil {
		return err
	}
	return pension.AssertDateFreeInTx(c, c.userID, s.str("accountId"), s.str("asOf"), exceptID)
}

func replaceEarly(c *revertCtx, certificateID string, list any) error {
	early, err := into[[]pension.EarlyRetirement](list)
	if err != nil {
		return err
	}
	return pension.ReplaceEarlyInTx(c, c.userID, certificateID, early)
}

var certificateEntity = entity{
	what: "The pension certificate",
	find: func(c *revertCtx) (*state, error) { return certificateState(c, c.entry.EntityID) },
	remove: func(c *revertCtx, current *state) error {
		return pension.RemoveCertificateInTx(c, c.userID, current.id)
	},
	update: func(c *revertCtx, current *state, values *Snapshot) (*state, error) {
		next, err := asSnapshot(values.over(current.fields))
		if err != nil {
			return nil, err
		}
		if err := assertPlace(c, next, current.id); err != nil {
			return nil, err
		}
		if _, err := db.Update(c, "pension_certificates", certificateValues(next), "user_id = ? AND id = ?", c.userID, current.id); err != nil {
			return nil, err
		}
		if values.has("early") {
			if err := replaceEarly(c, current.id, next.Get("early")); err != nil {
				return nil, err
			}
		}
		return certificateState(c, current.id)
	},
	restore: func(c *revertCtx, saved *Snapshot) (*state, error) {
		if err := assertPlace(c, saved, ""); err != nil {
			return nil, err
		}
		v := certificateValues(saved)
		v["id"], v["user_id"] = c.entry.EntityID, c.userID
		keep(v, saved, "createdAt")
		if _, err := db.Insert(c, "pension_certificates", v); err != nil {
			return nil, err
		}
		if err := replaceEarly(c, c.entry.EntityID, saved.Get("early")); err != nil {
			return nil, err
		}
		return certificateState(c, c.entry.EntityID)
	},
}

var profileColumns = map[string]string{
	"birthMonth": "birth_month", "ahvSource": "ahv_source", "ahvMonthly": "ahv_monthly", "ahvIncome": "ahv_income",
	"ahvMissingYears": "ahv_missing_years", "monthlySpending": "monthly_spending",
	"canton": "canton", "married": "married",
}

var profileHandler = handler{
	lock:    lockedBy(locks.Ledger),
	blocker: unblocked,
	revert: func(c *revertCtx) (inverse, error) {
		var out inverse
		before, after, err := bothSnapshots(c.entry)
		if err != nil {
			return out, err
		}
		current, err := db.First[pension.Profile](c, "SELECT "+db.Cols[pension.Profile]("")+" FROM pension_profiles WHERE user_id = ? LIMIT 1", c.userID)
		if err != nil {
			return out, err
		}
		if current == nil {
			return out, conflict("The pension details no longer exist.")
		}
		if err := assertUnchanged(pension.ProfileFields(*current), after, "The pension details"); err != nil {
			return out, err
		}
		if _, err := db.Update(c, "pension_profiles", present(before, profileColumns), "user_id = ?", c.userID); err != nil {
			return out, err
		}
		return inverse{action: "pension_profile.update", entityID: c.entry.EntityID, summary: c.entry.Summary,
			before: after.values(), after: before.values()}, nil
	},
}
