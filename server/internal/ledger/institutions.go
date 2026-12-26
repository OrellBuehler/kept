package ledger

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
)

type InstitutionView struct {
	ID           string  `db:"id" json:"id"`
	Name         string  `db:"name" json:"name"`
	BIC          *string `db:"bic" json:"bic"`
	Color        *string `db:"color" json:"color"`
	LogoVersion  *string `db:"logo_version" json:"logoVersion"`
	WebsiteURL   *string `db:"website_url" json:"websiteUrl"`
	AccountCount int64   `json:"accountCount"`
}

const institutionColumns = "id, name, bic, color, logo_version, website_url"

// InstitutionFields is a bank or provider in the change log.
func InstitutionFields(i InstitutionView) audit.Snapshot {
	return audit.Snapshot{"name": i.Name, "bic": i.BIC, "color": i.Color, "websiteUrl": i.WebsiteURL}
}

// mapInstitutionViolation: names are unique per user by the index on
// (user, name), so there is no check-then-write window.
func mapInstitutionViolation(err error) error {
	if errs.IsUniqueViolation(err) {
		return errs.ForField(errs.Conflict, "A bank or provider with this name already exists.", "name")
	}
	return err
}

func ListInstitutions(ctx context.Context, userID string) ([]InstitutionView, error) {
	type count struct {
		ID *string `db:"institution_id"`
		N  int64   `db:"n"`
	}
	counts, err := db.All[count](ctx, "SELECT institution_id, count(*) AS n FROM accounts WHERE user_id = ? GROUP BY institution_id", userID)
	if err != nil {
		return nil, err
	}
	n := map[string]int64{}
	for _, c := range counts {
		if c.ID != nil {
			n[*c.ID] = c.N
		}
	}
	list, err := db.All[InstitutionView](ctx, "SELECT "+institutionColumns+" FROM institutions WHERE user_id = ? ORDER BY name", userID)
	for i := range list {
		list[i].AccountCount = n[list[i].ID]
	}
	return list, err
}

func findInstitution(ctx context.Context, userID, id string) (*InstitutionView, error) {
	row, err := db.First[InstitutionView](ctx, "SELECT "+institutionColumns+" FROM institutions WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
	if err == nil && row == nil {
		err = errs.NotFound("Bank or provider")
	}
	return row, err
}

func GetInstitution(ctx context.Context, userID, id string) (*InstitutionView, error) {
	list, err := ListInstitutions(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, i := range list {
		if i.ID == id {
			return &i, nil
		}
	}
	return nil, errs.NotFound("Bank or provider")
}

func (in InstitutionInput) values() db.Values {
	return db.Values{"name": in.Name, "bic": in.BIC, "color": in.Color}
}

func CreateInstitution(ctx context.Context, userID string, in InstitutionInput) (*InstitutionView, error) {
	created, err := db.TxValue(ctx, "", func(ctx context.Context) (*InstitutionView, error) {
		v := in.values()
		v["user_id"], v["website_url"] = userID, in.WebsiteURL.Value
		id, err := db.Insert(ctx, "institutions", v)
		if err != nil {
			return nil, err
		}
		row, err := findInstitution(ctx, userID, id)
		if err != nil {
			return nil, err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "institution.create", EntityID: id, Summary: &row.Name, After: InstitutionFields(*row)})
		return row, err
	})
	return created, mapInstitutionViolation(err)
}

func UpdateInstitution(ctx context.Context, userID, id string, in InstitutionInput) (*InstitutionView, error) {
	err := db.Tx(ctx, func(ctx context.Context) error {
		before, err := findInstitution(ctx, userID, id)
		if err != nil {
			return err
		}
		next := *before
		next.Name, next.BIC, next.Color = in.Name, in.BIC, in.Color
		if in.WebsiteURL.Set {
			next.WebsiteURL = in.WebsiteURL.Value
		}
		v := in.values()
		v["website_url"] = next.WebsiteURL
		if _, err := db.Update(ctx, "institutions", v, "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "institution.update", EntityID: id, Summary: &in.Name},
			InstitutionFields(*before), InstitutionFields(next))
	})
	if err != nil {
		return nil, mapInstitutionViolation(err)
	}
	return GetInstitution(ctx, userID, id)
}

func DeleteInstitution(ctx context.Context, userID, id string) error {
	return db.Tx(ctx, func(ctx context.Context) error {
		found, err := findInstitution(ctx, userID, id)
		if err != nil {
			return err
		}
		accounts, err := db.Value[int64](ctx, "SELECT count(*) FROM accounts WHERE user_id = ? AND institution_id = ?", userID, id)
		if err != nil {
			return err
		}
		if accounts > 0 {
			return errs.New(errs.Conflict, "This bank or provider still has accounts. Move or delete them first.")
		}
		if _, err := db.Delete(ctx, "institutions", "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "institution.delete", EntityID: id, Summary: &found.Name, Before: InstitutionFields(*found)})
		return err
	})
}
