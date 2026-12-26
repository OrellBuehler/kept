package web

import (
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

// FormAction is the usual form of a signed-in user: parse the form, refuse it
// with a 400 `{action, errors, values}` when something is wrong with it, run,
// and answer `{success: true, action, …}` with what run returned. fields are
// echoed back in `values`; never list a secret.
func FormAction[T any](name string, fields []string, parse func(p *form.Parser) T, run func(e *Event, userID string, in T) (M, error)) Action {
	return func(e *Event) (any, error) {
		user, err := e.RequireUser()
		if err != nil {
			return nil, err
		}
		f, err := e.Form()
		if err != nil {
			return nil, err
		}
		values := f.Values(fields...)
		p := form.Parse(f)
		in := parse(p)
		if !p.OK() {
			return Refuse(name, p.Errors(), values)
		}
		out, err := run(e, user.ID, in)
		if err != nil {
			return LedgerFailure(name, err, values)
		}
		return Done(name, out), nil
	}
}

// Refuse is the 400 answer to a form with problems.
func Refuse(action string, errors form.Errors, values any) (any, error) {
	return Fail(400, jsonx.Object{{Key: "action", Value: action}, {Key: "errors", Value: errors}, {Key: "values", Value: values}})
}

// Done is the answer to a form that was carried out.
func Done(action string, more M) any {
	out := M{"success": true, "action": action}
	for k, v := range more {
		out[k] = v
	}
	return out
}

// NoInput is the parser of an action without fields.
func NoInput(*form.Parser) struct{} { return struct{}{} }
