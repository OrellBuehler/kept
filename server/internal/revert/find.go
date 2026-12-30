package revert

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/money"
)

// finder looks for a text in what an entry shows: its label, who made it from
// where, and every value before and after, with the names behind ids and
// amounts as they are written. The comparison is done here and not in SQL,
// where a search for "account" would find every entry that has an accountId.
type finder struct {
	terms []string
	// ids are the records and keys the text names.
	ids map[string]bool
	// amount is the text in minor units, nil when it is no amount.
	amount *int64
	// needles are all of these as they stand in a stored snapshot.
	needles []string
}

var uuid = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

func newFinder(ctx context.Context, userID, query string) (*finder, error) {
	f := &finder{ids: map[string]bool{}}
	q := js.Lower(js.Trim(query))
	f.terms = []string{q}
	// An IBAN or reference is stored without the spaces it is written with.
	if compact := js.StripSpace(q); compact != q && js.Len(compact) >= 8 {
		f.terms = append(f.terms, compact)
	}
	for _, from := range []string{
		"id, name, NULL AS prefix FROM categories", "id, name, NULL AS prefix FROM accounts", "id, name, NULL AS prefix FROM institutions",
		"id, name, NULL AS prefix FROM securities", "id, name, NULL AS prefix FROM portfolios", "id, name, NULL AS prefix FROM health_people",
		"id, name, prefix FROM api_tokens", "id, name, NULL AS prefix FROM mcp_connections",
	} {
		rows, err := db.All[struct {
			ID     string  `db:"id"`
			Name   *string `db:"name"`
			Prefix *string `db:"prefix"`
		}](ctx, "SELECT "+from+" WHERE user_id = ?", userID)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if f.in(r.Name) || f.in(r.Prefix) {
				f.ids[r.ID] = true
				f.needles = append(f.needles, r.ID)
			}
		}
	}
	for _, term := range f.terms {
		f.needles = append(f.needles, strings.Trim(jsonx.MarshalString(term), `"`))
	}
	if amount, err := money.Parse(q, 2); err == nil && amount != 0 {
		amount = max(amount, -amount)
		f.amount = &amount
		f.needles = append(f.needles, strconv.FormatInt(amount, 10))
	}
	return f, nil
}

func (f *finder) in(text *string) bool {
	if text == nil {
		return false
	}
	folded := js.Lower(*text)
	return slices.ContainsFunc(f.terms, func(term string) bool { return strings.Contains(folded, term) })
}

func (f *finder) inActor(token, label, session, address, client *string) bool {
	return f.in(label) || f.in(address) || f.in(client) || f.in(session) || token != nil && f.ids[*token]
}

// mayMatch is a quick look at the stored text, which saves decoding most entries.
func (f *finder) mayMatch(r row) bool {
	if f.in(r.Summary) || f.inActor(r.ActorTokenID, r.ActorLabel, r.ActorSession, r.ActorAddress, r.ActorClient) || f.ids[r.EntityID] {
		return true
	}
	stored := js.Lower(string(r.Before) + string(r.After))
	return slices.ContainsFunc(f.needles, func(n string) bool { return strings.Contains(stored, n) })
}

func (f *finder) matches(e Entry) bool {
	a := e.Actor
	return f.in(e.Summary) || f.inActor(a.TokenID, a.Label, a.Session, a.Address, a.Client) || f.ids[e.EntityID] ||
		e.Before != nil && f.inValue(e.Before.members) || e.After != nil && f.inValue(e.After.members)
}

func (f *finder) inValue(v any) bool {
	switch v := v.(type) {
	case string:
		// An id is only found whole: "400" is in many of them.
		if uuid.MatchString(v) {
			return f.ids[v] || js.Lower(v) == f.terms[0]
		}
		return f.in(&v)
	case int64:
		// A year or a count is found as the whole number it is.
		return strconv.FormatInt(v, 10) == f.terms[0] || f.amount != nil && (v == *f.amount || v == -*f.amount)
	case []any:
		return slices.ContainsFunc(v, f.inValue)
	case jsonx.Object:
		return slices.ContainsFunc(v, func(m jsonx.Member) bool { return f.inValue(m.Value) })
	}
	return false
}
