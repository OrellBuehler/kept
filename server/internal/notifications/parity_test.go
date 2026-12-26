package notifications

import (
	"context"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"notifications.registerNotifications": func() error {
			stop, err := Register(nil)
			if err == nil {
				stop()
			}
			return err
		},
		"notifications/channels/guard.assertAllowedUrl": func(ctx context.Context, url string, o struct {
			AllowPrivate bool `json:"allowPrivate"`
		}) error {
			return AssertAllowedURL(ctx, url, o.AllowPrivate, nil)
		},
		"notifications/channels/http.normalizeUrl": func(input string) *string {
			if v, ok := NormalizeURL(input); ok {
				return &v
			}
			return nil
		},
		"notifications/evaluate.digest":           Digest,
		"notifications/evaluate.evaluateTriggers": EvaluateTriggers,
		"notifications/sign.signBody":             SignBody,
		"notifications/smtp.readSmtpConfig": func(env map[string]string) (*SMTPConfig, error) {
			return ReadSMTPConfig(func(k string) string { return env[k] })
		},
		"notifications/store.deleteChannel":       DeleteChannel,
		"notifications/store.getChannelConfig":    GetChannelConfig,
		"notifications/store.getSettings":         GetSettings,
		"notifications/store.listChannels":        ListChannels,
		"notifications/store.markSent":            MarkSent,
		"notifications/store.recordChannelResult": RecordChannelResult,
		"notifications/store.saveChannel":         SaveChannel,
		"notifications/store.saveSettings":        SaveSettings,
		"notifications/store.sentKeys":            SentKeys,
		"notifications/store.setChannelEnabled":   SetChannelEnabled,
		"notifications/store.usersWithTriggers":   UsersWithTriggers,
	}, nil)
}
