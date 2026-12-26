package mcp

import (
	"maps"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/externalapi"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
)

func parseCategory(values map[string]any) (ledger.CategoryInput, error) {
	p := form.ParseJSON(asForm(values))
	in := ledger.ParseCategory(p)
	return in, parsed(p)
}

func parseRule(values map[string]any) (ledger.RuleInput, error) {
	p := form.ParseJSON(asForm(values))
	in := ledger.ParseRule(p)
	return in, parsed(p)
}

func init() {
	handlers["list_categories"] = func(c *toolContext, args arguments) (any, error) {
		q, err := listQuery(args)
		if err != nil {
			return nil, err
		}
		page, err := externalapi.ListCategories(c.ctx, c.userID, &c.grant.Visibility, q)
		if err != nil {
			return nil, err
		}
		return object("items", each(page.Items, func(x externalapi.Category) jsonx.Object {
			return object("id", x.ID, "name", x.Name, "parentId", x.ParentID, "kind", x.Kind, "color", x.Color)
		}), "nextCursor", page.NextCursor), nil
	}

	handlers["list_category_rules"] = func(c *toolContext, _ arguments) (any, error) {
		all, err := ledger.ListRules(c.ctx, c.userID)
		if err != nil {
			return nil, err
		}
		all = slices.DeleteFunc(all, func(r ledger.RuleView) bool { return !c.grant.Visibility.CategoryAllowed(&r.CategoryID) })
		return object("items", each(all, func(r ledger.RuleView) jsonx.Object {
			return object("id", r.ID, "categoryId", r.CategoryID, "categoryName", r.CategoryName, "priority", r.Priority,
				"counterpartyContains", r.CounterpartyContains, "descriptionContains", r.DescriptionContains,
				"matchesIban", r.CounterpartyIBAN != nil, "amountSign", r.AmountSign)
		})), nil
	}

	handlers["create_category"] = func(c *toolContext, args arguments) (any, error) {
		in, err := parseCategory(args)
		if err != nil {
			return nil, err
		}
		x, err := ledger.CreateCategory(c.ctx, c.userID, in)
		if err != nil {
			return nil, err
		}
		return object("id", x.ID, "name", x.Name, "kind", x.Kind, "parentId", x.ParentID), nil
	}

	handlers["update_category"] = func(c *toolContext, args arguments) (any, error) {
		id := args.text("categoryId")
		current, err := ledger.GetCategory(c.ctx, c.userID, id)
		if err != nil {
			return nil, err
		}
		values := map[string]any{"name": current.Name, "kind": current.Kind, "parentId": current.ParentID, "color": current.Color, "icon": current.Icon}
		for k, v := range args {
			if k != "categoryId" {
				values[k] = v
			}
		}
		in, err := parseCategory(values)
		if err != nil {
			return nil, err
		}
		x, err := ledger.UpdateCategory(c.ctx, c.userID, id, in)
		if err != nil {
			return nil, err
		}
		// A write permission must not be a way to read a category by id.
		if !c.holds("categories:read") {
			return object("id", x.ID), nil
		}
		return object("id", x.ID, "name", x.Name, "kind", x.Kind, "parentId", x.ParentID), nil
	}

	handlers["delete_category"] = func(c *toolContext, args arguments) (any, error) {
		id := args.text("categoryId")
		if err := ledger.DeleteCategory(c.ctx, c.userID, id); err != nil {
			return nil, err
		}
		return object("deleted", true, "categoryId", id), nil
	}

	handlers["create_category_rule"] = func(c *toolContext, args arguments) (any, error) {
		values := maps.Clone(map[string]any(args))
		if values["priority"] == nil {
			values["priority"] = ""
		}
		in, err := parseRule(values)
		if err != nil {
			return nil, err
		}
		rule, err := ledger.CreateRule(c.ctx, c.userID, in)
		if err != nil {
			return nil, err
		}
		return object("id", rule.ID), nil
	}

	handlers["update_category_rule"] = func(c *toolContext, args arguments) (any, error) {
		id := args.text("ruleId")
		all, err := ledger.ListRules(c.ctx, c.userID)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(all, func(r ledger.RuleView) bool { return r.ID == id })
		if i < 0 {
			return nil, errs.NotFound("Rule")
		}
		current := all[i]
		values := map[string]any{
			"categoryId": current.CategoryID, "priority": current.Priority, "counterpartyContains": current.CounterpartyContains,
			"descriptionContains": current.DescriptionContains, "counterpartyIban": current.CounterpartyIBAN, "amountSign": current.AmountSign,
		}
		for k, v := range args {
			if k != "ruleId" {
				values[k] = v
			}
		}
		in, err := parseRule(values)
		if err != nil {
			return nil, err
		}
		if _, err := ledger.UpdateRule(c.ctx, c.userID, id, in); err != nil {
			return nil, err
		}
		return object("id", id), nil
	}

	handlers["delete_category_rule"] = func(c *toolContext, args arguments) (any, error) {
		id := args.text("ruleId")
		if err := ledger.DeleteRule(c.ctx, c.userID, id); err != nil {
			return nil, err
		}
		return object("deleted", true, "ruleId", id), nil
	}

	handlers["apply_category_rules"] = func(c *toolContext, _ arguments) (any, error) {
		r, err := ledger.ApplyRulesToUncategorized(c.ctx, c.userID)
		if err != nil {
			return nil, err
		}
		return object("scanned", r.Scanned, "categorized", r.Categorized), nil
	}
}
