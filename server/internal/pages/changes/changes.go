// Package changes answers /settings/changes: the change history and its undo.
package changes

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/revert"
	"github.com/OrellBuehler/kept/server/internal/web"
)

const (
	pageSize = 30
	// revertAllLimit is the most entries one "revert all" tries; a connection with more is reverted in several rounds.
	revertAllLimit = 500
	// revertAllScanLimit is how many entries one "revert all" reads at most while looking for revertible ones.
	revertAllScanLimit = 5_000
	maxSelected        = 200
)

var entityTypes = func() []string {
	var out []string
	for _, a := range audit.Actions {
		if kind, _, _ := strings.Cut(a.Name, "."); !slices.Contains(out, kind) {
			out = append(out, kind)
		}
	}
	return out
}()

var cursorPattern = regexp.MustCompile(`^[0-9]{1,16}:[0-9A-Za-z-]{1,64}$`)

func validID(v string) bool { return v != "" && js.Len(v) <= 100 }

type item struct {
	revert.Entry
	// Blocked is why the entry cannot be reverted, or nil when it can be tried.
	Blocked *string `json:"blocked"`
}

func load(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	// An empty parameter (?actor=, what a form submits for "All") counts as absent.
	param := func(name string, valid func(string) bool) (*string, bool) {
		v := e.Query(name)
		if v == "" {
			return nil, true
		}
		return &v, valid(v)
	}
	actor, ok1 := param("actor", func(v string) bool { return slices.Contains(audit.ActorKinds, v) })
	token, ok2 := param("token", validID)
	kind, ok3 := param("type", func(v string) bool { return slices.Contains(entityTypes, v) })
	entity, ok4 := param("entity", validID)
	before, ok5 := param("before", cursorPattern.MatchString)
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 {
		return web.Error(400, "That filter is not valid.")
	}
	limit := pageSize
	page, err := revert.ListChanges(e.Ctx, user.ID, revert.ChangeFilters{ActorKind: actor, TokenID: token, EntityType: kind,
		EntityID: entity, Before: before, Limit: &limit})
	if err != nil {
		return nil, err
	}
	actors, err := revert.ListChangeActors(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	refs, err := revert.ResolveReferences(e.Ctx, user.ID, page.Items)
	if err != nil {
		return nil, err
	}
	items := make([]item, len(page.Items))
	for i, entry := range page.Items {
		items[i] = item{entry, revert.WhyNotRevertible(entry)}
	}
	return web.M{
		"filters":     jsonx.Object{{Key: "actor", Value: actor}, {Key: "token", Value: token}, {Key: "type", Value: kind}, {Key: "entity", Value: entity}},
		"isFirstPage": before == nil, "items": items, "nextCursor": page.NextCursor, "refs": refs, "actors": actors,
		"entityTypes": entityTypes, "revertAllLimit": revertAllLimit,
	}, nil
}

func failure(refused *errs.Error, entryID string) (any, error) {
	status := 400
	if refused.Reason == revert.ConflictReason {
		status = 409
	}
	return web.Fail(status, web.M{"errors": form.Error("form", refused.Message), "reason": refused.Reason, "entryId": entryID})
}

func outcome(reverted int, warnings []string, capped bool, stopped any) web.M {
	return web.M{"reverted": reverted, "warnings": warnings, "capped": capped, "stoppedAt": stopped}
}

func bulkOutcome(batch revert.BatchResult, capped bool) (any, error) {
	stopped := batch.StoppedAt
	warnings := []string{}
	for _, r := range batch.Results {
		warnings = append(warnings, r.Warnings...)
	}
	if stopped == nil {
		return outcome(len(batch.Results), warnings, capped, nil), nil
	}
	if len(batch.Results) == 0 {
		return failure(stopped.Error, stopped.EntryID)
	}
	return outcome(len(batch.Results), warnings, capped, jsonx.Object{{Key: "entryId", Value: stopped.EntryID}, {Key: "message", Value: stopped.Error.Message}}), nil
}

// idAction reads the one id an action takes and answers its problems with a 400.
func idAction(field string, run func(e *web.Event, userID, id string) (any, error)) web.Action {
	return func(e *web.Event) (any, error) {
		user, err := e.RequireUser()
		if err != nil {
			return nil, err
		}
		f, err := e.Form()
		if err != nil {
			return nil, err
		}
		p := form.Parse(f)
		id := form.ID(p, field)
		if !p.OK() {
			return web.Fail(400, web.M{"errors": p.Errors()})
		}
		return run(e, user.ID, id)
	}
}

func revertOne(e *web.Event, userID, id string) (any, error) {
	result, err := revert.RevertChange(e.Ctx, userID, id)
	if refused := revert.Refusal(err); refused != nil {
		return failure(refused, id)
	}
	if err != nil {
		return nil, err
	}
	return outcome(1, result.Warnings, false, nil), nil
}

func revertSelected(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	ids := f.All("entryId")
	if len(ids) < 1 || len(ids) > maxSelected || slices.ContainsFunc(ids, func(v string) bool { return !validID(v) }) {
		return web.Fail(400, web.M{"errors": form.Error("form", fmt.Sprintf("Choose between 1 and %d changes to undo.", maxSelected))})
	}
	batch, err := revert.RevertChanges(e.Ctx, user.ID, ids)
	if err != nil {
		return nil, err
	}
	return bulkOutcome(batch, false)
}

func revertAll(e *web.Event, userID, tokenID string) (any, error) {
	var ids []string
	limit, scanned := revert.MaxChangeLimit, 0
	filters := revert.ChangeFilters{TokenID: &tokenID, Limit: &limit}
	for len(ids) < revertAllLimit && scanned < revertAllScanLimit {
		page, err := revert.ListChanges(e.Ctx, userID, filters)
		if err != nil {
			return nil, err
		}
		scanned += len(page.Items)
		for _, entry := range page.Items {
			if revert.IsRevertible(entry) && len(ids) < revertAllLimit {
				ids = append(ids, entry.ID)
			}
		}
		if page.NextCursor == nil {
			break
		}
		filters.Before = page.NextCursor
	}
	if len(ids) == 0 {
		return web.Fail(400, web.M{"errors": form.Error("form", "This connection has no changes left to undo.")})
	}
	batch, err := revert.RevertChanges(e.Ctx, userID, ids)
	if err != nil {
		return nil, err
	}
	return bulkOutcome(batch, len(ids) >= revertAllLimit)
}

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/settings/changes",
		Load:  load,
		Actions: map[string]web.Action{
			"revert":         idAction("entryId", revertOne),
			"revertSelected": revertSelected,
			"revertAll":      idAction("tokenId", revertAll),
		},
	})
}
