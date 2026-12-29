package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"strings"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/crypto"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/weburl"
)

const (
	rpName            = "Kept"
	ceremonyTimeoutMs = 60000
)

// The algorithms offered and accepted: ML-DSA-44, ES384, EdDSA, ES256, RS256.
var passkeyAlgorithms = []int64{-48, -35, -8, -7, -257}

// WebauthnConfig is the relying party.
type WebauthnConfig struct {
	RPID   string `json:"rpID"`
	Origin string `json:"origin"`
}

// RelyingParty is derived from ORIGIN (the public URL). Without it the request
// URL is used, which is only right when Kept is not behind a proxy.
func RelyingParty(request *url.URL) (WebauthnConfig, error) {
	address := request.Scheme + "://" + request.Host
	if v := js.Trim(os.Getenv("ORIGIN")); v != "" {
		address = v
	}
	u, ok := weburl.Parse(address)
	if !ok {
		return WebauthnConfig{}, errors.New("ORIGIN is not a URL")
	}
	id := u.Host()
	if u.Port != "" {
		id = strings.TrimSuffix(id, ":"+u.Port)
	}
	return WebauthnConfig{RPID: id, Origin: u.Origin()}, nil
}

type PasskeyInfo struct {
	ID         string      `db:"id" json:"id"`
	Name       string      `db:"name" json:"name"`
	DeviceType string      `db:"device_type" json:"deviceType"`
	BackedUp   bool        `db:"backed_up" json:"backedUp"`
	CreatedAt  db.Instant  `db:"created_at" json:"createdAt"`
	LastUsedAt *db.Instant `db:"last_used_at" json:"lastUsedAt"`
}

func ListPasskeys(ctx context.Context, userID string) ([]PasskeyInfo, error) {
	return db.All[PasskeyInfo](ctx, "SELECT "+db.Cols[PasskeyInfo]("")+" FROM passkeys WHERE user_id = ? ORDER BY created_at, id", userID)
}

func passkeyNotFound() error { return Err(PasskeyNotFound, "Passkey not found.") }

func passkeyName(ctx context.Context, userID, passkeyID string) (string, error) {
	name, err := db.First[string](ctx, "SELECT name FROM passkeys WHERE id = ? AND user_id = ? LIMIT 1", passkeyID, userID)
	if err != nil {
		return "", err
	}
	if name == nil {
		return "", passkeyNotFound()
	}
	return *name, nil
}

func RenamePasskey(ctx context.Context, userID, passkeyID, name string) error {
	return db.Tx(ctx, func(ctx context.Context) error {
		before, err := passkeyName(ctx, userID, passkeyID)
		if err != nil {
			return err
		}
		if _, err := db.Update(ctx, "passkeys", db.Values{"name": name}, "id = ? AND user_id = ?", passkeyID, userID); err != nil {
			return err
		}
		return record(ctx, "passkey.update", userID, Subject{ID: passkeyID, Name: name,
			Before: audit.Snapshot{"name": before}, After: audit.Snapshot{"name": name}})
	})
}

func DeletePasskey(ctx context.Context, userID, passkeyID string) error {
	var name string
	err := RemoveSecondFactor(ctx, userID, func(ctx context.Context) (err error) {
		if name, err = passkeyName(ctx, userID, passkeyID); err != nil {
			return err
		}
		_, err = db.Delete(ctx, "passkeys", "id = ? AND user_id = ?", passkeyID, userID)
		return err
	})
	if err != nil {
		return err
	}
	return LogEvent(ctx, "passkey_removed", userID, "", Subject{ID: passkeyID, Name: name})
}

func parseTransports(raw *string) []string {
	out := []string{}
	if raw == nil || *raw == "" {
		return out
	}
	var list []any
	var v any
	if err := json.Unmarshal([]byte(*raw), &v); err != nil {
		log.Printf("Stored passkey transports are malformed: %s", errs.Describe(err))
		return out
	}
	list, _ = v.([]any)
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

type CredentialDescriptor struct {
	ID         string   `json:"id"`
	Transports []string `json:"transports"`
	Type       string   `json:"type"`
}

func credentialsOf(ctx context.Context, userID string) ([]CredentialDescriptor, error) {
	rows, err := db.All[struct {
		CredentialID string  `db:"credential_id"`
		Transports   *string `db:"transports"`
	}](ctx, "SELECT credential_id, transports FROM passkeys WHERE user_id = ? ORDER BY created_at, id", userID)
	out := make([]CredentialDescriptor, len(rows))
	for i, r := range rows {
		out[i] = CredentialDescriptor{strings.ReplaceAll(r.CredentialID, "=", ""), parseTransports(r.Transports), "public-key"}
	}
	return out, err
}

type RelyingPartyEntity struct {
	Name string `json:"name"`
	ID   string `json:"id"`
}

type UserEntity struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
}

type CredentialParameter struct {
	Alg  int64  `json:"alg"`
	Type string `json:"type"`
}

type AuthenticatorSelection struct {
	ResidentKey        string `json:"residentKey"`
	UserVerification   string `json:"userVerification"`
	RequireResidentKey bool   `json:"requireResidentKey"`
}

// RegistrationOptions is what navigator.credentials.create is given.
type RegistrationOptions struct {
	Challenge              string                 `json:"challenge"`
	RP                     RelyingPartyEntity     `json:"rp"`
	User                   UserEntity             `json:"user"`
	PubKeyCredParams       []CredentialParameter  `json:"pubKeyCredParams"`
	Timeout                int64                  `json:"timeout"`
	Attestation            string                 `json:"attestation"`
	ExcludeCredentials     []CredentialDescriptor `json:"excludeCredentials"`
	AuthenticatorSelection AuthenticatorSelection `json:"authenticatorSelection"`
	Extensions             struct {
		CredProps bool `json:"credProps"`
	} `json:"extensions"`
	Hints []string `json:"hints"`
}

// AuthenticationOptions is what navigator.credentials.get is given.
type AuthenticationOptions struct {
	RPID             string                 `json:"rpId"`
	Challenge        string                 `json:"challenge"`
	AllowCredentials []CredentialDescriptor `json:"allowCredentials,omitempty"`
	Timeout          int64                  `json:"timeout"`
	UserVerification string                 `json:"userVerification"`
}

func encode(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// decodeURL64 reads base64url, with or without padding.
func decodeURL64(s string) ([]byte, error) {
	s = strings.NewReplacer("+", "-", "/", "_").Replace(strings.TrimRight(s, "="))
	return base64.RawURLEncoding.DecodeString(s)
}

func BeginRegistration(ctx context.Context, user SessionUser, config WebauthnConfig) (*RegistrationOptions, error) {
	existing, err := credentialsOf(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	display := user.Username
	if user.DisplayName != nil {
		display = *user.DisplayName
	}
	out := &RegistrationOptions{
		Challenge:              encode(crypto.RandomBytes(32)),
		RP:                     RelyingPartyEntity{rpName, config.RPID},
		User:                   UserEntity{encode([]byte(user.ID)), user.Username, display},
		Timeout:                ceremonyTimeoutMs,
		Attestation:            "none",
		ExcludeCredentials:     existing,
		AuthenticatorSelection: AuthenticatorSelection{ResidentKey: "preferred", UserVerification: "required"},
		Hints:                  []string{},
	}
	out.Extensions.CredProps = true
	for _, alg := range passkeyAlgorithms {
		out.PubKeyCredParams = append(out.PubKeyCredParams, CredentialParameter{alg, "public-key"})
	}
	return out, nil
}

// BeginAuthentication with a user restricts the ceremony to their credentials
// (second factor); with "" any registered passkey may be used to look up the user.
func BeginAuthentication(ctx context.Context, userID string, config WebauthnConfig) (*AuthenticationOptions, error) {
	out := &AuthenticationOptions{RPID: config.RPID, Challenge: encode(crypto.RandomBytes(32)), Timeout: ceremonyTimeoutMs, UserVerification: "required"}
	if userID == "" {
		return out, nil
	}
	var err error
	out.AllowCredentials, err = credentialsOf(ctx, userID)
	return out, err
}

// CredentialResponse is the credential a browser returns from a ceremony.
type CredentialResponse struct {
	ID       string         `json:"id"`
	RawID    string         `json:"rawId"`
	Type     string         `json:"type"`
	Response map[string]any `json:"response"`
}

func (c CredentialResponse) member(name string) ([]byte, error) {
	s, ok := c.Response[name].(string)
	if !ok {
		return nil, fmt.Errorf("credential response %s is not a string", name)
	}
	return decodeURL64(s)
}

// checkClientData checks what the browser signed over and returns its hash.
func checkClientData(c CredentialResponse, ceremony, challenge string, config WebauthnConfig) ([]byte, error) {
	if c.ID == "" || c.ID != c.RawID {
		return nil, errors.New("credential ID is missing or not base64url")
	}
	if c.Type != "public-key" {
		return nil, errors.New("unexpected credential type")
	}
	raw, err := c.member("clientDataJSON")
	if err != nil {
		return nil, err
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, errors.New("clientDataJSON is not JSON")
	}
	if data["type"] != ceremony {
		return nil, errors.New("unexpected response type")
	}
	if data["challenge"] != challenge {
		return nil, errors.New("unexpected challenge")
	}
	crossOrigin, _ := data["crossOrigin"].(bool)
	if top, _ := data["topOrigin"].(string); top != "" {
		// No embedding page is expected.
		return nil, fmt.Errorf("unexpected top origin (cross-origin %t)", crossOrigin)
	}
	if data["origin"] != config.Origin {
		return nil, errors.New("unexpected response origin")
	}
	if binding := data["tokenBinding"]; binding != nil {
		m, ok := binding.(map[string]any)
		status, _ := m["status"].(string)
		if !ok || status != "present" && status != "supported" && status != "not-supported" && status != "notSupported" {
			return nil, errors.New("unexpected token binding")
		}
	}
	hash := sha256.Sum256(raw)
	return hash[:], nil
}

func checkAuthData(a protocol.AuthenticatorData, config WebauthnConfig) error {
	want := sha256.Sum256([]byte(config.RPID))
	switch {
	case config.RPID == "" || subtle.ConstantTimeCompare(a.RPIDHash, want[:]) != 1:
		return errors.New("unexpected RP ID hash")
	case !a.Flags.HasUserPresent():
		return errors.New("user not present")
	case !a.Flags.HasUserVerified():
		return errors.New("user could not be verified")
	}
	return nil
}

func backupState(f protocol.AuthenticatorFlags) (deviceType string, backedUp bool, err error) {
	deviceType, backedUp = "singleDevice", f.HasBackupState()
	if f.HasBackupEligible() {
		deviceType = "multiDevice"
	} else if backedUp {
		err = errors.New("single-device credential says it is backed up")
	}
	return deviceType, backedUp, err
}

type registered struct {
	credentialID, publicKey []byte
	counter                 int64
	transports              *string
	deviceType              string
	backedUp                bool
}

func verifyRegistration(c CredentialResponse, challenge string, config WebauthnConfig) (*registered, error) {
	clientDataHash, err := checkClientData(c, "webauthn.create", challenge, config)
	if err != nil {
		return nil, err
	}
	raw, err := c.member("attestationObject")
	if err != nil {
		return nil, err
	}
	var att protocol.AttestationObject
	if err := webauthncbor.Unmarshal(raw, &att); err != nil {
		return nil, err
	}
	if err := att.AuthData.Unmarshal(att.RawAuthData); err != nil {
		return nil, err
	}
	auth := att.AuthData
	if err := checkAuthData(auth, config); err != nil {
		return nil, err
	}
	if len(auth.AttData.CredentialID) == 0 || len(auth.AttData.CredentialPublicKey) == 0 {
		return nil, errors.New("no credential was provided by the authenticator")
	}
	var key struct {
		Alg int64 `cbor:"3,keyasint"`
	}
	if err := webauthncbor.Unmarshal(auth.AttData.CredentialPublicKey, &key); err != nil {
		return nil, err
	}
	supported := false
	for _, alg := range passkeyAlgorithms {
		supported = supported || alg == key.Alg
	}
	if !supported {
		return nil, errors.New("unexpected public key algorithm")
	}
	if att.Format == "none" {
		if len(att.AttStatement) != 0 {
			return nil, errors.New("none attestation had a statement")
		}
	} else if err := att.VerifyAttestation(clientDataHash, nil, protocol.AttestationPolicy{}, protocol.SignaturePolicy{}); err != nil {
		return nil, err
	}
	out := &registered{credentialID: auth.AttData.CredentialID, publicKey: auth.AttData.CredentialPublicKey, counter: int64(auth.Counter)}
	if out.deviceType, out.backedUp, err = backupState(auth.Flags); err != nil {
		return nil, err
	}
	if list, ok := c.Response["transports"]; ok && list != nil {
		b, err := json.Marshal(list)
		if err != nil {
			return nil, err
		}
		s := string(b)
		out.transports = &s
	}
	return out, nil
}

// FinishRegistration returns nil when the attestation does not verify.
func FinishRegistration(ctx context.Context, userID, name string, response CredentialResponse, challenge string, config WebauthnConfig) (*PasskeyInfo, error) {
	found, err := verifyRegistration(response, challenge, config)
	if err != nil {
		log.Printf("Passkey registration rejected: %s", errs.Describe(err))
		return nil, nil
	}
	credentialID := encode(found.credentialID)
	duplicate, err := db.First[string](ctx, "SELECT id FROM passkeys WHERE credential_id = ? LIMIT 1", credentialID)
	if err != nil || duplicate != nil {
		return nil, err
	}
	// The look-up above is only a shortcut: two registrations of one credential
	// can both pass it, so the unique index on credential_id decides.
	row, err := db.InsertRow[PasskeyInfo](ctx, "passkeys", db.Values{
		"user_id": userID, "name": name, "credential_id": credentialID, "public_key": encode(found.publicKey),
		"counter": found.counter, "transports": found.transports, "device_type": found.deviceType, "backed_up": found.backedUp,
	})
	if errs.IsUniqueViolation(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return row, LogEvent(ctx, "passkey_added", userID, "", Subject{ID: row.ID, Name: row.Name})
}

func verifyAssertion(c CredentialResponse, stored model.Passkey, challenge string, config WebauthnConfig) (counter int64, err error) {
	clientDataHash, err := checkClientData(c, "webauthn.get", challenge, config)
	if err != nil {
		return 0, err
	}
	raw, err := c.member("authenticatorData")
	if err != nil {
		return 0, err
	}
	signature, err := c.member("signature")
	if err != nil {
		return 0, err
	}
	if handle := c.Response["userHandle"]; handle != nil {
		if _, ok := handle.(string); !ok && handle != false {
			return 0, errors.New("userHandle is not a string")
		}
	}
	var auth protocol.AuthenticatorData
	if err := auth.Unmarshal(raw); err != nil {
		return 0, err
	}
	if err := checkAuthData(auth, config); err != nil {
		return 0, err
	}
	counter = int64(auth.Counter)
	if (counter > 0 || stored.Counter > 0) && counter <= stored.Counter {
		return 0, errors.New("response counter did not advance")
	}
	if _, _, err := backupState(auth.Flags); err != nil {
		return 0, err
	}
	encoded, err := decodeURL64(stored.PublicKey)
	if err != nil {
		return 0, err
	}
	key, err := webauthncose.ParsePublicKey(encoded)
	if err != nil {
		return 0, err
	}
	valid, err := webauthncose.VerifySignature(key, append(raw[:len(raw):len(raw)], clientDataHash...), signature)
	if err == nil && !valid {
		err = errors.New("invalid signature")
	}
	return counter, err
}

// FinishAuthentication returns the owning user's id when the assertion
// verifies, otherwise "". onlyUserID "" accepts any user's passkey.
func FinishAuthentication(ctx context.Context, response CredentialResponse, challenge string, config WebauthnConfig, onlyUserID string) (string, error) {
	stored, err := db.First[model.Passkey](ctx, "SELECT "+db.Cols[model.Passkey]("")+" FROM passkeys WHERE credential_id = ? LIMIT 1", response.ID)
	if err != nil || stored == nil || onlyUserID != "" && stored.UserID != onlyUserID {
		return "", err
	}
	counter, err := verifyAssertion(response, *stored, challenge, config)
	if err != nil {
		log.Printf("Passkey assertion rejected: %s", errs.Describe(err))
		return "", nil
	}
	// Compare-and-swap on the counter: a replayed or cloned assertion (counter
	// not above what is stored, as another request may just have stored it)
	// updates nothing. Authenticators that always report 0 are fine while the
	// stored counter is 0 as well.
	where, args := "id = ? AND counter < ?", []any{stored.ID, counter}
	if counter == 0 {
		where, args = "id = ? AND counter = 0", []any{stored.ID}
	}
	n, err := db.Update(ctx, "passkeys", db.Values{"counter": counter, "last_used_at": db.Now()}, where, args...)
	if err != nil {
		return "", err
	}
	if n == 0 {
		log.Print("Passkey assertion rejected: counter did not advance")
		return "", nil
	}
	return stored.UserID, nil
}
