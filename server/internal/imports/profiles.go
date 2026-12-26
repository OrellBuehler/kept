package imports

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/importers"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
)

type SavedCsvProfile struct {
	Name      string                      `json:"name"`
	Profile   importers.CsvMappingProfile `json:"profile"`
	UpdatedAt int64                       `json:"updatedAt"`
}

type OtherCsvProfile struct {
	AccountID   string                      `json:"accountId"`
	AccountName string                      `json:"accountName"`
	Name        string                      `json:"name"`
	Profile     importers.CsvMappingProfile `json:"profile"`
}

// GetCsvProfile is the account's saved mapping profile, or nil when there is
// none or it no longer validates.
func GetCsvProfile(ctx context.Context, userID, accountID string) (*SavedCsvProfile, error) {
	if _, err := ledger.GetAccount(ctx, userID, accountID, ""); err != nil {
		return nil, err
	}
	row, err := db.First[model.CsvProfile](ctx, "SELECT "+db.Cols[model.CsvProfile]("")+
		" FROM csv_profiles WHERE user_id = ? AND account_id = ? LIMIT 1", userID, accountID)
	if err != nil || row == nil {
		return nil, err
	}
	profile, ok := storedProfile(row.ID, row.Profile)
	if !ok {
		return nil, nil
	}
	return &SavedCsvProfile{Name: row.Name, Profile: profile, UpdatedAt: row.UpdatedAt.Ms()}, nil
}

func storedProfile(id, stored string) (importers.CsvMappingProfile, bool) {
	if !json.Valid([]byte(stored)) {
		log.Printf("csv profile %s is not valid JSON", id)
		return importers.CsvMappingProfile{}, false
	}
	profile, err := importers.ParseMappingProfile(json.RawMessage(stored))
	if err != nil {
		log.Printf("csv profile %s no longer validates", id)
		return importers.CsvMappingProfile{}, false
	}
	return profile, true
}

// ListOtherCsvProfiles are the profiles saved for the user's other accounts, to
// start a new mapping from.
func ListOtherCsvProfiles(ctx context.Context, userID, accountID string) ([]OtherCsvProfile, error) {
	rows, err := db.All[struct {
		ID          string `db:"id"`
		Name        string `db:"name"`
		Profile     string `db:"profile"`
		AccountID   string `db:"account_id"`
		AccountName string `db:"account_name"`
	}](ctx, "SELECT p.id, p.name, p.profile, a.id AS account_id, a.name AS account_name FROM csv_profiles p"+
		" INNER JOIN accounts a ON a.id = p.account_id WHERE p.user_id = ? AND a.user_id = ? AND p.account_id <> ?"+
		" ORDER BY a.name, a.id", userID, userID, accountID)
	if err != nil {
		return nil, err
	}
	out := []OtherCsvProfile{}
	for _, row := range rows {
		if profile, ok := storedProfile(row.ID, row.Profile); ok {
			out = append(out, OtherCsvProfile{AccountID: row.AccountID, AccountName: row.AccountName, Name: row.Name, Profile: profile})
		}
	}
	return out, nil
}

// SaveCsvProfile validates and stores the mapping of an account. profileJSON is
// untrusted.
func SaveCsvProfile(ctx context.Context, userID, accountID, name string, profileJSON json.RawMessage) (*SavedCsvProfile, error) {
	if _, err := ledger.GetAccount(ctx, userID, accountID, ""); err != nil {
		return nil, err
	}
	trimmed := js.Trim(name)
	if trimmed == "" || js.Len(trimmed) > 80 {
		return nil, errs.ForField(errs.Invalid, "Name must be between 1 and 80 characters.", "name")
	}
	profile, err := importers.ParseMappingProfile(profileJSON)
	if err != nil {
		var invalid *importers.ProfileError
		if errors.As(err, &invalid) {
			return nil, errs.ForField(errs.Invalid, strings.Join(invalid.Lines(), "; "), "profile")
		}
		return nil, err
	}
	serialized := jsonx.MarshalString(profile)
	row, err := db.TxValue(ctx, locks.Ledger(userID), func(ctx context.Context) (model.CsvProfile, error) {
		var saved model.CsvProfile
		owned, err := db.First[string](ctx, "SELECT id FROM accounts WHERE user_id = ? AND id = ? LIMIT 1", userID, accountID)
		if err != nil {
			return saved, err
		}
		if owned == nil {
			return saved, errs.NotFound("Account")
		}
		query := "SELECT " + db.Cols[model.CsvProfile]("") + " FROM csv_profiles WHERE user_id = ? AND account_id = ? LIMIT 1"
		previous, err := db.First[model.CsvProfile](ctx, query, userID, accountID)
		if err != nil {
			return saved, err
		}
		if _, err := db.InsertOn(ctx, "csv_profiles",
			db.Values{"user_id": userID, "account_id": accountID, "name": trimmed, "profile": serialized},
			"ON CONFLICT (account_id) DO UPDATE SET name = excluded.name, profile = excluded.profile, updated_at = excluded.updated_at"); err != nil {
			return saved, err
		}
		current, err := db.First[model.CsvProfile](ctx, query, userID, accountID)
		if err != nil {
			return saved, err
		}
		if current == nil {
			return saved, errs.NotFound("Account")
		}
		saved = *current
		entry := audit.Entry{UserID: userID, EntityID: saved.ID, Summary: &saved.Name}
		fields := []string{"accountId", "name", "profile"}
		if previous != nil {
			entry.Action = "csv_profile.update"
			return saved, audit.RecordUpdate(ctx, entry, audit.Pick(*previous, fields...), audit.Pick(saved, fields...))
		}
		entry.Action, entry.After = "csv_profile.create", audit.Pick(saved, fields...)
		_, err = audit.Record(ctx, entry)
		return saved, err
	})
	if err != nil {
		return nil, err
	}
	return &SavedCsvProfile{Name: row.Name, Profile: profile, UpdatedAt: row.UpdatedAt.Ms()}, nil
}
