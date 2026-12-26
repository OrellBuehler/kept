package notifications

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/safenet"
)

const sendTimeout = 10 * time.Second

// SignatureHeader carries the HMAC of a webhook's body.
const SignatureHeader = "x-kept-signature"

// SignBody is `sha256=<hex>`, the HMAC of the exact request body.
func SignBody(secret, body string) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(body))
	return "sha256=" + hex.EncodeToString(h.Sum(nil))
}

// NormalizeURL accepts http and https without credentials and removes trailing slashes.
func NormalizeURL(input string) (string, bool) {
	u, err := safenet.ParseURL(input)
	if err != nil || u.Username != "" || u.Password != "" {
		return "", false
	}
	normal := u.Origin() + strings.TrimRight(u.Path, "/")
	if u.Query != "" {
		normal += "?" + u.Query
	}
	return normal, true
}

// channelFailure turns a blocked or unresolvable destination into a channel
// error; anything else is returned unchanged.
func channelFailure(err error) error {
	var refused *safenet.PrivateNetworkError
	if !errors.As(err, &refused) {
		return err
	}
	if refused.Code == safenet.DNSFailure {
		return channelError("dns", "The host name could not be resolved.")
	}
	return channelError("blocked_address", refused.Error())
}

// AssertAllowedURL refuses private destinations unless allowPrivate; see
// safenet.PrivateNetworkAllowed for who gets it. Runs at save and at send time.
func AssertAllowedURL(ctx context.Context, url string, allowPrivate bool, lookup safenet.Lookup) error {
	return channelFailure(safenet.AssertHostAllowed(ctx, url, allowPrivate, lookup))
}

// postJSON posts a JSON body; redirects are never followed. A destination that
// must stay public is resolved once and connected to by the checked address, so
// DNS rebinding cannot reach the private network.
func postJSON(ctx context.Context, url string, body []byte, headers map[string]string, allowPrivate bool, lookup safenet.Lookup) error {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	unreachable := channelError("network", "The server could not be reached.")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return unreachable
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	var res *http.Response
	if allowPrivate {
		res, err = safenet.Fetch(req, false)
	} else {
		res, err = safenet.PinnedFetch(req, safenet.Options{Lookup: lookup})
	}
	if err != nil {
		if mapped := channelFailure(err); ChannelFailure(mapped) != nil {
			return mapped
		}
		var timeout net.Error
		if ctx.Err() != nil || errors.As(err, &timeout) && timeout.Timeout() {
			return channelError("timeout", "The server did not answer in time.")
		}
		return unreachable
	}
	// The response body is never read, logged or shown: the channel must not be a read oracle.
	_ = res.Body.Close()
	switch s := res.StatusCode; {
	case s >= 300 && s < 400:
		return channelError("redirect", "The server answered with a redirect; use the final address.")
	case s == 401 || s == 403:
		return channelError("unauthorized", "The server rejected the credentials.")
	case s < 200 || s > 299:
		return channelError("http", "The server answered with a "+string(rune('0'+s/100))+"xx status.")
	}
	return nil
}

// sendNtfy publishes as JSON to the server root, so titles and bodies may be any text.
func sendNtfy(ctx context.Context, c ChannelConfig, m Message, allowPrivate bool) error {
	headers := map[string]string{}
	if c.Token != "" {
		headers["Authorization"] = "Bearer " + c.Token
	}
	body := jsonx.Marshal(jsonx.Object{{Key: "topic", Value: c.Topic}, {Key: "title", Value: m.Title}, {Key: "message", Value: m.Body}})
	return postJSON(ctx, c.ServerURL, body, headers, allowPrivate, nil)
}

// sendWebhook posts the message; with a secret the body is signed.
func sendWebhook(ctx context.Context, c ChannelConfig, m Message, allowPrivate bool) error {
	body := jsonx.Marshal(jsonx.Object{{Key: "source", Value: "kept"}, {Key: "title", Value: m.Title},
		{Key: "message", Value: m.Body}, {Key: "sentAt", Value: clock.Now().ISO()}})
	headers := map[string]string{}
	if c.Secret != "" {
		headers[SignatureHeader] = SignBody(c.Secret, string(body))
	}
	return postJSON(ctx, c.URL, body, headers, allowPrivate, nil)
}

func sendEmail(ctx context.Context, smtp SMTPConfig, to string, m Message) error {
	err := smtp.send(ctx, to, m)
	if err == nil {
		return nil
	}
	code := "unknown"
	var failed *smtpError
	if errors.As(err, &failed) {
		code = failed.code
	}
	switch code {
	case "EAUTH":
		return channelError("smtp_auth", "The mail server rejected the login.")
	case "EENVELOPE":
		return channelError("smtp_envelope", "The mail server refused the address.")
	}
	return channelError("smtp_"+code, "The mail server could not be reached or refused the message.")
}
