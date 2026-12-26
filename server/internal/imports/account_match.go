package imports

import (
	"context"
	"errors"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/importers"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
)

const (
	ChooseAccountMessage   = "Choose the account this file belongs to."
	SeveralAccountsMessage = "This file has statements for several accounts. Choose the one to import."
)

// matchStatementAccounts are the accounts whose IBAN one of the statements names.
func matchStatementAccounts(statements []importers.NormalizedStatement, list []ledger.AccountView) []ledger.AccountView {
	byIban := map[string]ledger.AccountView{}
	for _, a := range list {
		if text(a.IBAN) != "" {
			byIban[iban.Normalize(*a.IBAN)] = a
		}
	}
	var matched []ledger.AccountView
	seen := jsonx.Set{}
	for _, s := range statements {
		if text(s.AccountIban) == "" {
			continue
		}
		if a, ok := byIban[iban.Normalize(*s.AccountIban)]; ok && !seen.Has(a.ID) {
			seen.Add(a.ID)
			matched = append(matched, a)
		}
	}
	return matched
}

// MatchStatementAccounts is the same for the watch folder.
func MatchStatementAccounts(statements []importers.NormalizedStatement, list []ledger.AccountView) []ledger.AccountView {
	return matchStatementAccounts(statements, list)
}

func activeAccounts(ctx context.Context, userID string) ([]ledger.AccountView, error) {
	list, err := ledger.ListAccounts(ctx, userID, "")
	return slices.DeleteFunc(list, func(a ledger.AccountView) bool { return a.Archived }), err
}

// readRows reads a csv or xlsx file; without a profile the settings are guessed.
func readRows(format string, data []byte, profile *importers.CsvMappingProfile) ([][]string, error) {
	var p importers.CsvMappingProfile
	if profile != nil {
		p = *profile
	}
	if format == "xlsx" {
		return importers.ReadXlsx(data, importers.XlsxOptions{DecimalSeparator: p.DecimalSeparator})
	}
	return importers.ReadCsv(data, importers.CsvOptions{Delimiter: p.Delimiter, Encoding: p.Encoding})
}

// matchProfileAccounts are the accounts whose saved column mapping names columns
// this csv or xlsx file has.
func matchProfileAccounts(ctx context.Context, userID, format string, data []byte, list []ledger.AccountView) ([]ledger.AccountView, error) {
	var fitting []ledger.AccountView
	var unreadable *importers.FormatError
	readable := false
	for _, account := range list {
		saved, err := GetCsvProfile(ctx, userID, account.ID)
		if err != nil {
			return nil, err
		}
		if saved == nil {
			continue
		}
		rows, err := readRows(format, data, &saved.Profile)
		if err != nil {
			// Not readable with these settings, so this is not the file's mapping.
			if errors.As(err, &unreadable) {
				continue
			}
			return nil, err
		}
		readable = true
		if importers.ProfileFitsHeader(rows, saved.Profile) {
			fitting = append(fitting, account)
		}
	}
	// Fails for a file that cannot be read at all.
	if !readable {
		if _, err := readRows(format, data, nil); err != nil {
			return nil, err
		}
	}
	return fitting, nil
}

// UploadAccount is the account a file belongs to, or what to ask the user.
type UploadAccount struct {
	AccountID *string `json:"accountId"`
	Message   string  `json:"message,omitempty"`
}

// FindUploadAccount finds the account an uploaded file belongs to: by the IBAN
// it names, by the one saved column mapping that fits it, or because the user
// has only one account.
func FindUploadAccount(ctx context.Context, userID string, file *form.File) (UploadAccount, error) {
	var none UploadAccount
	if err := AssertUploadSize(file); err != nil {
		return none, err
	}
	format, err := DetectFormat(file.Data)
	if err != nil {
		return none, err
	}
	list, err := activeAccounts(ctx, userID)
	if err != nil {
		return none, err
	}
	var matched []ledger.AccountView
	if IsStatementFormat(format) {
		var statements []importers.NormalizedStatement
		if statements, err = ParseStatementFile(format, file.Data); err == nil {
			matched = matchStatementAccounts(statements, list)
		}
	} else {
		matched, err = matchProfileAccounts(ctx, userID, format, file.Data, list)
	}
	var unreadable *importers.FormatError
	if errors.As(err, &unreadable) {
		return none, errs.ForField(errs.Invalid, unreadable.Message, "file")
	}
	if err != nil {
		return none, err
	}
	switch {
	case len(matched) == 1:
		return UploadAccount{AccountID: &matched[0].ID}, nil
	case IsStatementFormat(format) && len(matched) > 1:
		return UploadAccount{Message: SeveralAccountsMessage}, nil
	case len(list) == 1:
		return UploadAccount{AccountID: &list[0].ID}, nil
	}
	return UploadAccount{Message: ChooseAccountMessage}, nil
}

type MatchingAccount struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func onlyOne(matched []ledger.AccountView) *MatchingAccount {
	if len(matched) != 1 {
		return nil
	}
	return &MatchingAccount{matched[0].ID, matched[0].Name}
}

// FindMatchingAccount is, for a statement of another IBAN than the chosen
// account's, the one other account of the user that has it, or nil. A chosen
// account without an IBAN does not block the import, so there only an account in
// the statement's currency is named (one IBAN can cover several).
func FindMatchingAccount(ctx context.Context, userID string, preview *Preview) (*MatchingAccount, error) {
	if !IsStatementFormat(preview.Format) {
		return nil, nil
	}
	list, err := activeAccounts(ctx, userID)
	if err != nil {
		return nil, err
	}
	others := slices.DeleteFunc(list, func(a ledger.AccountView) bool { return a.ID == preview.Account.ID })
	if statement := preview.Statement; statement != nil {
		if text(preview.Account.IBAN) != "" {
			return nil, nil
		}
		others = slices.DeleteFunc(others, func(a ledger.AccountView) bool { return a.Currency != statement.Currency })
		return onlyOne(matchStatementAccounts([]importers.NormalizedStatement{{AccountIban: statement.AccountIban}}, others)), nil
	}
	if len(preview.Errors) == 0 {
		return nil, nil
	}
	meta, err := GetPendingMeta(ctx, userID, preview.PendingID)
	if err != nil {
		return nil, err
	}
	statements, err := parsedStatements(ctx, meta)
	if err != nil {
		// The preview already shows why the file cannot be parsed.
		var unreadable *importers.FormatError
		if errors.As(err, &unreadable) {
			return nil, nil
		}
		return nil, err
	}
	own := []ledger.AccountView{{ID: preview.Account.ID, IBAN: preview.Account.IBAN}}
	if len(matchStatementAccounts(statements, own)) > 0 {
		return nil, nil
	}
	return onlyOne(matchStatementAccounts(statements, others)), nil
}
