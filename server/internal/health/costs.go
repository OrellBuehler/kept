package health

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
)

const (
	noteMaxLength = 500
	maxAmount     = 1_000_000_000_00
)

type CostInput struct {
	PersonID      string
	BillID        *string
	TreatmentDate string
	Provider      string
	Amount        int64
	Coverage      string
	Payer         string
	SubmittedOn   *string
	Note          *string
}

func ParseCost(p *form.Parser) CostInput {
	in := CostInput{
		PersonID:      form.ID(p, "personId"),
		BillID:        form.OptionalID(p, "billId"),
		TreatmentDate: form.Date(p, "treatmentDate"),
		Provider:      p.Str("provider").Trim().Min(1, "Enter who treated you.").Max(140, "Must be at most 140 characters.").Get(),
		Amount:        p.Str("amount").Trim().Min(1, "Enter an amount.").Then().Amount(Currency, true),
		Coverage:      p.Str("coverage").OneOf(Coverages, "Choose how it is insured.").Get(),
		Payer:         p.Str("payer").OneOf(Payers, "Choose who paid the bill.").Get(),
		SubmittedOn:   form.OptionalDate(p, "submittedOn"),
		Note:          form.OptionalText(p, "note", noteMaxLength, "Note"),
	}
	if in.Amount < 0 || in.Amount > maxAmount {
		p.Fail("amount", form.BadAmount)
	}
	return in
}

func (in CostInput) values() db.Values {
	return db.Values{"person_id": in.PersonID, "bill_id": in.BillID, "treatment_date": in.TreatmentDate, "provider": in.Provider,
		"amount": in.Amount, "coverage": in.Coverage, "payer": in.Payer, "submitted_on": in.SubmittedOn, "note": in.Note}
}

// StatementInput is what the insurer's statement says about a cost, and the
// payment that brought the refund.
type StatementInput struct {
	ID                  string
	FranchisePart       int64
	CoPayment           int64
	NotCovered          int64
	RefundTransactionID *string
	// Refunded: with a payment that is not in Kept.
	Refunded bool
}

func ParseStatement(p *form.Parser) StatementInput {
	part := func(name string) int64 {
		v := p.Opt(name).Trim().Default("0").Amount(Currency, false)
		if v < 0 || v > maxAmount {
			p.Fail(name, form.BadAmount)
		}
		return v
	}
	return StatementInput{
		ID: form.ID(p, "id"), FranchisePart: part("franchisePart"), CoPayment: part("coPayment"), NotCovered: part("notCovered"),
		RefundTransactionID: form.OptionalID(p, "refundTransactionId"), Refunded: p.Checkbox("refunded"),
	}
}

// CostState is a cost in the change log.
func CostState(c model.HealthCost) audit.Snapshot {
	return audit.Snapshot{"personId": c.PersonID, "billId": c.BillID, "treatmentDate": c.TreatmentDate, "provider": c.Provider,
		"amount": c.Amount, "coverage": c.Coverage, "payer": c.Payer, "submittedOn": c.SubmittedOn,
		"franchisePart": c.FranchisePart, "coPayment": c.CoPayment, "notCovered": c.NotCovered,
		"refundTransactionId": c.RefundTransactionID, "refunded": c.Refunded, "note": c.Note}
}

func CostSummary(c model.HealthCost) *string { return audit.DatedSummary(c.Provider, c.TreatmentDate) }

// FindCost is nil when the user has no such cost.
func FindCost(ctx context.Context, userID, id string) (*model.HealthCost, error) {
	return db.First[model.HealthCost](ctx, "SELECT "+db.Cols[model.HealthCost]("")+" FROM health_costs WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
}

// TreatmentOfBill is the latest treatment a bill is stored for, nil when it is no health cost.
func TreatmentOfBill(ctx context.Context, userID, billID string) (*string, error) {
	return db.First[string](ctx, "SELECT treatment_date FROM health_costs WHERE user_id = ? AND bill_id = ? ORDER BY treatment_date DESC LIMIT 1", userID, billID)
}

func existingCost(ctx context.Context, userID, id string) (*model.HealthCost, error) {
	c, err := FindCost(ctx, userID, id)
	if err == nil && c == nil {
		err = errs.NotFound("Health cost")
	}
	return c, err
}

// Check says whether a cost can be stored as it is: what it points at is the
// user's own, and the parts of a statement fit the cost.
func Check(ctx context.Context, userID string, c model.HealthCost) error {
	if person, err := FindPerson(ctx, userID, c.PersonID); err != nil {
		return err
	} else if person == nil {
		return errs.ForField(errs.Invalid, "Choose a person.", "personId")
	}
	if c.BillID != nil {
		found, err := db.First[string](ctx, "SELECT id FROM bills WHERE user_id = ? AND id = ? LIMIT 1", userID, *c.BillID)
		if err != nil {
			return err
		}
		if found == nil {
			return errs.ForField(errs.Invalid, "This bill no longer exists.", "billId")
		}
	}
	if !settled(c) {
		return nil
	}
	own := *c.FranchisePart + deref(c.CoPayment) + deref(c.NotCovered)
	switch {
	case c.Coverage == "none":
		return errs.ForField(errs.Invalid, "The insurer pays nothing for this cost.", "franchisePart")
	case c.Coverage != "basic" && (*c.FranchisePart != 0 || deref(c.CoPayment) != 0):
		return errs.ForField(errs.Invalid, "This cost does not count towards the franchise.", "franchisePart")
	case own > c.Amount:
		return errs.ForField(errs.Invalid, "Together this is more than the cost.", "franchisePart")
	}
	if c.RefundTransactionID == nil {
		return nil
	}
	if c.Payer == "insurer" || own == c.Amount {
		return errs.ForField(errs.Invalid, "There is nothing to refund.", "refundTransactionId")
	}
	payment, err := db.First[struct {
		Amount   int64  `db:"amount"`
		Currency string `db:"currency"`
	}](ctx, "SELECT amount, currency FROM transactions WHERE user_id = ? AND id = ? LIMIT 1", userID, *c.RefundTransactionID)
	switch {
	case err != nil:
		return err
	case payment == nil:
		return errs.ForField(errs.Invalid, "This payment no longer exists.", "refundTransactionId")
	case payment.Amount <= 0 || payment.Currency != Currency:
		return errs.ForField(errs.Invalid, "Choose a payment you received in CHF.", "refundTransactionId")
	}
	return nil
}

func CreateCost(ctx context.Context, userID string, in CostInput) (string, error) {
	return db.TxValue(ctx, locks.Ledger(userID), func(ctx context.Context) (string, error) {
		values := in.values()
		values["user_id"] = userID
		if err := Check(ctx, userID, model.HealthCost{PersonID: in.PersonID, BillID: in.BillID}); err != nil {
			return "", err
		}
		created, err := db.InsertRow[model.HealthCost](ctx, "health_costs", values)
		if err != nil {
			return "", err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "health_cost.create", EntityID: created.ID, Summary: CostSummary(*created), After: CostState(*created)})
		return created.ID, err
	})
}

// change checks and writes values to a cost and records it.
func change(ctx context.Context, userID, id string, values func(current model.HealthCost) (db.Values, error)) error {
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		current, err := existingCost(ctx, userID, id)
		if err != nil {
			return err
		}
		set, err := values(*current)
		if err != nil {
			return err
		}
		updated, err := db.UpdateRows[model.HealthCost](ctx, "health_costs", set, "user_id = ? AND id = ?", userID, id)
		if err != nil {
			return err
		}
		if len(updated) == 0 {
			return errs.ChangedMeanwhile()
		}
		// A refusal rolls the update back.
		if err := Check(ctx, userID, updated[0]); err != nil {
			return err
		}
		return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "health_cost.update", EntityID: id, Summary: CostSummary(updated[0])},
			CostState(*current), CostState(updated[0]))
	})
}

func UpdateCost(ctx context.Context, userID, id string, in CostInput) error {
	return change(ctx, userID, id, func(current model.HealthCost) (db.Values, error) {
		if settled(current) {
			const problem = "Remove the insurer's statement first."
			switch {
			case in.Coverage != current.Coverage:
				return nil, errs.ForField(errs.Conflict, problem, "coverage")
			case in.Payer != current.Payer:
				return nil, errs.ForField(errs.Conflict, problem, "payer")
			case in.Amount < *current.FranchisePart+deref(current.CoPayment)+deref(current.NotCovered):
				return nil, errs.ForField(errs.Conflict, "The insurer's statement says you carry more than this. Change that first.", "amount")
			}
		}
		return in.values(), nil
	})
}

// SetStatement enters or changes what the insurer's statement says.
func SetStatement(ctx context.Context, userID string, in StatementInput) error {
	return change(ctx, userID, in.ID, func(current model.HealthCost) (db.Values, error) {
		return db.Values{"franchise_part": in.FranchisePart, "co_payment": in.CoPayment, "not_covered": in.NotCovered,
			"refund_transaction_id": in.RefundTransactionID,
			"refunded":              in.Refunded && in.RefundTransactionID == nil && current.Payer == "me"}, nil
	})
}

func RemoveStatement(ctx context.Context, userID, id string) error {
	return change(ctx, userID, id, func(model.HealthCost) (db.Values, error) {
		return db.Values{"franchise_part": nil, "co_payment": nil, "not_covered": nil, "refund_transaction_id": nil, "refunded": false}, nil
	})
}

// MarkSubmitted notes that a bill went to the insurer today.
func MarkSubmitted(ctx context.Context, userID, id string) error {
	return change(ctx, userID, id, func(current model.HealthCost) (db.Values, error) {
		if settled(current) || current.SubmittedOn != nil || current.Payer == "insurer" || current.Coverage == "none" {
			return nil, errs.New(errs.Conflict, "This cost does not wait to be sent in.")
		}
		return db.Values{"submitted_on": clock.Today()}, nil
	})
}

func DeleteCost(ctx context.Context, userID, id string) error {
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		current, err := existingCost(ctx, userID, id)
		if err != nil {
			return err
		}
		if _, err := db.Delete(ctx, "health_costs", "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		before := CostState(*current)
		before["createdAt"] = current.CreatedAt.Ms()
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "health_cost.delete", EntityID: id, Summary: CostSummary(*current), Before: before})
		return err
	})
}
