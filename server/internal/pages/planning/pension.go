package planning

import (
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/pension"
	"github.com/OrellBuehler/kept/server/internal/web"
)

var (
	certificateFields = []string{"id", "accountId", "accountName", "asOf", "savings", "projected", "interest", "yearlyPension", "maxBuyIn", "homeWithdrawal"}
	profileFields     = []string{"birthMonth", "ahvSource", "ahvMonthly", "ahvIncome", "ahvMissingYears", "monthlySpending"}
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
