package planning

import (
	"errors"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/pdfread"
	"github.com/OrellBuehler/kept/server/internal/pension"
	"github.com/OrellBuehler/kept/server/internal/pension/certtext"
	"github.com/OrellBuehler/kept/server/internal/web"
)

var (
	certificateFields = []string{"id", "accountId", "accountName", "asOf", "savings", "projected", "interest", "yearlyPension", "maxBuyIn", "homeWithdrawal"}
	profileFields     = []string{"birthMonth", "ahvSource", "ahvMonthly", "ahvIncome", "ahvMissingYears", "monthlySpending", "canton", "married"}
)

// wholeForm is an action whose parser reads the form itself, for repeated fields
// and fields that depend on each other.
func wholeForm[T any](name string, fields []string, parse func(f *form.Form) (T, form.Errors),
	run func(e *web.Event, userID string, in T) (web.M, error)) web.Action {
	return func(e *web.Event) (any, error) {
		user, err := e.RequireUser()
		if err != nil {
			return nil, err
		}
		f, err := e.Form()
		if err != nil {
			return nil, err
		}
		values := f.Values(fields...)
		in, errors := parse(f)
		if len(errors) > 0 {
			return web.Refuse(name, errors, values)
		}
		out, err := run(e, user.ID, in)
		if err != nil {
			return web.LedgerFailure(name, err, values)
		}
		return web.Done(name, out), nil
	}
}

const (
	certificateScanned = "This PDF is a scan without text. Enter the numbers yourself."
	certificateUnknown = "No pension numbers were found in this PDF. Enter them yourself."
)

// readCertificate answers the numbers of a certificate for the form that saves
// them. Neither the PDF nor the numbers are kept.
func readCertificate(e *web.Event) (any, error) {
	const name = "readCertificate"
	if _, err := e.RequireUser(); err != nil {
		return nil, err
	}
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	file, problem := bills.ReadUpload(f)
	if problem != "" {
		return bills.UploadFailure(name, problem)
	}
	rows, err := pdfread.ReadRows(e.Ctx, file.Data)
	if err != nil {
		var unreadable *pdfread.Error
		if !errors.As(err, &unreadable) {
			return nil, err
		}
		return bills.UploadFailure(name, bills.PDFErrorMessage(unreadable.Code))
	}
	if len(rows) == 0 {
		return bills.UploadFailure(name, certificateScanned)
	}
	certificate := certtext.Read(rows)
	if certificate.Empty() {
		return bills.UploadFailure(name, certificateUnknown)
	}
	return web.Done(name, web.M{"certificate": certificate}), nil
}

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/pension",
		App:   "pension",
		Load: func(e *web.Event) (any, error) {
			user, err := e.RequireUser()
			if err != nil {
				return nil, err
			}
			return pension.Overview(e.Ctx, user.ID, clock.Today(), pension.ParseQuery(e.URL.Query()))
		},
		Actions: map[string]web.Action{
			"readCertificate": readCertificate,
			"saveCertificate": wholeForm("saveCertificate", certificateFields, pension.ParseCertificateForm,
				func(e *web.Event, userID string, in pension.CertificateInput) (web.M, error) {
					saved, err := pension.SaveCertificate(e.Ctx, userID, in)
					return web.M{"certificateId": saved.CertificateID, "accountId": saved.AccountID, "balanceKept": saved.BalanceKept}, err
				}),
			"deleteCertificate": idAction("deleteCertificate", "id", func(e *web.Event, userID, id string) error {
				return pension.DeleteCertificate(e.Ctx, userID, id)
			}),
			"saveProfile": wholeForm("saveProfile", profileFields, pension.ParseProfileForm,
				func(e *web.Event, userID string, in pension.Profile) (web.M, error) {
					return nil, pension.SaveProfile(e.Ctx, userID, in)
				}),
		},
	})
}
