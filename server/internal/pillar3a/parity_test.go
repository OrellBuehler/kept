package pillar3a

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Unordered["pillar3a/values.setValues"] = true
	parity.Run(t, parity.Funcs{
		"pillar3a/contributions.addManualContribution":      AddManualContribution,
		"pillar3a/contributions.checkBuyIn":                 CheckBuyIn,
		"pillar3a/contributions.deleteContribution":         DeleteContribution,
		"pillar3a/contributions.detectedContributions":      DetectedContributions,
		"pillar3a/contributions.listContributions":          ListContributions,
		"pillar3a/contributions.listOrphanAnnotations":      ListOrphanAnnotations,
		"pillar3a/contributions.updateDetectedContribution": UpdateDetectedContribution,
		"pillar3a/contributions.updateManualContribution":   UpdateManualContribution,
		"pillar3a/portfolios.closePortfolio":                ClosePortfolio,
		"pillar3a/portfolios.createPortfolio":               CreatePortfolio,
		"pillar3a/portfolios.deletePortfolio":               DeletePortfolio,
		"pillar3a/portfolios.getPortfolio":                  GetPortfolio,
		"pillar3a/portfolios.listPortfolios":                ListPortfolios,
		"pillar3a/portfolios.reopenPortfolio":               ReopenPortfolio,
		"pillar3a/portfolios.updatePortfolio":               UpdatePortfolio,
		"pillar3a/reference-match.matchReference":           MatchReference,
		"pillar3a/transfers.isContributionPayment": func(refs []string, tx Payment) bool {
			return IsContributionPayment(jsonx.NewSet(refs...), tx)
		},
		"pillar3a/transfers.portfolioDepositReferences": PortfolioDepositReferences,
		"pillar3a/values.deleteValue":                   DeleteValue,
		"pillar3a/values.listValues":                    ListValues,
		"pillar3a/values.portfolioPerformance":          PortfolioPerformance,
		"pillar3a/values.setValues":                     SetValues,
		"pillar3a/years.listYearSettings":               ListYearSettings,
		"pillar3a/years.setYearSetting":                 SetYearSetting,
		"lib/pillar-3a.formatReturn":                    FormatReturn,
		"lib/pillar-3a.gapsFor":                         GapsFor,
		"lib/pillar-3a.lateDecemberWarning":             LateDecemberWarning,
		"lib/pillar-3a.limitFor":                        LimitFor,
		"lib/pillar-3a.returnBps":                       ReturnBps,
		"lib/pillar-3a.settingFor":                      SettingFor,
		"lib/pillar-3a.taxYearOf":                       TaxYearOf,
		"lib/pillar-3a.validateBuyIn":                   ValidateBuyIn,
		"lib/pillar-3a.yearLimit":                       LimitOf,
	}, nil)
}
