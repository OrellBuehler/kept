package tokens

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/calendar"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/oauth"
	"github.com/OrellBuehler/kept/server/internal/safenet"
	"github.com/OrellBuehler/kept/server/internal/web"
)

var calendarFields = []string{"id", "name", "showAmounts"}

var localSuffix = regexp.MustCompile(`\.(local|lan|internal|home\.arpa)$`)

// isLocal: whether only devices on the same network can reach the address, so a
// calendar service elsewhere cannot subscribe to it.
func isLocal(address string) (bool, error) {
	private, err := safenet.IsPrivateLiteralHost(address)
	if err != nil || private {
		return private, err
	}
	u, err := safenet.ParseURL(address)
	if err != nil {
		return false, err
	}
	return !strings.ContainsAny(u.Hostname, ".:") || localSuffix.MatchString(u.Hostname), nil
}

func loadCalendar(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	links, err := calendar.ListLinks(e.Ctx, user.ID)
	return web.M{"links": links, "max": calendar.MaxLinks}, err
}

func createLink(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	values := f.Values(calendarFields...)
	p := form.Parse(f)
	in := calendar.ParseLink(p)
	if !p.OK() {
		return web.Refuse("create", p.Errors(), values)
	}
	created, err := calendar.CreateLink(e.Ctx, user.ID, in)
	if err != nil {
		return web.LedgerFailure("create", err, values)
	}
	address := oauth.IssuerOf(e.URL) + "/calendar/" + created.Token + ".ics"
	local, err := isLocal(address)
	if err != nil {
		return nil, err
	}
	return web.Done("create", web.M{"id": created.ID, "url": address, "localOnly": local}), nil
}

func feed(e *web.Event) (*web.Response, error) {
	respond := func(status int, contentType string, body []byte) *web.Response {
		return web.NewResponse(status, contentType, body).
			Set("Cache-Control", "private, no-store").Set("Referrer-Policy", "no-referrer").Set("X-Robots-Tag", "noindex")
	}
	ip := auth.ClientKey(e.Address)
	attempt := auth.CalendarLinkLimiter.Acquire(ip, ip)
	if !attempt.Allowed {
		return respond(429, "", nil).Set("Retry-After", strconv.FormatInt((attempt.RetryAfterMs+999)/1000, 10)), nil
	}
	var owner *calendar.FeedOwner
	if token, ok := strings.CutSuffix(e.Params["file"], ".ics"); ok {
		var err error
		if owner, err = calendar.VerifyToken(e.Ctx, token); err != nil {
			attempt.Release()
			return nil, err
		}
	}
	if owner == nil {
		return respond(404, "", nil), nil
	}
	attempt.Release()

	body, err := calendar.Feed(e.Ctx, calendar.FeedOptions{UserID: owner.UserID, ShowAmounts: owner.ShowAmounts, Origin: oauth.IssuerOf(e.URL)})
	if err != nil {
		return nil, err
	}
	etag := `"` + auth.HashToken(body) + `"`
	// A proxy that compresses may hand the tag back weakened.
	if header := e.Header.Get("If-None-Match"); header != "" {
		for _, tag := range strings.Split(header, ",") {
			if strings.TrimPrefix(strings.TrimSpace(tag), "W/") == etag {
				return respond(304, "", nil).Set("ETag", etag), nil
			}
		}
	}
	return respond(200, "text/calendar; charset=utf-8", []byte(body)).
		Set("ETag", etag).Set("Content-Disposition", `inline; filename="kept.ics"`), nil
}

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/settings/calendar",
		App:   "settings/calendar",
		Load:  loadCalendar,
		Actions: map[string]web.Action{
			"create": createLink,
			"update": func(e *web.Event) (any, error) {
				user, err := e.RequireUser()
				if err != nil {
					return nil, err
				}
				f, err := e.Form()
				if err != nil {
					return nil, err
				}
				values := f.Values(calendarFields...)
				p := form.Parse(f)
				in := calendar.ParseLink(p)
				id := form.ID(p, "id")
				if !p.OK() {
					return web.Refuse("update", p.Errors(), values)
				}
				if err := calendar.UpdateLink(e.Ctx, user.ID, id, in); err != nil {
					return web.LedgerFailure("update", err, values)
				}
				return web.Done("update", nil), nil
			},
			"remove": func(e *web.Event) (any, error) {
				user, err := e.RequireUser()
				if err != nil {
					return nil, err
				}
				f, err := e.Form()
				if err != nil {
					return nil, err
				}
				p := form.Parse(f)
				id := form.ID(p, "id")
				if !p.OK() {
					return web.Fail(400, web.M{"action": "remove", "errors": p.Errors()})
				}
				if err := calendar.RemoveLink(e.Ctx, user.ID, id); err != nil {
					return web.LedgerFailure("remove", err, nil)
				}
				return web.Done("remove", nil), nil
			},
		},
	})
	web.RegisterEndpoint(web.Endpoint{Route: "calendar/[file]", Methods: map[string]web.Handler{
		"GET": feed,
		"HEAD": func(e *web.Event) (*web.Response, error) {
			res, err := feed(e)
			if res != nil {
				res.Body = nil
			}
			return res, err
		},
	}})
}
