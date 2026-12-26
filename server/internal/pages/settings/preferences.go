package settings

import (
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/preferences"
	"github.com/OrellBuehler/kept/server/internal/web"
)

func init() {
	save := func(change func(p *form.Parser) func(*preferences.Preferences)) web.Action {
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
			patch := change(p)
			if !p.OK() {
				return web.Fail(400, web.M{"errors": p.Errors()})
			}
			if _, err := preferences.Update(e.Ctx, user.ID, patch); err != nil {
				return nil, err
			}
			return web.M{"success": true}, nil
		}
	}
	web.RegisterPage(web.Page{
		Route: "(app)/settings/preferences",
		App:   "settings/preferences",
		Load: func(e *web.Event) (any, error) {
			user, err := e.RequireUser()
			if err != nil {
				return nil, err
			}
			p, err := preferences.Get(e.Ctx, user.ID)
			return web.M{"preferences": p}, err
		},
		Actions: map[string]web.Action{
			"save": save(func(p *form.Parser) func(*preferences.Preferences) {
				in := preferences.Parse(p)
				return func(p *preferences.Preferences) { *p = in }
			}),
			"setBlur": save(func(p *form.Parser) func(*preferences.Preferences) {
				blur := p.Str("blurAmounts").OneOf([]string{"true", "false"}, "Send true or false.").Get() == "true"
				return func(p *preferences.Preferences) { p.BlurAmounts = blur }
			}),
		},
	})
}
