package ledger

import (
	"context"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/parity"
)

func orNil(s string, ok bool) *string {
	if !ok {
		return nil
	}
	return &s
}

// fakedClock skips calls made while the recording test faked the clock in its
// process: the database stamped them with the real time, and the change log's
// ordering key continued from earlier real-time keys.
func fakedClock(ids ...string) parity.Skip {
	skip := parity.Skip{}
	for _, id := range ids {
		skip[id] = "the recording test faked the clock in its process"
	}
	return skip
}

func TestBooksParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"ledger/accounts.archiveAccount":     ArchiveAccount,
		"ledger/accounts.createAccount":      CreateAccount,
		"ledger/accounts.deleteAccount":      DeleteAccount,
		"ledger/accounts.getAccount":         GetAccount,
		"ledger/accounts.listAccounts":       ListAccounts,
		"ledger/accounts.setAccountArchived": SetAccountArchived,
		"ledger/accounts.unarchiveAccount":   UnarchiveAccount,
		"ledger/accounts.updateAccount":      UpdateAccount,
		"ledger/accounts.markAccountChecked": func(ctx context.Context, userID, id string, now *int64) (*AccountView, error) {
			at := db.Now()
			if now != nil {
				at = db.Instant(*now)
			}
			return MarkAccountChecked(ctx, userID, id, at)
		},

		"ledger/institutions.createInstitution": CreateInstitution,
		"ledger/institutions.deleteInstitution": DeleteInstitution,
		"ledger/institutions.getInstitution":    GetInstitution,
		"ledger/institutions.listInstitutions":  ListInstitutions,
		"ledger/institutions.updateInstitution": UpdateInstitution,

		"ledger/logos.prepareLogo":           PrepareLogo,
		"ledger/logos.readInstitutionLogo":   ReadInstitutionLogo,
		"ledger/logos.removeInstitutionLogo": RemoveInstitutionLogo,
		"ledger/logos.setInstitutionLogo":    SetInstitutionLogo,
		"ledger/logos.sniffLogo": func(b []byte) *string {
			m := SniffLogo(b)
			return orNil(m, m != "")
		},
		"ledger/svg-sanitize.sanitizeSvg": SanitizeSvg,

		"ledger/payments.listAllTransactions":         ListAllTransactions,
		"ledger/payments.listPaymentAccounts":         ListPaymentAccounts,
		"ledger/payments.parsePaymentsQuery":          ParsePaymentsQuery,
		"ledger/payments.paymentTotals":               PaymentTotals,
		"ledger/schemas.isRealDate":                   form.IsDate,
		"ledger/schemas.parseListQuery":               ParseListQuery,
		"ledger/snapshots.createSnapshot":             CreateSnapshot,
		"ledger/snapshots.deleteSnapshot":             DeleteSnapshot,
		"ledger/snapshots.getSnapshot":                GetSnapshot,
		"ledger/snapshots.listSnapshots":              ListSnapshots,
		"ledger/transactions.createManualTransaction": CreateManualTransaction,
		"ledger/transactions.deleteTransaction":       DeleteTransaction,
		"ledger/transactions.getTransaction":          GetTransaction,
		"ledger/transactions.listTransactions":        ListTransactions,
		"ledger/transactions.updateTransaction":       UpdateTransaction,

		"lib/payment-links.paymentsQuery": PaymentsQueryString,
		"lib/payment-links.monthRange":    MonthRange,
		"lib/payment-links.nodeQuery": func(n LinkedNode, currency string, p Period) *string {
			return orNil(NodeQuery(n, currency, p))
		},
		"lib/payment-links.changeQuery": func(c LinkedChange, currency string, p Period) *string {
			return orNil(ChangeQuery(c, currency, p))
		},
		"lib/institution-logo.avatarClass":         AvatarClass,
		"lib/institution-logo.institutionInitials": InstitutionInitials,
		"lib/institution-logo.logoBackground":      LogoBackground,
	}, fakedClock(
		"CTe2Rewr5Dd0z-P5p47-E7YE", "d-_eqJUaQJ6sG4JoF6geZ6cg", "O-TPIphnCSBDmrpnpKLrW2Vj", "L5tGT0_jgL8rbs5nS2IbpQzE", "okhyS8DBtqYHgjkTc6XZcufs", "lm9ks9kQfok7SfceYH-tVT97", "_DPsRRt3ohWmYM1jdP-vbtHN", "Nb9EgVASBpxgysUOK4RumVhc", "9wsDO-Cz6Hg3ZPKczIcVKZz6", "-ZKbnFhgtUQ6VRstavH4yeWT", "sA86tRpEYc2H-Ft58xwa4bE1", "NkztNsiXNECuR-rsI_ctbuYh"))
}
