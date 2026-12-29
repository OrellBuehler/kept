package mcp

import (
	"slices"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/revert"
)

// summaryScope is the scope that lets a connection read what an entry's summary
// names. A connection that may change a payment but not read it must not learn
// the counterparty from its change log.
var summaryScope = map[string]string{
	"bill":            "bills:read",
	"allocation":      "bills:read",
	"match_dismissal": "bills:read",
	"transaction":     "transactions:read",
	"category":        "categories:read",
	"category_rule":   "categories:read",
}

// entryOut is what happened, to what, when, and whether it can be undone. No values.
func (c *toolContext) entryOut(e revert.Entry) jsonx.Object {
	needed, known := summaryScope[e.EntityType]
	var summary any
	if known && c.holds(needed) {
		summary = e.Summary
	}
	values := e.After
	if values == nil {
		values = e.Before
	}
	fields := []string{}
	if values != nil {
		for _, m := range values.JSONObject() {
			fields = append(fields, m.Key)
		}
	}
	slices.Sort(fields)
	return object("id", e.ID, "at", db.Instant(e.At).ISO(), "action", e.Action, "entityType", e.EntityType, "entityId", e.EntityID,
		"summary", summary, "changedFields", fields, "reverted", e.RevertedAt != nil, "isRevert", e.RevertOfEntryID != nil,
		"revertible", revert.IsRevertible(e), "notRevertibleBecause", revert.WhyNotRevertible(e))
}

// ownEntry refuses an entry this connection did not make: any other is "not found".
func (c *toolContext) ownEntry(id string) error {
	entry, err := revert.GetChange(c.ctx, c.userID, id)
	if err != nil {
		return err
	}
	if entry.Actor.TokenID == nil || *entry.Actor.TokenID != c.grant.Credential.ID {
		return errs.NotFound("Change")
	}
	return nil
}

func revertOut(r revert.Result) jsonx.Object {
	warnings := r.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	return object("revertedEntryId", r.Reverted.ID, "entryId", r.Entry.ID, "action", r.Entry.Action, "warnings", warnings)
}

func init() {
	handlers["list_changes"] = func(c *toolContext, args arguments) (any, error) {
		limit := args.limit()
		page, err := revert.ListChanges(c.ctx, c.userID, revert.ChangeFilters{
			TokenID: &c.grant.Credential.ID, EntityType: args.optional("entityType"), EntityID: args.optional("entityId"),
			Before: args.optional("cursor"), Limit: &limit, Security: new(false), // that it was connected is no change of data
		})
		if err != nil {
			return nil, err
		}
		return object("items", each(page.Items, c.entryOut), "nextCursor", page.NextCursor), nil
	}

	handlers["revert_change"] = func(c *toolContext, args arguments) (any, error) {
		id := args.text("changeId")
		if err := c.ownEntry(id); err != nil {
			return nil, err
		}
		r, err := revert.RevertChange(c.ctx, c.userID, id)
		if err != nil {
			return nil, err
		}
		return revertOut(r), nil
	}

	handlers["revert_changes"] = func(c *toolContext, args arguments) (any, error) {
		ids := args.strings("changeIds")
		for _, id := range ids {
			if err := c.ownEntry(id); err != nil {
				return nil, err
			}
		}
		result, err := revert.RevertChanges(c.ctx, c.userID, ids)
		if err != nil {
			return nil, err
		}
		var stopped any
		if s := result.StoppedAt; s != nil {
			stopped = object("changeId", s.EntryID, "reason", s.Error.Message)
		}
		return object("reverted", each(result.Results, revertOut), "stoppedAt", stopped), nil
	}
}
