package budgets

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"categories/budgets.budgetReport":       BudgetReport,
		"categories/budgets.createBudget":       CreateBudget,
		"categories/budgets.deleteBudget":       DeleteBudget,
		"categories/budgets.listBudgets":        ListBudgets,
		"categories/budgets.spendingByCategory": SpendingByCategory,
		"categories/budgets.updateBudget":       UpdateBudget,
	}, nil)
}
