package transfers

import (
	"context"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/parity"
	"github.com/OrellBuehler/kept/server/internal/pillar3a"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"transfers/link.linkTransfers":        LinkTransfers,
		"transfers/link.loadPlanAccounts":     LoadPlanAccounts,
		"transfers/link.ownIbans":             OwnIBANs,
		"transfers/manual.countMirrors":       CountMirrors,
		"transfers/manual.enableFill":         EnableFill,
		"transfers/manual.fillSuggestion":     FillSuggestion,
		"transfers/manual.linkManually":       LinkManually,
		"transfers/manual.linkNeedsAmountTo":  LinkNeedsAmountTo,
		"transfers/manual.listNeedsAmount":    ListNeedsAmount,
		"transfers/manual.resolveNeedsAmount": ResolveNeedsAmount,
		"transfers/manual.transferCandidates": TransferCandidates,
		"transfers/manual.unlink":             Unlink,
		"transfers/plan.counterAmount":        CounterAmount,
		"transfers/plan.matchMirrors":         MatchMirrors,
		"transfers/plan.pairIsConsistent":     PairIsConsistent,
		"transfers/plan.planLinks": func(in struct {
			Sources    []PlanTransaction `json:"sources"`
			Candidates []PlanTransaction `json:"candidates"`
			Accounts   []PlanAccount     `json:"accounts"`
			Taken      []string          `json:"taken"`
			Pending    []string          `json:"pending"`
		}) []PlannedLink {
			return PlanLinks(PlanInput{Sources: in.Sources, Candidates: in.Candidates, Accounts: in.Accounts,
				Taken: jsonx.NewSet(in.Taken...), Pending: jsonx.NewSet(in.Pending...)})
		},
		"transfers/plan.shiftDate":                ShiftDate,
		"transfers/replace.findReplacements":      FindReplacements,
		"pillar3a/reference-match.matchReference": pillar3a.MatchReference,
		"pillar3a/transfers.isContributionPayment": func(_ context.Context, references []string, tx pillar3a.Payment) bool {
			return pillar3a.IsContributionPayment(jsonx.NewSet(references...), tx)
		},
		"pillar3a/transfers.portfolioDepositReferences": pillar3a.PortfolioDepositReferences,
	}, nil)
}
