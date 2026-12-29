// Package health follows health costs: which bills the health insurer refunded,
// and how much of the yearly franchise and co-payment is used.
package health

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
)

// maxFranchise is far above the highest one the law knows (2500), which may change.
const maxFranchise = 10_000_00

type PersonInput struct {
	// ID is "" for a new person.
	ID        string
	Name      string
	BirthYear *int64
	// Year is the one Franchise applies from.
	Year      int64
	Franchise int64
}

func ParsePerson(p *form.Parser) PersonInput {
	in := PersonInput{
		Name:      p.Str("name").Trim().Min(1, "Name is required.").Max(100, "Name must be at most 100 characters.").Get(),
		BirthYear: p.Opt("birthYear").Trim().Int(1900, 2200, "Enter a four-digit year."),
		Franchise: p.Str("franchise").Trim().Min(1, "Enter an amount.").Then().Amount(Currency, false),
	}
	if id := form.OptionalID(p, "id"); id != nil {
		in.ID = *id
	}
	if year := p.Str("year").Trim().Int(1900, 2200, "Enter a four-digit year."); year != nil {
		in.Year = *year
	}
	if in.Franchise < 0 || in.Franchise > maxFranchise {
		p.Fail("franchise", "Enter an amount between 0 and 10000.")
	}
	return in
}

// Person is a person with the franchises set for them, by year.
type Person struct {
	model.HealthPeople
	Franchises []YearAmount
}

func (p Person) State() audit.Snapshot {
	list := []audit.Snapshot{}
	for _, f := range p.Franchises {
		list = append(list, audit.Snapshot{"year": f.Year, "amount": f.Amount})
	}
	return audit.Snapshot{"name": p.Name, "birthYear": p.BirthYear, "franchises": list}
}

func people(ctx context.Context, userID, where string, args ...any) ([]Person, error) {
	rows, err := db.All[model.HealthPeople](ctx, "SELECT "+db.Cols[model.HealthPeople]("p")+" FROM health_people p WHERE p.user_id = ?"+where+" ORDER BY p.created_at, p.id",
		append([]any{userID}, args...)...)
	if err != nil {
		return nil, err
	}
	type franchise struct {
		PersonID string `db:"person_id"`
		YearAmount
	}
	set, err := db.All[franchise](ctx, "SELECT person_id, year, amount FROM health_franchises WHERE user_id = ? ORDER BY year, id", userID)
	if err != nil {
		return nil, err
	}
	byPerson := map[string][]YearAmount{}
	for _, f := range set {
		byPerson[f.PersonID] = append(byPerson[f.PersonID], f.YearAmount)
	}
	out := make([]Person, len(rows))
	for i, r := range rows {
		out[i] = Person{r, byPerson[r.ID]}
	}
	return out, nil
}

// FindPerson is nil when the user has no such person.
func FindPerson(ctx context.Context, userID, id string) (*Person, error) {
	found, err := people(ctx, userID, " AND p.id = ?", id)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

func existingPerson(ctx context.Context, userID, id string) (*Person, error) {
	p, err := FindPerson(ctx, userID, id)
	if err == nil && p == nil {
		err = errs.NotFound("Person")
	}
	return p, err
}

// AssertNameFree refuses a second person of the same name; exceptID is "" for a new one.
func AssertNameFree(ctx context.Context, userID, name, exceptID string) error {
	taken, err := db.First[string](ctx, "SELECT id FROM health_people WHERE user_id = ? AND name = ? AND id <> ? LIMIT 1", userID, name, exceptID)
	if err == nil && taken != nil {
		err = errs.ForField(errs.Conflict, "There is already a person with this name.", "name")
	}
	return err
}

// ReplaceFranchises sets the franchises of a person inside a transaction.
func ReplaceFranchises(ctx context.Context, userID, personID string, list []YearAmount) error {
	if _, err := db.Delete(ctx, "health_franchises", "user_id = ? AND person_id = ?", userID, personID); err != nil {
		return err
	}
	rows := []db.Values{}
	for _, f := range list {
		rows = append(rows, db.Values{"user_id": userID, "person_id": personID, "year": f.Year, "amount": f.Amount})
	}
	return db.InsertAll(ctx, "health_franchises", rows, "")
}

// SavePerson adds or changes a person. The franchise applies from the year on;
// one that is already in force is not written again, so that correcting an
// earlier year still reaches this one.
func SavePerson(ctx context.Context, userID string, in PersonInput) error {
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		if err := AssertNameFree(ctx, userID, in.Name, in.ID); err != nil {
			return err
		}
		values := db.Values{"name": in.Name, "birth_year": in.BirthYear}
		var before *Person
		id := in.ID
		var err error
		if id == "" {
			values["user_id"] = userID
			id, err = db.Insert(ctx, "health_people", values)
		} else {
			if before, err = existingPerson(ctx, userID, id); err != nil {
				return err
			}
			_, err = db.Update(ctx, "health_people", values, "user_id = ? AND id = ?", userID, id)
		}
		if err != nil {
			return err
		}
		var inForce *YearAmount
		if before != nil {
			inForce = franchiseIn(before.Franchises, in.Year)
		}
		if inForce == nil || inForce.Amount != in.Franchise {
			if _, err := db.Delete(ctx, "health_franchises", "user_id = ? AND person_id = ? AND year = ?", userID, id, in.Year); err != nil {
				return err
			}
			if _, err := db.Insert(ctx, "health_franchises", db.Values{"user_id": userID, "person_id": id, "year": in.Year, "amount": in.Franchise}); err != nil {
				return err
			}
		}
		after, err := existingPerson(ctx, userID, id)
		if err != nil {
			return err
		}
		if before != nil {
			return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "health_person.update", EntityID: id, Summary: &after.Name}, before.State(), after.State())
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "health_person.create", EntityID: id, Summary: &after.Name, After: after.State()})
		return err
	})
}

// AssertNoCosts: deleting a person would take their costs along.
func AssertNoCosts(ctx context.Context, userID, personID string) error {
	found, err := db.First[string](ctx, "SELECT id FROM health_costs WHERE user_id = ? AND person_id = ? LIMIT 1", userID, personID)
	if err == nil && found != nil {
		err = errs.New(errs.Conflict, "Delete the health costs of this person first.")
	}
	return err
}

func DeletePerson(ctx context.Context, userID, id string) error {
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		current, err := existingPerson(ctx, userID, id)
		if err != nil {
			return err
		}
		if err := AssertNoCosts(ctx, userID, id); err != nil {
			return err
		}
		if _, err := db.Delete(ctx, "health_people", "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		before := current.State()
		before["createdAt"] = current.CreatedAt.Ms()
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "health_person.delete", EntityID: id, Summary: &current.Name, Before: before})
		return err
	})
}
