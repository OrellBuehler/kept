package tax

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"tax/deduction-year-migration.countDeductionYearMoves":   CountDeductionYearMoves,
		"tax/deduction-year-migration.dismissDeductionYearMoves": DismissDeductionYearMoves,
		"tax/deduction-year-migration.undoDeductionYearMoves":    UndoDeductionYearMoves,
		"tax/deductions.deductionSummary":                        Deductions,
		"tax/deductions.listDeductionMappings":                   ListDeductionMappings,
		"tax/deductions.setCategoryDeduction":                    SetCategoryDeduction,
		"tax/deductions.setTransactionDeductionExcluded":         SetTransactionDeductionExcluded,
		"tax/deductions.setTransactionDeductionYear":             SetTransactionDeductionYear,
		"tax/matching.computeBalance":                            ComputeBalance[Line, Line],
		"tax/matching.dayDistance":                               DayDistance,
		"tax/matching.matchLines":                                MatchLines[Line, Line],
		"tax/tax.addTaxCredit":                                   AddTaxCredit,
		"tax/tax.deleteTaxCredit":                                DeleteTaxCredit,
		"tax/tax.deleteTaxYear":                                  DeleteTaxYear,
		"tax/tax.getTaxYear":                                     GetTaxYear,
		"tax/tax.listTaxYears":                                   ListTaxYears,
		"tax/tax.paymentLines":                                   PaymentLines,
		"tax/tax.reconcileYear":                                  ReconcileYear,
		"tax/tax.setTransactionTaxYear":                          SetTransactionTaxYear,
		"tax/tax.updateTaxCredit":                                UpdateTaxCredit,
		"tax/tax.upsertTaxYear":                                  UpsertTaxYear,
	}, nil)
}
