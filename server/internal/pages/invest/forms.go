package invest

import (
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/web"
)

// submitted is a form of a signed-in user, for actions that read it in steps.
type submitted struct {
	action string
	userID string
	form   *form.Form
	values any
}

func read(e *web.Event, action string, fields ...string) (submitted, error) {
	user, err := e.RequireUser()
	if err != nil {
		return submitted{}, err
	}
	f, err := e.Form()
	if err != nil {
		return submitted{}, err
	}
	return submitted{action, user.ID, f, f.Values(fields...)}, nil
}

// parse reads the form with fn; a form with problems is the returned refusal.
func parse[T any](s submitted, fn func(p *form.Parser) T) (T, error) {
	p := form.Parse(s.form)
	in := fn(p)
	if !p.OK() {
		_, err := web.Refuse(s.action, p.Errors(), s.values)
		return in, err
	}
	return in, nil
}

func (s submitted) done(more web.M, err error) (any, error) {
	if err != nil {
		return web.LedgerFailure(s.action, err, s.values)
	}
	return web.Done(s.action, more), nil
}

func idField(name string) func(p *form.Parser) string {
	return func(p *form.Parser) string { return form.ID(p, name) }
}
