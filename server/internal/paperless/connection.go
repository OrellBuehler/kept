package paperless

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/crypto"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/safenet"
)

const MinPaperlessVersion = "2.16.0"

// ConnectionRow is a user's stored connection.
type ConnectionRow = model.PaperlessConnection

// BillSource is where Kept looks for bills: a tag or a saved view.
type BillSource struct {
	Kind  string `json:"kind"`
	ID    int64  `json:"id"`
	Label string `json:"label"`
}

// FieldMapping names the Paperless custom fields that take a bill's values.
type FieldMapping struct {
	Amount       *int64       `json:"amount"`
	DueDate      *int64       `json:"dueDate"`
	Reference    *int64       `json:"reference"`
	Status       *int64       `json:"status"`
	StatusValues statusValues `json:"statusValues"`
}

// statusValues maps a bill status to the value written for it, in status order.
type statusValues map[string]string

func (v statusValues) JSONObject() jsonx.Object {
	out := jsonx.Object{}
	for _, status := range billStatuses {
		if x, ok := v[status]; ok {
			out = append(out, jsonx.Member{Key: status, Value: x})
		}
	}
	return out
}

func billSource(row *ConnectionRow) (*BillSource, error) {
	var out *BillSource
	if row.BillSource == nil {
		return nil, nil
	}
	err := row.BillSource.Into(&out)
	return out, err
}

func fieldMapping(row *ConnectionRow) (*FieldMapping, error) {
	var out *FieldMapping
	if row.FieldMapping == nil {
		return nil, nil
	}
	err := row.FieldMapping.Into(&out)
	return out, err
}

// InstanceKey is stable per Paperless server, so reconnecting never duplicates bills.
func InstanceKey(baseURL string) string { return crypto.SHA256(baseURL)[:12] }

func ExternalRef(baseURL string, paperlessID int64) string {
	return InstanceKey(baseURL) + ":" + strconv.FormatInt(paperlessID, 10)
}

// rowInstanceKey is the key of the connection's server: stored, or (older rows)
// derived from the address.
func rowInstanceKey(row *ConnectionRow) string {
	if row.InstanceKey != nil {
		return *row.InstanceKey
	}
	return InstanceKey(row.BaseURL)
}

func rowExternalRef(row *ConnectionRow, paperlessID int64) string {
	return rowInstanceKey(row) + ":" + strconv.FormatInt(paperlessID, 10)
}

func isDismissed(ctx context.Context, userID, ref string) (bool, error) {
	found, err := db.First[string](ctx, "SELECT id FROM paperless_dismissed WHERE user_id = ? AND external_ref = ? LIMIT 1", userID, ref)
	return found != nil, err
}

func connectionLock(userID string) string { return "paperless-connection:" + userID }

// auditFields is what the change log keeps of a connection: never its token,
// address or webhook secret.
func auditFields(row *ConnectionRow) audit.Snapshot {
	return audit.Snapshot{
		"syncEnabled": row.Enabled, "allowInsecureTls": row.AllowInsecureTls,
		"billSource": row.BillSource, "fieldMapping": row.FieldMapping,
	}
}

func auditEntry(row *ConnectionRow, action string) audit.Entry {
	return audit.Entry{UserID: row.UserID, Action: action, EntityID: row.ID, Summary: new("Paperless-ngx")}
}

// rememberInstance keeps which key the user's server had at baseURL, so a later
// reconnect reuses it.
func rememberInstance(ctx context.Context, userID, baseURL, key string) error {
	_, err := db.InsertOn(ctx, "paperless_instances",
		db.Values{"user_id": userID, "base_url": baseURL, "instance_key": key, "created_at": db.Now(), "updated_at": db.Now()},
		"ON CONFLICT (user_id, base_url) DO UPDATE SET instance_key = excluded.instance_key, updated_at = excluded.updated_at")
	return err
}

func rememberedKey(ctx context.Context, userID, baseURL string) (*string, error) {
	return db.First[string](ctx, "SELECT instance_key FROM paperless_instances WHERE user_id = ? AND base_url = ? LIMIT 1", userID, baseURL)
}

// rememberDismissed runs before link rows go away: it keeps the documents whose
// bill the user deleted from coming back.
func rememberDismissed(ctx context.Context, row *ConnectionRow) error {
	ids, err := db.All[int64](ctx, "SELECT paperless_id FROM paperless_documents WHERE user_id = ? AND connection_id = ? AND status = 'imported' AND bill_id IS NULL ORDER BY paperless_id", row.UserID, row.ID)
	if err != nil || len(ids) == 0 {
		return err
	}
	rows := make([]db.Values, len(ids))
	for i, id := range ids {
		rows[i] = db.Values{"user_id": row.UserID, "external_ref": rowExternalRef(row, id)}
	}
	return db.InsertAll(ctx, "paperless_dismissed", rows, "ON CONFLICT DO NOTHING")
}

// ConnectionView is everything the UI may see: no token, no secret hash.
type ConnectionView struct {
	ID               string  `json:"id"`
	BaseURL          string  `json:"baseUrl"`
	APIVersion       *int64  `json:"apiVersion"`
	ServerVersion    *string `json:"serverVersion"`
	BillSource       db.JSON `json:"billSource"`
	FieldMapping     db.JSON `json:"fieldMapping"`
	AllowInsecureTLS bool    `json:"allowInsecureTls"`
	Enabled          bool    `json:"enabled"`
	LastSyncAt       *int64  `json:"lastSyncAt"`
	LastError        *string `json:"lastError"`
	WebhookToken     string  `json:"webhookToken,omitempty"`
	// The stored token cannot be decrypted (KEPT_SECRET_KEY changed): it must be entered again.
	TokenUnreadable bool  `json:"tokenUnreadable"`
	CreatedAt       int64 `json:"createdAt"`
}

func isTokenUnreadable(row *ConnectionRow) (bool, error) {
	_, err := crypto.Decrypt(row.TokenEncrypted)
	if crypto.IsUnreadable(err) {
		return true, nil
	}
	return false, err
}

func toView(row *ConnectionRow) (*ConnectionView, error) {
	unreadable, err := isTokenUnreadable(row)
	if err != nil {
		return nil, err
	}
	v := &ConnectionView{
		ID: row.ID, BaseURL: row.BaseURL, APIVersion: row.ApiVersion, ServerVersion: row.ServerVersion,
		BillSource: row.BillSource, FieldMapping: row.FieldMapping, AllowInsecureTLS: row.AllowInsecureTls,
		Enabled: row.Enabled, LastError: row.LastError, WebhookToken: row.WebhookToken,
		TokenUnreadable: unreadable, CreatedAt: row.CreatedAt.Ms(),
	}
	if row.LastSyncAt != nil {
		v.LastSyncAt = new(row.LastSyncAt.Ms())
	}
	return v, nil
}

func HashSecret(secret string) string { return crypto.SHA256(secret) }

// SecretMatches checks a presented webhook secret against the stored hash in
// constant time.
func SecretMatches(row *ConnectionRow, presented string) bool {
	a := sha256.Sum256([]byte(presented))
	b, err := hex.DecodeString(row.WebhookSecretHash)
	return err == nil && subtle.ConstantTimeCompare(a[:], b) == 1
}

func newInstanceKey() string { return hex.EncodeToString(crypto.RandomBytes(6)) }
func newWebhookToken() string {
	return base64.RawURLEncoding.EncodeToString(crypto.RandomBytes(24))
}
func newWebhookSecret() string { return crypto.Token(32) }

var connectionColumns = db.Cols[ConnectionRow]("")

func queryConnection(ctx context.Context, where string, arg any) (*ConnectionRow, error) {
	return db.First[ConnectionRow](ctx, "SELECT "+connectionColumns+" FROM paperless_connections WHERE "+where+" LIMIT 1", arg)
}

// GetConnectionRow is the user's connection, or nil.
func GetConnectionRow(ctx context.Context, userID string) (*ConnectionRow, error) {
	return queryConnection(ctx, "user_id = ?", userID)
}

func GetConnection(ctx context.Context, userID string) (*ConnectionView, error) {
	row, err := GetConnectionRow(ctx, userID)
	if err != nil || row == nil {
		return nil, err
	}
	return toView(row)
}

func HasPaperlessConnection(ctx context.Context, userID string) (bool, error) {
	row, err := GetConnectionRow(ctx, userID)
	return row != nil, err
}

func requireConnectionRow(ctx context.Context, userID string) (*ConnectionRow, error) {
	row, err := GetConnectionRow(ctx, userID)
	if err == nil && row == nil {
		return nil, errs.NotFound("Paperless connection")
	}
	return row, err
}

// GetConnectionByWebhookToken is the connection a webhook URL token belongs to
// (public endpoint; no user context yet).
func GetConnectionByWebhookToken(ctx context.Context, token string) (*ConnectionRow, error) {
	return queryConnection(ctx, "webhook_token = ?", token)
}

func listEnabledConnections(ctx context.Context) ([]ConnectionRow, error) {
	return db.All[ConnectionRow](ctx, "SELECT "+connectionColumns+" FROM paperless_connections WHERE enabled = ? ORDER BY created_at, id", true)
}

var tokenPattern = regexp.MustCompile(`^[\x21-\x7e]+$`)

// SaveConnectionInput is what saving a connection takes.
type SaveConnectionInput struct {
	BaseURL string `json:"baseUrl"`
	// Token is required for a new connection; blank keeps the stored one.
	Token            *string `json:"token"`
	AllowInsecureTLS bool    `json:"allowInsecureTls"`
	// DifferentInstance: the address now points at a different (or reinstalled)
	// server, so the links to the old server's documents are forgotten. Without
	// it an address change keeps them.
	DifferentInstance bool `json:"differentInstance"`
	// AllowPrivateNetwork: private hosts are accepted only when this is true.
	AllowPrivateNetwork bool `json:"allowPrivateNetwork"`
}

func (in SaveConnectionInput) token() string {
	if in.Token == nil {
		return ""
	}
	return js.Trim(*in.Token)
}

func originOf(address string) string {
	u, err := safenet.ParseURL(address)
	if err != nil {
		return address
	}
	return u.Origin()
}

// The stored token must not follow an address to another host: it has to be typed in again.
func tokenReentryRequired(existing *ConnectionRow, baseURL, token string) bool {
	return token == "" && originOf(existing.BaseURL) != originOf(baseURL)
}

func tokenReentryError() error {
	return errs.ForField(errs.Invalid, "The address points to a different host. Enter the access token again; the saved one is not sent there.", "token")
}

type SaveConnectionResult struct {
	Connection *ConnectionView `json:"connection"`
	// WebhookSecret is only present when the connection was just created.
	WebhookSecret *string `json:"webhookSecret"`
}

// SaveConnection creates the user's connection or updates it (one per user).
func SaveConnection(ctx context.Context, userID string, in SaveConnectionInput) (*SaveConnectionResult, error) {
	baseURL, err := NormalizeBaseURL(in.BaseURL)
	if err != nil {
		return nil, errs.ForField(errs.Invalid, err.Error(), "baseUrl")
	}
	if !in.AllowPrivateNetwork {
		private, err := safenet.IsPrivateLiteralHost(baseURL)
		if err != nil {
			return nil, err
		}
		if private {
			return nil, errs.ForField(errs.Invalid, newError("blocked_address").Message, "baseUrl")
		}
	}
	token := in.token()
	if token != "" {
		if js.Len(token) > 512 {
			return nil, errs.ForField(errs.Invalid, "The token is too long.", "token")
		}
		if !tokenPattern.MatchString(token) {
			return nil, errs.ForField(errs.Invalid, "The token contains invalid characters.", "token")
		}
	}
	// The lock makes a concurrent first save an update instead of a conflict.
	out, err := db.TxValue(ctx, connectionLock(userID), func(ctx context.Context) (*SaveConnectionResult, error) {
		return saveConnectionInTx(ctx, userID, in, baseURL, token)
	})
	if errs.IsUniqueViolation(err) {
		err = errs.New(errs.Conflict, "The Paperless connection was changed at the same time. Reload and try again.")
	}
	return out, err
}

func saveConnectionInTx(ctx context.Context, userID string, in SaveConnectionInput, baseURL, token string) (*SaveConnectionResult, error) {
	existing, err := GetConnectionRow(ctx, userID)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return createConnection(ctx, userID, in, baseURL, token)
	}
	unreadable, err := isTokenUnreadable(existing)
	if err != nil {
		return nil, err
	}
	if token == "" && unreadable {
		return nil, errs.ForField(errs.Invalid, newError("token_unreadable").Message, "token")
	}
	if tokenReentryRequired(existing, baseURL, token) {
		return nil, tokenReentryError()
	}
	moved := existing.BaseURL != baseURL
	reset := in.DifferentInstance
	newToken := false
	if token != "" {
		newToken = unreadable
		if !unreadable {
			stored, err := crypto.Decrypt(existing.TokenEncrypted)
			if err != nil {
				return nil, err
			}
			newToken = stored != token
		}
	}
	key := rowInstanceKey(existing)
	if reset {
		key = newInstanceKey()
	}
	if moved {
		if err := rememberInstance(ctx, userID, existing.BaseURL, rowInstanceKey(existing)); err != nil {
			return nil, err
		}
		// Back at an address the user had before: its documents keep the key their
		// bills were saved under. A "different server" reset always starts over.
		if !reset {
			before, err := rememberedKey(ctx, userID, baseURL)
			if err != nil {
				return nil, err
			}
			if before != nil {
				key = *before
			}
		}
	}
	switch {
	case reset:
		// Another server has other document ids: old links and watermark are meaningless.
		if err := rememberDismissed(ctx, existing); err != nil {
			return nil, err
		}
		if _, err := db.Delete(ctx, "paperless_documents", "user_id = ? AND connection_id = ?", userID, existing.ID); err != nil {
			return nil, err
		}
	case moved:
		// Same server under a new address: bills keep their links, only their stored urls follow.
		_, err := db.Exec(ctx, "UPDATE bills SET external_url = CAST(? AS text) || substr(external_url, length(CAST(? AS text)) + 1), updated_at = ?"+
			" WHERE user_id = ? AND external_source = 'paperless' AND substr(external_url, 1, length(CAST(? AS text)) + 1) = CAST(? AS text)",
			baseURL, existing.BaseURL, db.Now(), userID, existing.BaseURL, existing.BaseURL+"/")
		if err != nil {
			return nil, err
		}
	}
	set := db.Values{"base_url": baseURL, "instance_key": key, "allow_insecure_tls": in.AllowInsecureTLS}
	if token != "" {
		sealed, err := crypto.Encrypt(token)
		if err != nil {
			return nil, err
		}
		set["token_encrypted"] = sealed
	}
	if moved || reset {
		set["api_version"], set["server_version"], set["last_sync_at"] = nil, nil, nil
	}
	if reset {
		set["last_sync_modified"] = nil
	}
	if moved || reset || token != "" {
		set["last_error"] = nil
	}
	rows, err := db.UpdateRows[ConnectionRow](ctx, "paperless_connections", set, "user_id = ? AND id = ?", userID, existing.ID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errs.ChangedMeanwhile()
	}
	row := &rows[0]
	before, after := auditFields(existing), auditFields(row)
	before["addressChanged"], before["tokenChanged"], before["documentsReset"] = false, false, false
	after["addressChanged"], after["tokenChanged"], after["documentsReset"] = moved, newToken, reset
	if err := audit.RecordUpdate(ctx, auditEntry(row, "integration.update"), before, after); err != nil {
		return nil, err
	}
	view, err := toView(row)
	return &SaveConnectionResult{Connection: view}, err
}

func createConnection(ctx context.Context, userID string, in SaveConnectionInput, baseURL, token string) (*SaveConnectionResult, error) {
	if token == "" {
		return nil, errs.ForField(errs.Invalid, "Enter the access token.", "token")
	}
	secret := newWebhookSecret()
	sealed, err := crypto.Encrypt(token)
	if err != nil {
		return nil, err
	}
	key := InstanceKey(baseURL)
	before, err := rememberedKey(ctx, userID, baseURL)
	if err != nil {
		return nil, err
	}
	if before != nil {
		key = *before
	}
	row, err := db.InsertRow[ConnectionRow](ctx, "paperless_connections", db.Values{
		"user_id": userID, "base_url": baseURL, "token_encrypted": sealed, "instance_key": key,
		"allow_insecure_tls": in.AllowInsecureTLS, "webhook_secret_hash": HashSecret(secret), "webhook_token": newWebhookToken(),
	})
	if err != nil {
		return nil, err
	}
	entry := auditEntry(row, "integration.create")
	entry.After = auditFields(row)
	if _, err := audit.Record(ctx, entry); err != nil {
		return nil, err
	}
	view, err := toView(row)
	return &SaveConnectionResult{Connection: view, WebhookSecret: &secret}, err
}

// RotateWebhookSecret replaces the webhook secret; the old one stops working at once.
func RotateWebhookSecret(ctx context.Context, userID string) (string, error) {
	secret := newWebhookSecret()
	err := db.TxLock(ctx, connectionLock(userID), func(ctx context.Context) error {
		rows, err := db.UpdateRows[ConnectionRow](ctx, "paperless_connections", db.Values{"webhook_secret_hash": HashSecret(secret)}, "user_id = ?", userID)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return errs.NotFound("Paperless connection")
		}
		return audit.RecordUpdate(ctx, auditEntry(&rows[0], "integration.update"),
			audit.Snapshot{"webhookSecretRotated": false}, audit.Snapshot{"webhookSecretRotated": true})
	})
	if err != nil {
		return "", err
	}
	return secret, nil
}

// DeleteConnection removes the connection and its link rows. Bills and their
// stored documents stay.
func DeleteConnection(ctx context.Context, userID string) error {
	return db.TxLock(ctx, connectionLock(userID), func(ctx context.Context) error {
		row, err := requireConnectionRow(ctx, userID)
		if err != nil {
			return err
		}
		if err := rememberDismissed(ctx, row); err != nil {
			return err
		}
		if err := rememberInstance(ctx, userID, row.BaseURL, rowInstanceKey(row)); err != nil {
			return err
		}
		if _, err := db.Delete(ctx, "paperless_connections", "user_id = ? AND id = ?", userID, row.ID); err != nil {
			return err
		}
		entry := auditEntry(row, "integration.delete")
		entry.Before = auditFields(row)
		_, err = audit.Record(ctx, entry)
		return err
	})
}

// updateConnectionInTx changes the user's one connection; the caller holds the lock.
func updateConnectionInTx(ctx context.Context, userID string, set db.Values) (*ConnectionView, error) {
	before, err := requireConnectionRow(ctx, userID)
	if err != nil {
		return nil, err
	}
	rows, err := db.UpdateRows[ConnectionRow](ctx, "paperless_connections", set, "user_id = ?", userID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errs.ChangedMeanwhile()
	}
	if err := audit.RecordUpdate(ctx, auditEntry(&rows[0], "integration.update"), auditFields(before), auditFields(&rows[0])); err != nil {
		return nil, err
	}
	return toView(&rows[0])
}

func updateConnection(ctx context.Context, userID string, set db.Values) (*ConnectionView, error) {
	return db.TxValue(ctx, connectionLock(userID), func(ctx context.Context) (*ConnectionView, error) {
		return updateConnectionInTx(ctx, userID, set)
	})
}

func SetEnabled(ctx context.Context, userID string, enabled bool) (*ConnectionView, error) {
	return updateConnection(ctx, userID, db.Values{"enabled": enabled})
}

func SetFieldMapping(ctx context.Context, userID string, mapping FieldMapping) (*ConnectionView, error) {
	return updateConnection(ctx, userID, db.Values{"field_mapping": db.JSON(jsonx.Marshal(mapping))})
}

func SetBillSourceRow(ctx context.Context, userID string, source BillSource) (*ConnectionView, error) {
	return db.TxValue(ctx, connectionLock(userID), func(ctx context.Context) (*ConnectionView, error) {
		// A different source means a different document set: start over.
		view, err := updateConnectionInTx(ctx, userID, db.Values{"bill_source": db.JSON(jsonx.Marshal(source)), "last_sync_modified": nil})
		if err != nil {
			return nil, err
		}
		// Documents linked under the old source fall out of the new one without
		// having stopped being bills: the reconciliation leaves them alone until it
		// sees them in the new source.
		_, err = db.Update(ctx, "paperless_documents", db.Values{"source_unverified": true}, "user_id = ?", userID)
		return view, err
	})
}

func recordConnectionState(ctx context.Context, row *ConnectionRow, patch db.Values) error {
	_, err := db.Update(ctx, "paperless_connections", patch, "user_id = ? AND id = ?", row.UserID, row.ID)
	return err
}

func clientForRow(ctx context.Context, row *ConnectionRow, timeout time.Duration) (*Client, error) {
	token, err := crypto.Decrypt(row.TokenEncrypted)
	if crypto.IsUnreadable(err) {
		return nil, newError("token_unreadable")
	}
	if err != nil {
		return nil, err
	}
	private, err := safenet.PrivateNetworkAllowedForUser(ctx, row.UserID)
	if err != nil {
		return nil, err
	}
	return NewClient(ClientOptions{
		BaseURL: row.BaseURL, Token: token, AllowInsecureTLS: row.AllowInsecureTls,
		APIVersion: row.ApiVersion, PublicOnly: !private, Timeout: timeout,
	})
}

// rememberServerInfo stores what a call learned about the server.
func rememberServerInfo(ctx context.Context, row *ConnectionRow, c *Client) error {
	version := c.ServerVersion
	if version == nil {
		version = row.ServerVersion
	}
	sameAPI := row.ApiVersion != nil && *row.ApiVersion == c.APIVersion
	sameVersion := version == nil && row.ServerVersion == nil || version != nil && row.ServerVersion != nil && *version == *row.ServerVersion
	if sameAPI && sameVersion {
		return nil
	}
	return recordConnectionState(ctx, row, db.Values{"api_version": c.APIVersion, "server_version": version})
}

func getClient(ctx context.Context, userID string, timeout time.Duration) (*ConnectionRow, *Client, error) {
	row, err := requireConnectionRow(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	c, err := clientForRow(ctx, row, timeout)
	return row, c, err
}

var leadingDigits = regexp.MustCompile(`^\s*[+-]?\d+`)

func parseVersion(v string) [3]int {
	var out [3]int
	for i, p := range strings.FieldsFunc(v+" ", func(r rune) bool { return r == '.' || r == '+' || r == '-' }) {
		if i == 3 {
			break
		}
		out[i], _ = strconv.Atoi(strings.TrimSpace(leadingDigits.FindString(p)))
	}
	return out
}

func IsOlderThan(version, minimum string) bool {
	a, b := parseVersion(version), parseVersion(minimum)
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// A reachable server answers at once; do not make the user wait the full request timeout.
const testTimeout = 5 * time.Second

type TestResult struct {
	ServerVersion *string  `json:"serverVersion"`
	APIVersion    int64    `json:"apiVersion"`
	MaxAPIVersion *int64   `json:"maxApiVersion"`
	Warnings      []string `json:"warnings"`
}

func readID(s *shape, v value) int64 {
	get := s.object(v)
	if s.bad {
		return 0
	}
	return s.int(get("id"))
}

// TestConnection calls the server once, records its version and reports what is
// worth knowing.
func TestConnection(ctx context.Context, userID string) (*TestResult, error) {
	row, c, err := getClient(ctx, userID, testTimeout)
	if err != nil {
		return nil, err
	}
	_, err = fetch(ctx, c, "documents", request{query: Query{{"page_size", "1"}, {"fields", "id"}}},
		func(s *shape, v value) listPage[int64] { return readPage(s, v, readID) })
	if err != nil {
		if stored := recordConnectionState(ctx, row, db.Values{"last_error": errorCode(err)}); stored != nil {
			return nil, stored
		}
		return nil, err
	}
	if err := rememberServerInfo(ctx, row, c); err != nil {
		return nil, err
	}
	if err := recordConnectionState(ctx, row, db.Values{"last_error": nil}); err != nil {
		return nil, err
	}
	out := &TestResult{ServerVersion: c.ServerVersion, APIVersion: c.APIVersion, MaxAPIVersion: c.MaxAPIVersion, Warnings: []string{}}
	switch {
	case c.ServerVersion == nil:
		out.Warnings = append(out.Warnings, "The server did not report its version. Kept needs Paperless-ngx 2.16 or newer.")
	case IsOlderThan(*c.ServerVersion, MinPaperlessVersion):
		out.Warnings = append(out.Warnings, "Paperless-ngx "+*c.ServerVersion+" is older than "+MinPaperlessVersion+". Some features may not work.")
	}
	return out, nil
}

type TagOption struct {
	ID            int64    `json:"id"`
	Name          string   `json:"name"`
	DocumentCount *float64 `json:"documentCount"`
}

func readTag(s *shape, v value) TagOption {
	get := s.object(v)
	out := TagOption{}
	if s.bad {
		return out
	}
	out.ID = s.int(get("id"))
	out.Name = s.string(get("name"))
	if count := get("document_count"); count.v != nil {
		out.DocumentCount = new(s.number(count))
	}
	return out
}

// listed runs one lookup against the user's server and remembers what it said about itself.
func listed[T any](ctx context.Context, userID, path string, q Query, item func(*shape, value) T) ([]T, error) {
	row, c, err := getClient(ctx, userID, 0)
	if err != nil {
		return nil, err
	}
	out, err := collect(ctx, c, path, q, item)
	if err != nil {
		return nil, err
	}
	return out, rememberServerInfo(ctx, row, c)
}

func ListTags(ctx context.Context, userID string) ([]TagOption, error) {
	return listed(ctx, userID, "tags", Query{{"ordering", "name"}, {"page_size", "100"}}, readTag)
}

type SavedViewOption struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Supported is false when a filter rule of the view cannot be applied.
	Supported bool    `json:"supported"`
	Problem   *string `json:"problem"`
}

func ListSavedViews(ctx context.Context, userID string) ([]SavedViewOption, error) {
	views, err := listed(ctx, userID, "saved_views", Query{{"page_size", "100"}}, readSavedView)
	if err != nil {
		return nil, err
	}
	out := make([]SavedViewOption, len(views))
	for i, v := range views {
		t := TranslateFilterRules(v.rules)
		out[i] = SavedViewOption{ID: v.id, Name: v.name, Supported: t.OK}
		if !t.OK {
			out[i].Problem = t.Message
		}
	}
	return out, nil
}

type CustomFieldOption struct {
	ID       int64          `json:"id"`
	Name     string         `json:"name"`
	DataType string         `json:"dataType"`
	Options  []SelectOption `json:"options"`
}

type SelectOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

func readCustomField(s *shape, v value) CustomFieldOption {
	get := s.object(v)
	out := CustomFieldOption{Options: []SelectOption{}}
	if s.bad {
		return out
	}
	out.ID = s.int(get("id"))
	out.Name = s.string(get("name"))
	out.DataType = s.string(get("data_type"))
	extra := get("extra_data")
	if extra.v == nil {
		return out
	}
	member := s.object(extra)
	if s.bad {
		return out
	}
	list := member("select_options")
	if list.v == nil {
		return out
	}
	// Options of an unexpected shape are left out rather than failing the list.
	own := &shape{}
	options := []SelectOption{}
	for _, o := range own.list(list) {
		field := own.object(o)
		if own.bad {
			break
		}
		options = append(options, SelectOption{ID: own.string(field("id")), Label: own.string(field("label"))})
	}
	if !own.bad {
		out.Options = options
	}
	return out
}

// ListCustomFields: a 403 surfaces as "forbidden"; the UI then offers manual field ids.
func ListCustomFields(ctx context.Context, userID string) ([]CustomFieldOption, error) {
	return listed(ctx, userID, "custom_fields", Query{{"page_size", "100"}}, readCustomField)
}

// ResolvedSource is a tag or saved view looked up by id.
type ResolvedSource struct {
	Label       string       `json:"label"`
	Translation *Translation `json:"translation"`
}

func ResolveSource(ctx context.Context, userID, kind string, id int64) (*ResolvedSource, error) {
	row, c, err := getClient(ctx, userID, 0)
	if err != nil {
		return nil, err
	}
	out := &ResolvedSource{}
	if kind == "tag" {
		tag, err := fetch(ctx, c, "tags/"+strconv.FormatInt(id, 10), request{}, readTag)
		if err != nil {
			return nil, err
		}
		out.Label = tag.Name
	} else {
		view, err := fetch(ctx, c, "saved_views/"+strconv.FormatInt(id, 10), request{}, readSavedView)
		if err != nil {
			return nil, err
		}
		out.Label, out.Translation = view.name, new(TranslateFilterRules(view.rules))
	}
	return out, rememberServerInfo(ctx, row, c)
}
