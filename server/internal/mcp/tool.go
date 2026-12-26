package mcp

import (
	"context"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/money"
)

// defaultLimit is the page size of a list tool.
const defaultLimit = 25

// toolContext is what a tool gets: the grant and a few facts about the
// deployment. Tools filter every read through the grant's visibility, and check
// it before a write.
type toolContext struct {
	*session
	ctx    context.Context
	userID string
}

// holds reports whether the connection has a scope. A tool that returns
// something belonging to another scope returns it only then.
func (c *toolContext) holds(s string) bool { return c.grant.HasScope(s) }

func (c *toolContext) requireTransaction(id string) error {
	return c.grant.Visibility.RequireTransaction(c.ctx, c.userID, id)
}

func (c *toolContext) requireAccount(id string) error {
	if !c.grant.Visibility.AccountAllowed(id) {
		return errs.NotFound("Account")
	}
	return nil
}

func (c *toolContext) requireCategory(id string) error {
	if !c.grant.Visibility.CategoryAllowed(&id) {
		return errs.NotFound("Category")
	}
	return nil
}

type handler func(c *toolContext, args arguments) (any, error)

// handlers is what each tool of the registry does.
var handlers = map[string]handler{}

// arguments of a call, already checked against the tool's input schema.
type arguments map[string]any

func (a arguments) has(name string) bool { _, ok := a[name]; return ok }

// text is a string argument, "" when absent or null.
func (a arguments) text(name string) string { s, _ := a[name].(string); return s }

// optional is a string argument, nil when absent or null.
func (a arguments) optional(name string) *string {
	if s, ok := a[name].(string); ok {
		return &s
	}
	return nil
}

func (a arguments) number(name string) *int {
	if n, ok := a[name].(float64); ok {
		v := int(n)
		return &v
	}
	return nil
}

func (a arguments) limit() int {
	if n := a.number("limit"); n != nil {
		return *n
	}
	return defaultLimit
}

func (a arguments) strings(name string) []string {
	list, _ := a[name].([]any)
	out := make([]string, len(list))
	for i, v := range list {
		out[i], _ = v.(string)
	}
	return out
}

// formValue is the text a form would send for a value; null is "".
func formValue(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case *string:
		if t != nil {
			return *t
		}
	case *int64:
		if t != nil {
			return js.Num(float64(*t))
		}
	case int64:
		return js.Num(float64(t))
	case float64:
		return js.Num(t)
	}
	return ""
}

// asForm is the form-shaped values the services' own schemas parse.
func asForm(values map[string]any) map[string]any {
	out := make(map[string]any, len(values))
	for k, v := range values {
		out[k] = formValue(v)
	}
	return out
}

// parsed turns the first refusal of a service's own schema into the error the
// model is told.
func parsed(p *form.Parser) error {
	if p.OK() {
		return nil
	}
	issue := p.Issues()[0]
	if issue.Path == "" {
		return errs.New(errs.Invalid, issue.Message)
	}
	return errs.ForField(errs.Invalid, "Invalid "+issue.Path+": "+issue.Message, issue.Path)
}

// parsedQuery names the arguments a list's query refused, never their values.
func parsedQuery(p *form.Parser) error {
	if p.OK() {
		return nil
	}
	var paths []string
	for _, i := range p.Issues() {
		if i.Path != "" && !slices.Contains(paths, i.Path) && len(paths) < 5 {
			paths = append(paths, i.Path)
		}
	}
	if len(paths) == 0 {
		return errs.New(errs.Invalid, "Invalid input.")
	}
	return errs.New(errs.Invalid, "Invalid input: "+strings.Join(paths, ", ")+".")
}

// object is a JSON object from keys and values in turn.
func object(pairs ...any) jsonx.Object {
	out := make(jsonx.Object, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, jsonx.Member{Key: pairs[i].(string), Value: pairs[i+1]})
	}
	return out
}

func each[T any](list []T, fn func(T) jsonx.Object) []any {
	out := make([]any, len(list))
	for i, v := range list {
		out[i] = fn(v)
	}
	return out
}

// decimal is minor units as a plain decimal string in the currency's own precision.
func decimal(amount int64, currency string) string {
	return money.Decimal(amount, money.Exponent(currency))
}

func decimalOrNil(amount *int64, currency string) any {
	if amount == nil {
		return nil
	}
	return decimal(*amount, currency)
}

func when(ok bool, v any) any {
	if ok {
		return v
	}
	return nil
}
