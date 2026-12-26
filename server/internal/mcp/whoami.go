package mcp

import (
	"strings"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/preferences"
)

func joined(list []string) string { return strings.Join(list, ",") }

type named struct {
	ID   string `db:"id" json:"id"`
	Name string `db:"name" json:"name"`
}

// restriction is the accounts or categories a connection is limited to, nil for all.
func (c *toolContext) restriction(table string, ids []string) (any, error) {
	if ids == nil {
		return nil, nil
	}
	rows := []named{}
	if len(ids) == 0 {
		return rows, nil
	}
	args := []any{c.userID}
	for _, id := range ids {
		args = append(args, id)
	}
	found, err := db.All[named](c.ctx, "SELECT id, name FROM "+table+" WHERE user_id = ? AND id IN (?"+strings.Repeat(", ?", len(ids)-1)+") ORDER BY name, id", args...)
	return append(rows, found...), err
}

func init() {
	handlers["whoami"] = func(c *toolContext, _ arguments) (any, error) {
		type user struct {
			DisplayName *string `db:"display_name"`
		}
		found, err := db.First[user](c.ctx, "SELECT display_name FROM users WHERE id = ? LIMIT 1", c.userID)
		if err != nil {
			return nil, err
		}
		if found == nil {
			return nil, errs.NotFound("User")
		}
		prefs, err := preferences.Get(c.ctx, c.userID)
		if err != nil {
			return nil, err
		}
		accounts, err := c.restriction("accounts", c.grant.AccountIDs)
		if err != nil {
			return nil, err
		}
		categories, err := c.restriction("categories", c.grant.CategoryIDs)
		if err != nil {
			return nil, err
		}
		tools := []string{}
		for _, t := range catalog.Tools {
			if t.Available(c.grant) {
				tools = append(tools, t.Wire.Name)
			}
		}
		hidden := c.grant.HiddenFields
		if hidden == nil {
			hidden = []string{}
		}
		return object(
			"user", object("displayName", found.DisplayName, "locale", prefs.Locale, "defaultCurrency", prefs.DefaultCurrency),
			"today", c.today,
			"connection", object("name", c.grant.Name, "credential", c.grant.Credential.Kind, "scopes", c.grant.Scopes, "hiddenFields", hidden),
			"restrictions", object("accounts", accounts, "categories", categories),
			"tools", tools), nil
	}
}
