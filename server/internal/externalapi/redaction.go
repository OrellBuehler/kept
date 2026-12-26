package externalapi

import (
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/scopes"
	"github.com/OrellBuehler/kept/server/internal/visibility"
)

// Hidden fields: what a credential that must not see a group of fields gets
// instead. THE one place that says how an answer of either token surface is
// redacted. The rule, everywhere: a hidden field is left out of its object (the
// key is not there, never null and never a made-up value), and every object
// answer carries a top-level `hidden` listing the groups that were left out, so
// a caller can tell withheld from absent.
//
// What is not a field is refused rather than redacted: sorting or searching by a
// hidden column would give it away one comparison at a time, and a total built
// from hidden amounts has no field to omit.

// Rule leaves Path out when any of Groups is hidden (and When holds for the
// object holding it). Path is `a.b[].c`; `[]` walks every element of an array.
type Rule struct {
	Path   string
	Groups []string
	When   func(holder jsonx.Object) bool
}

// Redactions are the rules of each operation. An operation without an entry is
// refused when anything is hidden.
type Redactions map[string][]Rule

// Hide is a rule; groups are separated by "|".
func Hide(path, groups string) Rule { return Rule{Path: path, Groups: strings.Split(groups, "|")} }

// HideWhen is Hide for objects that pass a test.
func HideWhen(path, groups string, when func(jsonx.Object) bool) Rule {
	r := Hide(path, groups)
	r.When = when
	return r
}

// HideAll is one group's rules for several keys under a prefix.
func HideAll(prefix, group string, keys ...string) []Rule {
	out := make([]Rule, len(keys))
	for i, k := range keys {
		out[i] = Hide(prefix+k, group)
	}
	return out
}

// BillRules are those of the shape a bill has, under prefix ("" or "items[].").
func BillRules(p string) []Rule {
	return slices.Concat(
		[]Rule{Hide(p+"creditorName", "counterparties"), Hide(p+"invoiceNumber", "account_numbers")},
		HideAll(p, "amounts", "amount", "paidAmount", "remainingAmount"),
		[]Rule{Hide(p+"notes", "notes")},
	)
}

// ForecastLabelRules: an unnamed bill's label is its invoice number, so a label
// from a bill is both.
func ForecastLabelRules(p string) []Rule {
	from := func(source string) func(jsonx.Object) bool {
		return func(h jsonx.Object) bool { return h.Get("source") == source }
	}
	return []Rule{
		HideWhen(p+"label", "counterparties|account_numbers", from("bill")),
		HideWhen(p+"label", "notes", from("planned")),
	}
}

var apiRedactions = Redactions{
	"GET /me":         {},
	"GET /accounts":   {},
	"GET /categories": {},
	"GET /bills":      BillRules("items[]."),
	"GET /bills/[id]": BillRules(""),
	"GET /transactions": {
		Hide("items[].amount", "amounts"), Hide("items[].splits[].amount", "amounts"),
		Hide("items[].counterpartyName", "counterparties"), Hide("items[].description", "descriptions"),
	},
	"GET /transactions/[id]": {
		Hide("amount", "amounts"), Hide("splits[].amount", "amounts"),
		Hide("counterpartyName", "counterparties"), Hide("description", "descriptions"),
	},
	"GET /recurring-series": append([]Rule{Hide("items[].name", "counterparties|descriptions")},
		HideAll("items[].", "amounts", "amount", "monthlyCost", "annualCost", "lastAmount")...),
	"GET /payments/upcoming": append([]Rule{Hide("items[].amount", "amounts")}, ForecastLabelRules("items[].")...),
	// Links carry what the app that made them wrote, which may be anything: see refusedWhenHidden.
	"GET /bills/[id]/links":         {},
	"POST /bills/[id]/links":        {},
	"GET /transactions/[id]/links":  {},
	"POST /transactions/[id]/links": {},
	"DELETE /links/[linkId]":        {},
	"GET /[...rest]":                {},
}

// Operations refused as soon as anything is hidden: a link's label is free text an app wrote.
var refusedWhenHidden = map[string]bool{
	"GET /bills/[id]/links": true, "POST /bills/[id]/links": true,
	"GET /transactions/[id]/links": true, "POST /transactions/[id]/links": true,
	"DELETE /links/[linkId]": true,
}

const HiddenFieldName = "HiddenFieldError"

func hiddenError(message string) error {
	return &errs.Error{Code: errs.Invalid, Name: HiddenFieldName, Message: message}
}

const noRule = "This credential hides some fields and this operation has no rule for them, so it is not available."

// RequireRule refuses an operation before it runs when the credential hides
// something and the operation has no rule or is never safe then.
func RequireRule(table Redactions, id string, hidden []string) error {
	if len(hidden) == 0 {
		return nil
	}
	if _, ok := table[id]; !ok {
		return hiddenError(noRule)
	}
	if refusedWhenHidden[id] {
		return hiddenError("Links are not available to a credential that hides fields: their labels are free text.")
	}
	return nil
}

// HiddenOf is the groups a visibility hides, in their order; empty for none.
func HiddenOf(v *visibility.Visibility) []string {
	out := []string{}
	for _, f := range scopes.HiddenFields {
		if Hides(v, f) {
			out = append(out, f)
		}
	}
	return out
}

func Hides(v *visibility.Visibility, group string) bool {
	return v != nil && slices.Contains(v.HiddenFields, group)
}

// refuseHidden refuses a request that could only be answered from a hidden group.
func refuseHidden(group, what string) error {
	return hiddenError(what + ": this credential is set not to see " + strings.Replace(group, "_", " ", 1) + ".")
}

func refuseSearch() error {
	return hiddenError("Searching by text is not available: this credential must not see any of the fields the search would look at.")
}

func omit(node any, segments []string, rule Rule) any {
	switch n := node.(type) {
	case []any:
		for i := range n {
			n[i] = omit(n[i], segments, rule)
		}
	case jsonx.Object:
		if len(segments) == 0 {
			return n
		}
		key, isList := strings.CutSuffix(segments[0], "[]")
		i := slices.IndexFunc(n, func(m jsonx.Member) bool { return m.Key == key })
		if i < 0 {
			return n
		}
		if len(segments) == 1 && !isList {
			if rule.When == nil || rule.When(n) {
				return slices.Delete(n, i, i+1)
			}
			return n
		}
		n[i].Value = omit(n[i].Value, segments[1:], rule)
	}
	return node
}

// Redact leaves the hidden groups' fields out of an answer (a copy; the input is
// not touched) and adds the top-level `hidden` list. With nothing hidden the
// answer is returned as it is.
func Redact(table Redactions, id string, value any, hidden []string) (any, error) {
	if len(hidden) == 0 {
		return value, nil
	}
	rules, ok := table[id]
	if !ok {
		return nil, hiddenError(noRule)
	}
	copied := jsonx.Ordered(value)
	for _, r := range rules {
		if slices.ContainsFunc(r.Groups, func(g string) bool { return slices.Contains(hidden, g) }) {
			copied = omit(copied, strings.Split(r.Path, "."), r)
		}
	}
	if o, ok := copied.(jsonx.Object); ok {
		copied = append(slices.DeleteFunc(o, func(m jsonx.Member) bool { return m.Key == "hidden" }),
			jsonx.Member{Key: "hidden", Value: slices.Clone(hidden)})
	}
	return copied, nil
}
