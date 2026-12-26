package ledger

import (
	"context"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"categories/categories.addCommonCategories":      AddCommonCategories,
		"categories/categories.assignCategory":           AssignCategory,
		"categories/categories.assignCategories":         AssignCategories,
		"categories/categories.createCategory":           CreateCategory,
		"categories/categories.updateCategory":           UpdateCategory,
		"categories/categories.deleteCategory":           DeleteCategory,
		"categories/categories.listCategories":           ListCategories,
		"categories/categories.getCategory":              GetCategory,
		"categories/categories.listCategoriesWithCounts": ListCategoriesWithCounts,
		"categories/rules.applyRulesToUncategorized":     ApplyRulesToUncategorized,
		"categories/rules.categorize":                    Categorize,
		"categories/rules.createPayeeRule":               CreatePayeeRule,
		"categories/rules.offerPayeeRule":                OfferPayeeRule,
		"categories/rules.createRule":                    CreateRule,
		"categories/rules.updateRule":                    UpdateRule,
		"categories/rules.deleteRule":                    DeleteRule,
		"categories/rules.listRules":                     ListRules,
		"categories/rules.loadRules":                     LoadRules,
		"categories/rules.ruleMatches":                   RuleMatches,
	}, nil)
	_ = context.Background
}
