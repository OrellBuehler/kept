package authpages_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/web"
)

const origin = "http://localhost"

func serve(t *testing.T) string {
	t.Helper()
	t.Setenv("ORIGIN", origin)
	d, err := db.Open(db.Config{Path: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	db.Use(d)
	s := httptest.NewServer(&web.Server{Config: web.Config{Origin: origin, BodyLimit: -1}})
	t.Cleanup(func() {
		s.Close()
		db.Use(nil)
		d.Close()
	})
	return s.URL
}

type answer struct {
	status  int
	body    map[string]any
	cookies map[string]string
	header  http.Header
}

func post(t *testing.T, url string, body any, cookies ...string) answer {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest("POST", url, strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", origin)
	if len(cookies) > 0 {
		req.Header.Set("Cookie", strings.Join(cookies, "; "))
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out := answer{status: res.StatusCode, cookies: map[string]string{}, header: res.Header}
	text, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(text, &out.body); err != nil {
		t.Fatalf("%d %s", res.StatusCode, text)
	}
	for _, c := range res.Cookies() {
		out.cookies[c.Name] = c.Value
	}
	return out
}

var encode = base64.RawURLEncoding.EncodeToString

// authenticator is a passkey in software.
type authenticator struct {
	key     *ecdsa.PrivateKey
	id      []byte
	counter uint32
}

func (a *authenticator) data(flags byte) []byte {
	a.counter++
	rp := sha256.Sum256([]byte("localhost"))
	return binary.BigEndian.AppendUint32(append(rp[:], flags), a.counter)
}

func clientData(t *testing.T, kind string, challenge any) []byte {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": origin, "crossOrigin": false})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (a *authenticator) credential(response map[string]any) map[string]any {
	return map[string]any{"id": encode(a.id), "rawId": encode(a.id), "type": "public-key", "response": response, "clientExtensionResults": map[string]any{}}
}

func (a *authenticator) register(t *testing.T, challenge any) map[string]any {
	t.Helper()
	point, err := a.key.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	cose, err := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: point[1:33], -3: point[33:]})
	if err != nil {
		t.Fatal(err)
	}
	// User present, user verified, attested credential data.
	data := append(a.data(0x45), make([]byte, 16)...)
	data = append(binary.BigEndian.AppendUint16(data, uint16(len(a.id))), a.id...)
	attestation, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": append(data, cose...)})
	if err != nil {
		t.Fatal(err)
	}
	return a.credential(map[string]any{"clientDataJSON": encode(clientData(t, "webauthn.create", challenge)),
		"attestationObject": encode(attestation), "transports": []string{"internal"}})
}

func (a *authenticator) assert(t *testing.T, challenge any) map[string]any {
	t.Helper()
	data, client := a.data(0x05), clientData(t, "webauthn.get", challenge)
	hash := sha256.Sum256(client)
	signed := sha256.Sum256(append(append([]byte{}, data...), hash[:]...))
	signature, err := ecdsa.SignASN1(rand.Reader, a.key, signed[:])
	if err != nil {
		t.Fatal(err)
	}
	return a.credential(map[string]any{"clientDataJSON": encode(client), "authenticatorData": encode(data), "signature": encode(signature)})
}

func challengeOf(a answer) any {
	options, _ := a.body["options"].(map[string]any)
	return options["challenge"]
}

func expect(t *testing.T, a answer, status int) answer {
	t.Helper()
	if a.status != status {
		t.Fatalf("status %d, want %d: %v", a.status, status, a.body)
	}
	return a
}

func TestPasskeys(t *testing.T) {
	url := serve(t) + "/api/auth/passkey/"
	ctx := context.Background()
	auth.PasskeyOptionsLimiter.Reset()
	user, err := auth.CreateFirstAdmin(ctx, auth.NewUser{Username: "alex", Password: "correct-horse-battery"})
	if err != nil {
		t.Fatal(err)
	}
	token, session, err := auth.CreateSession(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	signedIn := auth.SessionCookie + "=" + token

	expect(t, post(t, url+"register/options", map[string]any{}, signedIn), 403)
	if err := auth.MarkSessionReauthenticated(ctx, user.ID, session.ID, db.Now()); err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	device := &authenticator{key: key, id: []byte("synthetic-credential")}
	options := expect(t, post(t, url+"register/options", map[string]any{}, signedIn), 200)
	registration := map[string]any{"challengeId": options.body["challengeId"], "name": "Test key",
		"credential": device.register(t, challengeOf(options))}
	expect(t, post(t, url+"register/verify", registration, signedIn), 201)
	// A challenge works once.
	expect(t, post(t, url+"register/verify", registration, signedIn), 400)

	passwordless := func(sign func(challenge any) map[string]any) answer {
		options := expect(t, post(t, url+"login/options", map[string]any{"mode": "passwordless"}), 200)
		return post(t, url+"login/verify", map[string]any{"challengeId": options.body["challengeId"],
			"credential": sign(challengeOf(options)), "redirectTo": "/bills"})
	}
	ok := expect(t, passwordless(func(c any) map[string]any { return device.assert(t, c) }), 200)
	if ok.body["redirectTo"] != "/bills" || ok.cookies[auth.SessionCookie] == "" {
		t.Errorf("passwordless sign-in: %v %v", ok.body, ok.cookies)
	}
	// A counter that does not advance means a copy of the key.
	device.counter = 0
	expect(t, passwordless(func(c any) map[string]any { return device.assert(t, c) }), 400)
	device.counter = 10
	other, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, passwordless(func(c any) map[string]any {
		return (&authenticator{key: other, id: device.id, counter: 20}).assert(t, c)
	}), 400)

	first, err := auth.Authenticate(ctx, "alex", "correct-horse-battery", "-")
	if err != nil || first == nil || first.Pending == nil {
		t.Fatal("no second step after a password", err)
	}
	pending := auth.PendingCookie + "=" + first.Pending.Token
	second := expect(t, post(t, url+"login/options", map[string]any{"mode": "second_factor"}, pending), 200)
	done := expect(t, post(t, url+"login/verify", map[string]any{"credential": device.assert(t, challengeOf(second))}, pending), 200)
	if done.cookies[auth.SessionCookie] == "" {
		t.Error("no session after the second step")
	}

	stepUp := expect(t, post(t, url+"stepup/options", map[string]any{}, signedIn), 200)
	expect(t, post(t, url+"stepup/verify", map[string]any{"challengeId": stepUp.body["challengeId"],
		"password": "correct-horse-battery", "credential": device.assert(t, challengeOf(stepUp))}, signedIn), 200)
}

func TestSignInLimits(t *testing.T) {
	url := serve(t) + "/api/app/v1/auth/login"
	auth.LoginLimiter.Reset()
	if _, err := auth.CreateFirstAdmin(context.Background(), auth.NewUser{Username: "alex", Password: "correct-horse-battery"}); err != nil {
		t.Fatal(err)
	}
	wrong := map[string]any{"username": "alex", "password": "wrong-horse-battery"}
	for range auth.MaxFailuresPerUserIP {
		expect(t, post(t, url, wrong), 401)
	}
	limited := expect(t, post(t, url, wrong), 429)
	if limited.header.Get("Retry-After") != "900" || limited.body["message"] != "Too many attempts, try again in 15 minutes." {
		t.Error(limited.header.Get("Retry-After"), limited.body)
	}
}
