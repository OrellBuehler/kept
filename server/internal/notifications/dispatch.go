package notifications

import (
	"context"
	"log"

	"github.com/OrellBuehler/kept/server/internal/crypto"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/safenet"
)

func send(ctx context.Context, userID, kind string, m Message, smtp *SMTPConfig) error {
	config, err := GetChannelConfig(ctx, userID, kind)
	if crypto.IsUnreadable(err) {
		return channelError("decrypt_failed", "The saved settings cannot be read; KEPT_SECRET_KEY may have changed. Save them again.")
	}
	if err != nil {
		return err
	}
	if config == nil {
		return channelError("not_configured", "Not configured.")
	}
	if kind == "email" {
		allowed, err := MayUseEmail(ctx, userID)
		if err != nil {
			return err
		}
		if !allowed {
			return channelError("email_not_allowed", "Email notifications are limited to administrators.")
		}
		if smtp == nil {
			return channelError("smtp_not_configured", "The administrator has not configured SMTP.")
		}
		return sendEmail(ctx, *smtp, config.To, m)
	}
	allowPrivate, err := safenet.PrivateNetworkAllowedForUser(ctx, userID)
	if err != nil {
		return err
	}
	if kind == "ntfy" {
		return sendNtfy(ctx, *config, m, allowPrivate)
	}
	return sendWebhook(ctx, *config, m, allowPrivate)
}

type SendResult struct {
	OK     bool   `json:"ok"`
	Reason string `json:"reason,omitempty"`
}

func (r SendResult) JSONObject() jsonx.Object {
	out := jsonx.Object{{Key: "ok", Value: r.OK}}
	if !r.OK {
		out = append(out, jsonx.Member{Key: "reason", Value: r.Reason})
	}
	return out
}

// sendVia sends through one channel and records the outcome; failures are logged by code only.
func sendVia(ctx context.Context, userID, kind string, m Message, smtp *SMTPConfig) (SendResult, error) {
	err := send(ctx, userID, kind, m, smtp)
	if err == nil {
		return SendResult{OK: true}, RecordChannelResult(ctx, userID, kind, nil)
	}
	code, reason := "unknown", "Sending failed unexpectedly."
	if failed := ChannelFailure(err); failed != nil {
		code, reason = failed.Code, failed.Reason
	}
	log.Printf("notification delivery failed %s %s", kind, code)
	return SendResult{Reason: reason}, RecordChannelResult(ctx, userID, kind, &reason)
}

// Deliver sends through every enabled channel and returns how many accepted the message.
func Deliver(ctx context.Context, userID string, m Message, smtp *SMTPConfig) (int, error) {
	channels, err := ListChannels(ctx, userID)
	if err != nil {
		return 0, err
	}
	delivered := 0
	for _, c := range channels {
		if !c.Enabled {
			continue
		}
		if c.NeedsReentry {
			log.Printf("notification channel skipped %s secret_unreadable", c.Kind)
			continue
		}
		if c.Kind == "email" {
			allowed, err := MayUseEmail(ctx, userID)
			if err != nil {
				return delivered, err
			}
			if !allowed {
				log.Printf("notification channel skipped %s email_not_allowed", c.Kind)
				continue
			}
		}
		result, err := sendVia(ctx, userID, c.Kind, m, smtp)
		if err != nil {
			return delivered, err
		}
		if result.OK {
			delivered++
		}
	}
	return delivered, nil
}

var TestMessage = Message{Title: "Kept test notification", Body: "If you can read this, this channel works."}

func SendTest(ctx context.Context, userID, kind string, smtp *SMTPConfig) (SendResult, error) {
	return sendVia(ctx, userID, kind, TestMessage, smtp)
}
