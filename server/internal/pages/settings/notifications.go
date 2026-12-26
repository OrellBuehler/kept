package settings

import (
	"slices"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/notifications"
	"github.com/OrellBuehler/kept/server/internal/safenet"
	"github.com/OrellBuehler/kept/server/internal/web"
)

// channelForm reads what every channel action needs: the signed-in user, the
// form and its channel kind, "" when unknown.
func channelForm(e *web.Event) (user *auth.SessionUser, f *form.Form, kind string, err error) {
	if user, err = e.RequireUser(); err != nil {
		return
	}
	if f, err = e.Form(); err != nil {
		return
	}
	if v := f.Value("kind"); slices.Contains(notifications.ChannelKinds, v) {
		kind = v
	}
	return
}

func channelRefused(status int, kind, field, message string) (any, error) {
	out := jsonx.Object{{Key: "action", Value: "channel"}}
	if kind != "" {
		out = append(out, jsonx.Member{Key: "kind", Value: kind})
	}
	return web.Fail(status, append(out, jsonx.Member{Key: "errors", Value: jsonx.Object{{Key: field, Value: []string{message}}}}))
}

func unknownChannel() (any, error) { return channelRefused(400, "", "form", "Unknown channel.") }

func channelDone(kind string, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return web.M{"success": true, "action": "channel", "kind": kind}, nil
}

func saveChannel(e *web.Event) (any, error) {
	user, f, kind, err := channelForm(e)
	if err != nil {
		return nil, err
	}
	if kind == "" {
		return unknownChannel()
	}
	if kind == "email" && user.Role != auth.RoleAdmin {
		return channelRefused(403, kind, "form", "Email notifications are limited to administrators.")
	}
	if kind == "email" && notifications.SMTP() == nil {
		return channelRefused(400, "", "form", "The administrator has not configured email.")
	}
	p := form.Parse(f)
	config := notifications.ParseChannel(kind)(p)
	if !p.OK() {
		return web.Fail(400, jsonx.Object{{Key: "action", Value: "channel"}, {Key: "kind", Value: kind}, {Key: "errors", Value: p.Errors()}})
	}
	options := notifications.SaveChannelOptions{DropSecret: f.Value("removeSecret") == "on"}
	target, targetField := "", ""
	switch kind {
	case "ntfy":
		options.KeepSecret, options.SecretSentTo = "token", "serverUrl"
		target, targetField = config.ServerURL, "serverUrl"
	case "webhook":
		options.KeepSecret = "secret"
		target, targetField = config.URL, "url"
	}
	if target != "" {
		err := notifications.AssertAllowedURL(e.Ctx, target, safenet.PrivateNetworkAllowed(user.Role), nil)
		if failed := notifications.ChannelFailure(err); failed != nil {
			return channelRefused(400, kind, targetField, failed.Reason)
		}
		if err != nil {
			return nil, err
		}
	}
	// A blank secret keeps the stored one. If the stored one cannot be read
	// there is nothing to keep: it must be entered again or removed explicitly.
	saved, err := notifications.SaveChannel(e.Ctx, user.ID, kind, config, options)
	switch {
	case err != nil:
		return nil, err
	case saved.Reason == notifications.SecretOriginChanged:
		return channelRefused(400, kind, "token",
			`The server address changed. Enter the access token again, or tick "Remove the saved secret"; the saved one is not sent to a different server.`)
	case !saved.OK:
		field := options.KeepSecret
		if field == "" {
			field = "form"
		}
		return channelRefused(400, kind, field, `The saved secret can no longer be read. Enter it again, or tick "Remove the saved secret".`)
	}
	return channelDone(kind, nil)
}

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/settings/notifications",
		App:   "settings/notifications",
		Load: func(e *web.Event) (any, error) {
			user, err := e.RequireUser()
			if err != nil {
				return nil, err
			}
			channels, err := notifications.ListChannels(e.Ctx, user.ID)
			if err != nil {
				return nil, err
			}
			settings, err := notifications.GetSettings(e.Ctx, user.ID)
			if err != nil {
				return nil, err
			}
			email := notifications.SMTP() != nil
			var blocked *string
			switch {
			case !email:
				blocked = new("smtp")
			case user.Role != auth.RoleAdmin:
				blocked = new("admin")
			}
			kinds := notifications.ChannelKinds
			if blocked != nil {
				kinds = slices.DeleteFunc(slices.Clone(kinds), func(k string) bool { return k == "email" })
			}
			return web.M{"settings": settings, "channels": channels, "emailBlocked": blocked, "kinds": kinds}, nil
		},
		Actions: map[string]web.Action{
			"saveSettings": func(e *web.Event) (any, error) {
				user, err := e.RequireUser()
				if err != nil {
					return nil, err
				}
				f, err := e.Form()
				if err != nil {
					return nil, err
				}
				p := form.Parse(f)
				in := notifications.ParseSettings(p)
				if !p.OK() {
					return web.Fail(400, jsonx.Object{{Key: "action", Value: "saveSettings"}, {Key: "errors", Value: p.Errors()}})
				}
				if err := notifications.SaveSettings(e.Ctx, user.ID, in); err != nil {
					return nil, err
				}
				return web.M{"success": true, "action": "saveSettings"}, nil
			},
			"saveChannel": saveChannel,
			"toggleChannel": func(e *web.Event) (any, error) {
				user, f, kind, err := channelForm(e)
				if err != nil {
					return nil, err
				}
				if kind == "" {
					return unknownChannel()
				}
				return channelDone(kind, notifications.SetChannelEnabled(e.Ctx, user.ID, kind, f.Value("enabled") == "true"))
			},
			"deleteChannel": func(e *web.Event) (any, error) {
				user, _, kind, err := channelForm(e)
				if err != nil {
					return nil, err
				}
				if kind == "" {
					return unknownChannel()
				}
				return channelDone(kind, notifications.DeleteChannel(e.Ctx, user.ID, kind))
			},
			"testChannel": func(e *web.Event) (any, error) {
				user, _, kind, err := channelForm(e)
				if err != nil {
					return nil, err
				}
				if kind == "" {
					return unknownChannel()
				}
				result, err := notifications.SendTest(e.Ctx, user.ID, kind, notifications.SMTP())
				return web.M{"action": "test", "kind": kind, "result": result}, err
			},
		},
	})
}
