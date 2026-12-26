package tokens

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/oauth"
	"github.com/OrellBuehler/kept/server/internal/web"
)

func request(path, contentType, body, ip string) *web.Event {
	e := &web.Event{
		Ctx: context.Background(), URL: &url.URL{Scheme: "http", Host: "localhost", Path: path}, Method: "POST",
		Header: map[string][]string{}, Body: []byte(body), Address: ip, Params: map[string]string{},
	}
	e.Header.Set("Content-Type", contentType)
	return e
}

func TestLimits(t *testing.T) {
	oauth.ResetLimiters()
	defer oauth.ResetLimiters()

	big := "grant_type=refresh_token&client_id=c&refresh_token=" + strings.Repeat("x", oauth.MaxBodyBytes)
	res, err := oauth.HandleToken(request("/oauth/token", "application/x-www-form-urlencoded", big, "203.0.113.1"))
	if err != nil || res.Status != 413 || !strings.Contains(string(res.Body), "The request body is too large.") {
		t.Fatalf("oversized body: %v %+v", err, res)
	}

	// Refused before anything is stored, so no database is needed.
	register := func() *web.Response {
		res, err := oauth.HandleRegister(request("/oauth/register", "text/plain", "", "203.0.113.2"))
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	for range oauth.RegistrationsPerHour {
		if res := register(); res.Status != 400 {
			t.Fatalf("registration: status %d", res.Status)
		}
	}
	if res := register(); res.Status != 429 || res.Header.Get("Retry-After") == "" || res.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("after %d registrations: %d %v", oauth.RegistrationsPerHour, res.Status, res.Header)
	}

	wrong := func() *web.Response {
		e := request("/calendar/nothing", "", "", "203.0.113.3")
		e.Method, e.Params = "GET", map[string]string{"file": "nothing"}
		res, err := feed(e)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	for range 1000 {
		res := wrong()
		if res.Status == 429 {
			if res.Header.Get("Retry-After") != "900" {
				t.Fatalf("Retry-After %q", res.Header.Get("Retry-After"))
			}
			return
		}
		if res.Status != 404 {
			t.Fatalf("wrong token: status %d", res.Status)
		}
	}
	t.Fatal("wrong calendar tokens are never slowed down")
}
