// Package settings answers the pages under /settings.
package settings

import (
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/web"
)

var (
	categoryFields = []string{"name", "kind", "parentId", "color", "icon"}
	ruleFields     = []string{"categoryId", "priority", "counterpartyContains", "descriptionContains", "counterpartyIban", "amountSign"}
)

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/settings/categories",
		App:   "settings/categories",
		Load: func(e *web.Event) (any, error) {
			user, err := e.RequireUser()
			if err != nil {
				return nil, err
			}
			categories, err := ledger.ListCategoriesWithCounts(e.Ctx, user.ID)
			if err != nil {
				return nil, err
			}
			rules, err := ledger.ListRules(e.Ctx, user.ID)
			return web.M{"categories": categories, "rules": rules}, err
		},
		Actions: map[string]web.Action{
			"createCategory": web.FormAction("createCategory", categoryFields, ledger.ParseCategory,
				func(e *web.Event, userID string, in ledger.CategoryInput) (web.M, error) {
					c, err := ledger.CreateCategory(e.Ctx, userID, in)
					if err != nil {
						return nil, err
					}
					return web.M{"id": c.ID}, nil
				}),
			"updateCategory": web.FormAction("updateCategory", append([]string{"id"}, categoryFields...), withID(ledger.ParseCategory),
				func(e *web.Event, userID string, in identified[ledger.CategoryInput]) (web.M, error) {
					_, err := ledger.UpdateCategory(e.Ctx, userID, in.ID, in.Input)
					return web.M{"id": in.ID}, err
				}),
			"deleteCategory": deleteAction("deleteCategory", ledger.DeleteCategory),
			"createRule": web.FormAction("createRule", ruleFields, ledger.ParseRule,
				func(e *web.Event, userID string, in ledger.RuleInput) (web.M, error) {
					r, err := ledger.CreateRule(e.Ctx, userID, in)
					if err != nil {
						return nil, err
					}
					return web.M{"id": r.ID}, nil
				}),
			"updateRule": web.FormAction("updateRule", append([]string{"id"}, ruleFields...), withID(ledger.ParseRule),
				func(e *web.Event, userID string, in identified[ledger.RuleInput]) (web.M, error) {
					_, err := ledger.UpdateRule(e.Ctx, userID, in.ID, in.Input)
					return web.M{"id": in.ID}, err
				}),
			"deleteRule": deleteAction("deleteRule", ledger.DeleteRule),
			"addCommonCategories": web.FormAction("addCommonCategories", nil, web.NoInput,
				func(e *web.Event, userID string, _ struct{}) (web.M, error) {
					n, err := ledger.AddCommonCategories(e.Ctx, userID)
					return web.M{"created": n}, err
				}),
			"applyRules": web.FormAction("applyRules", nil, web.NoInput,
				func(e *web.Event, userID string, _ struct{}) (web.M, error) {
					r, err := ledger.ApplyRulesToUncategorized(e.Ctx, userID)
					return web.M{"scanned": r.Scanned, "categorized": r.Categorized}, err
				}),
		},
	})
}
