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
		"ledger/set-splits.setSplits":                    SetSplits,
		"ledger/splits.categoryParts": func(_ context.Context, p struct {
			Amount     int64   `json:"amount"`
			CategoryID *string `json:"categoryId"`
		}, splits []SplitView) []CategoryPart {
			return CategoryParts(p.Amount, p.CategoryID, splits)
		},
		"ledger/splits.shareParts": func(_ context.Context, parts []CategoryPart, total, shareBps int64) []CategoryPart {
			return ShareParts(parts, total, shareBps)
		},
	}, nil)
}
