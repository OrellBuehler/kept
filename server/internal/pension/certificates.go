package pension

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
)

// StoredCertificate is a certificate as it is stored: its row, its early values
// and its account's name.
type StoredCertificate struct {
	Row         model.PensionCertificate `json:"row"`
	Early       []EarlyRetirement        `json:"early"`
	AccountName string                   `json:"accountName"`
}

func CertificateDateTaken() error {
	return errs.ForField(errs.Conflict, "This account already has a certificate of this date.", "asOf")
}

var problemFields = map[string]string{ProjectedTooLow: "projected", AfterRetirement: "asOf", EarlyTooHigh: "earlyCapital"}

// ProblemOf is CertificateProblem; without a birth month only what does not
// depend on the age.
func ProblemOf(c Certificate, birthMonth *string) *string {
	if birthMonth != nil {
		return CertificateProblem(c, *birthMonth)
	}
	// Somebody of about 40 and no interest: nothing is left that the age changes.
	c.InterestBps = 0
	return CertificateProblem(c, monthText((number(c.AsOf, 0)-40)*12))
}

// CertificateFields is a certificate and its early values in the change log.
func CertificateFields(row model.PensionCertificate, early []EarlyRetirement) audit.Snapshot {
	list := []audit.Snapshot{}
	for _, e := range early {
		list = append(list, audit.Snapshot{"age": e.Age, "capital": e.Capital, "yearlyPension": e.YearlyPension})
	}
	return audit.Snapshot{"accountId": row.AccountID, "asOf": row.AsOf, "savings": row.Savings, "projected": row.Projected,
		"interestBps": row.InterestBps, "yearlyPension": row.YearlyPension, "maxBuyIn": row.MaxBuyIn,
		"homeWithdrawal": row.HomeWithdrawal, "early": list}
}

type certificateRow struct {
	model.PensionCertificate
	AccountName string `db:"account_name"`
}

var certificateQuery = "SELECT " + db.Cols[model.PensionCertificate]("c") +
	", a.name AS account_name FROM pension_certificates c JOIN accounts a ON a.id = c.account_id "

// FindCertificateInTx is nil when the user has no such certificate.
func FindCertificateInTx(ctx context.Context, userID, id string) (*StoredCertificate, error) {
	found, err := db.First[certificateRow](ctx, certificateQuery+"WHERE c.user_id = ? AND c.id = ? LIMIT 1", userID, id)
	if err != nil || found == nil {
		return nil, err
	}
	early, err := db.All[EarlyRetirement](ctx, "SELECT age, capital, yearly_pension FROM pension_early_values WHERE user_id = ? AND certificate_id = ? ORDER BY age", userID, id)
	if err != nil {
		return nil, err
	}
	return &StoredCertificate{found.PensionCertificate, early, found.AccountName}, nil
}

// ListCertificates is all of the user's certificates, newest first.
func ListCertificates(ctx context.Context, userID string, birthMonth *string) ([]CertificateView, error) {
	rows, err := db.All[certificateRow](ctx, certificateQuery+"WHERE c.user_id = ? AND a.user_id = ? ORDER BY c.as_of DESC, a.name, c.id", userID, userID)
	if err != nil {
		return nil, err
	}
	type value struct {
		CertificateID string `db:"certificate_id"`
		EarlyRetirement
	}
	values, err := db.All[value](ctx, "SELECT certificate_id, age, capital, yearly_pension FROM pension_early_values WHERE user_id = ? ORDER BY certificate_id, age", userID)
	if err != nil {
		return nil, err
	}
	early := map[string][]EarlyRetirement{}
	for _, v := range values {
		early[v.CertificateID] = append(early[v.CertificateID], v.EarlyRetirement)
	}
	out := []CertificateView{}
	for _, r := range rows {
		list := early[r.ID]
		if list == nil {
			list = []EarlyRetirement{}
		}
		c := Certificate{r.AsOf, r.Savings, r.Projected, r.InterestBps, r.YearlyPension, list}
		out = append(out, CertificateView{
			ID: r.ID, AccountID: r.AccountID, AccountName: r.AccountName, AsOf: r.AsOf, Savings: r.Savings, Projected: r.Projected,
			InterestBps: r.InterestBps, YearlyPension: r.YearlyPension, MaxBuyIn: r.MaxBuyIn, HomeWithdrawal: r.HomeWithdrawal,
			Early: list, Problem: ProblemOf(c, birthMonth),
		})
	}
	return out, nil
}

// RequireAccountInTx: certificates belong to the user's own pension accounts in CHF.
func RequireAccountInTx(ctx context.Context, userID, accountID string) error {
	type account struct {
		Type     string `db:"type"`
		Currency string `db:"currency"`
	}
	a, err := db.First[account](ctx, "SELECT type, currency FROM accounts WHERE user_id = ? AND id = ? LIMIT 1", userID, accountID)
	switch {
	case err != nil:
		return err
	case a == nil:
		return errs.NotFound("Account")
	case a.Type != "pension" || a.Currency != Currency:
		return errs.ForField(errs.Invalid, "Choose a pension account in CHF.", "accountId")
	}
	return nil
}

// AssertDateFreeInTx refuses a second certificate of one account and date;
// exceptID is "" for a new certificate.
func AssertDateFreeInTx(ctx context.Context, userID, accountID, asOf, exceptID string) error {
	taken, err := db.First[string](ctx, "SELECT id FROM pension_certificates WHERE user_id = ? AND account_id = ? AND as_of = ? AND id <> ? LIMIT 1",
		userID, accountID, asOf, exceptID)
	if err == nil && taken != nil {
		err = CertificateDateTaken()
	}
	return err
}

func ReplaceEarlyInTx(ctx context.Context, userID, certificateID string, early []EarlyRetirement) error {
	if _, err := db.Delete(ctx, "pension_early_values", "user_id = ? AND certificate_id = ?", userID, certificateID); err != nil {
		return err
	}
	rows := []db.Values{}
	for _, e := range early {
		rows = append(rows, db.Values{"user_id": userID, "certificate_id": certificateID, "age": e.Age, "capital": e.Capital, "yearly_pension": e.YearlyPension})
	}
	return db.InsertAll(ctx, "pension_early_values", rows, "")
}

func createAccount(ctx context.Context, userID, name string) (string, error) {
	fill := false
	account, err := ledger.CreateAccount(ctx, userID, ledger.AccountInput{
		Name: name, Type: "pension", Currency: Currency, ShareBps: 10_000, DepositIBAN: ledger.Of(nil), FillFromTransfers: &fill,
	})
	if err != nil {
		return "", err
	}
	return account.ID, nil
}

const balanceNote = "From the pension certificate"

type balance struct {
	ID     string  `db:"id"`
	Source string  `db:"source"`
	Amount int64   `db:"amount"`
	Note   *string `db:"note"`
}

func balancesOn(ctx context.Context, userID, accountID, date string) ([]balance, error) {
	return db.All[balance](ctx, "SELECT id, source, amount, note FROM balance_snapshots WHERE user_id = ? AND account_id = ? AND date = ?", userID, accountID, date)
}

// recordBalance records the savings as the account's balance of that day when
// it has none. The balance an earlier version of the certificate recorded moves
// along; one the user entered or changed stays. True when the account keeps a
// different one.
func recordBalance(ctx context.Context, userID string, before *model.PensionCertificate, accountID, asOf string, savings int64) (bool, error) {
	if before != nil && (before.AccountID != accountID || before.AsOf != asOf || before.Savings != savings) {
		stored, err := balancesOn(ctx, userID, before.AccountID, before.AsOf)
		if err != nil {
			return false, err
		}
		for _, s := range stored {
			if s.Source == "manual" && s.Amount == before.Savings && s.Note != nil && *s.Note == balanceNote {
				if err := ledger.DeleteSnapshot(ctx, userID, s.ID); err != nil {
					return false, err
				}
				break
			}
		}
	}
	stored, err := balancesOn(ctx, userID, accountID, asOf)
	if err != nil {
		return false, err
	}
	if len(stored) > 0 {
		// As in the balances: a balance typed by hand wins over an imported one.
		counted := stored[0]
		for _, s := range stored {
			if s.Source == "manual" {
				counted = s
				break
			}
		}
		return counted.Amount != savings, nil
	}
	note := balanceNote
	_, err = ledger.CreateSnapshot(ctx, userID, accountID, ledger.SnapshotInput{Date: asOf, Amount: savings, Note: &note})
	return false, err
}

type Saved struct {
	CertificateID string `json:"certificateId"`
	AccountID     string `json:"accountId"`
	// BalanceKept: the account had another balance on that day, which stays.
	BalanceKept bool `json:"balanceKept"`
}

// SaveCertificate creates a certificate or replaces the one of in.ID, early
// values included.
func SaveCertificate(ctx context.Context, userID string, in CertificateInput) (Saved, error) {
	saved, err := db.TxValue(ctx, locks.Ledger(userID), func(ctx context.Context) (Saved, error) {
		var out Saved
		var before *StoredCertificate
		if in.ID != nil {
			found, err := FindCertificateInTx(ctx, userID, *in.ID)
			if err != nil {
				return out, err
			}
			if found == nil {
				return out, errs.NotFound("Certificate")
			}
			before = found
		}
		birthMonth, err := BirthMonth(ctx, userID)
		if err != nil {
			return out, err
		}
		certificate := Certificate{in.AsOf, in.Savings, in.Projected, in.InterestBps, in.YearlyPension, in.Early}
		if problem := ProblemOf(certificate, birthMonth); problem != nil {
			return out, errs.ForField(errs.Invalid, CertificateProblems[*problem], problemFields[*problem])
		}
		accountID := ""
		if in.AccountID != nil {
			accountID = *in.AccountID
		} else {
			name := ""
			if in.AccountName != nil {
				name = *in.AccountName
			}
			if accountID, err = createAccount(ctx, userID, name); err != nil {
				return out, err
			}
		}
		if err := RequireAccountInTx(ctx, userID, accountID); err != nil {
			return out, err
		}
		except := ""
		if in.ID != nil {
			except = *in.ID
		}
		if err := AssertDateFreeInTx(ctx, userID, accountID, in.AsOf, except); err != nil {
			return out, err
		}
		values := db.Values{
			"account_id": accountID, "as_of": in.AsOf, "savings": in.Savings, "projected": in.Projected, "interest_bps": in.InterestBps,
			"yearly_pension": in.YearlyPension, "max_buy_in": in.MaxBuyIn, "home_withdrawal": in.HomeWithdrawal,
		}
		var certificateID string
		var previous *model.PensionCertificate
		if before != nil {
			certificateID, previous = before.Row.ID, &before.Row
			_, err = db.Update(ctx, "pension_certificates", values, "user_id = ? AND id = ?", userID, certificateID)
		} else {
			values["user_id"] = userID
			certificateID, err = db.Insert(ctx, "pension_certificates", values)
		}
		if err != nil {
			return out, err
		}
		if err := ReplaceEarlyInTx(ctx, userID, certificateID, in.Early); err != nil {
			return out, err
		}
		kept, err := recordBalance(ctx, userID, previous, accountID, in.AsOf, in.Savings)
		if err != nil {
			return out, err
		}
		after, err := FindCertificateInTx(ctx, userID, certificateID)
		if err != nil {
			return out, err
		}
		if after == nil {
			return out, errs.ChangedMeanwhile()
		}
		entry := audit.Entry{UserID: userID, EntityID: certificateID, Summary: audit.DatedSummary(after.AccountName, after.Row.AsOf)}
		fields := CertificateFields(after.Row, after.Early)
		if before != nil {
			entry.Action = "pension_certificate.update"
			err = audit.RecordUpdate(ctx, entry, CertificateFields(before.Row, before.Early), fields)
		} else {
			entry.Action, entry.After = "pension_certificate.create", fields
			_, err = audit.Record(ctx, entry)
		}
		return Saved{certificateID, accountID, kept}, err
	})
	if errs.IsUniqueViolationOn(err, "pension_certificates_account_date_uq", "pension_certificates", "account_id", "as_of") {
		err = CertificateDateTaken()
	}
	return saved, err
}

// RemoveCertificateInTx deletes the row; the early values cascade with it.
func RemoveCertificateInTx(ctx context.Context, userID, id string) error {
	_, err := db.Delete(ctx, "pension_certificates", "user_id = ? AND id = ?", userID, id)
	return err
}

// DeleteCertificate leaves the balance the certificate recorded on the account.
func DeleteCertificate(ctx context.Context, userID, id string) error {
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		found, err := FindCertificateInTx(ctx, userID, id)
		if err != nil {
			return err
		}
		if found == nil {
			return errs.NotFound("Certificate")
		}
		if err := RemoveCertificateInTx(ctx, userID, id); err != nil {
			return err
		}
		before := CertificateFields(found.Row, found.Early)
		before["createdAt"] = int64(found.Row.CreatedAt)
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "pension_certificate.delete", EntityID: id,
			Summary: audit.DatedSummary(found.AccountName, found.Row.AsOf), Before: before})
		return err
	})
}
