package pension

import (
	"context"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"pension/certificates.deleteCertificate": DeleteCertificate,
		"pension/certificates.listCertificates":  ListCertificates,
		"pension/certificates.saveCertificate":   SaveCertificate,
		"pension/overview.pensionOverview": func(ctx context.Context, userID, today string, q Query) (*PageData, error) {
			return Overview(ctx, userID, today, q)
		},
		"pension/profile.getProfile":            GetProfile,
		"pension/profile.saveProfile":           SaveProfile,
		"pension/schemas.parsePensionQuery":     ParseQuery,
		"routes/(app)/pension/view.barOf":       BarOf,
		"routes/(app)/pension/view.choiceOf":    ChoiceOf,
		"routes/(app)/pension/view.earlyNote":   EarlyNote,
		"routes/(app)/pension/view.gapOf":       GapOf,
		"routes/(app)/pension/view.isChanged":   IsChanged,
		"routes/(app)/pension/view.lumpOptions": LumpOptions,
		"routes/(app)/pension/view.parseBuyIn":  ParseBuyIn,
		"routes/(app)/pension/view.partsOf":     PartsOf,
		"routes/(app)/pension/view.rangeOf":     RangeOf,
		"routes/(app)/pension/view.roundToTen":  RoundToTen,
		"lib/pension.ahvYear":                   AhvYear,
		"lib/pension.certificateProblem":        CertificateProblem,
		"lib/pension.earlierAgeAhead":           EarlierAgeAhead,
		"lib/pension.estimateAhvMonthly":        EstimateAhvMonthly,
		"lib/pension.projectPension":            ProjectPension,
		"lib/pension.retirementAges":            RetirementAges,
	}, nil)
}
