package notifications

import (
	"context"
	"encoding/json"
	"log"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/crypto"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/safenet"
)

// GetSettings is the user's triggers, the defaults when none are stored.
func GetSettings(ctx context.Context, userID string) (TriggerSettings, error) {
	row, err := db.First[TriggerSettings](ctx,
		"SELECT "+db.Cols[TriggerSettings]("")+" FROM notification_settings WHERE user_id = ? LIMIT 1", userID)
	if err != nil || row == nil {
		return DefaultSettings, err
	}
	return *row, nil
}

// SettingsInput is the settings form. A newer switch that is left out keeps what is stored.
type SettingsInput struct {
	BillDueEnabled     bool   `json:"billDueEnabled"`
	BillDueDays        int64  `json:"billDueDays"`
	BillOverdueEnabled bool   `json:"billOverdueEnabled"`
	BudgetEnabled      bool   `json:"budgetEnabled"`
	BudgetPercent      int64  `json:"budgetPercent"`
	StaleImportEnabled bool   `json:"staleImportEnabled"`
	StaleImportDays    int64  `json:"staleImportDays"`
	LowBalanceEnabled  *bool  `json:"lowBalanceEnabled"`
	Pillar3aEnabled    *bool  `json:"pillar3aEnabled"`
	CancelByEnabled    *bool  `json:"cancelByEnabled"`
	CancelByDays       *int64 `json:"cancelByDays"`
}

func (s TriggerSettings) values() db.Values {
	return db.Values{
		"bill_due_enabled": s.BillDueEnabled, "bill_due_days": s.BillDueDays, "bill_overdue_enabled": s.BillOverdueEnabled,
		"budget_enabled": s.BudgetEnabled, "budget_percent": s.BudgetPercent,
		"stale_import_enabled": s.StaleImportEnabled, "stale_import_days": s.StaleImportDays,
		"low_balance_enabled": s.LowBalanceEnabled, "pillar3a_enabled": s.Pillar3aEnabled,
		"cancel_by_enabled": s.CancelByEnabled, "cancel_by_days": s.CancelByDays,
	}
}

func SaveSettings(ctx context.Context, userID string, in SettingsInput) error {
	return db.TxLock(ctx, "notification-settings:"+userID, func(ctx context.Context) error {
		previous, err := GetSettings(ctx, userID)
		if err != nil {
			return err
		}
		next := TriggerSettings{
			BillDueEnabled: in.BillDueEnabled, BillDueDays: in.BillDueDays, BillOverdueEnabled: in.BillOverdueEnabled,
			BudgetEnabled: in.BudgetEnabled, BudgetPercent: in.BudgetPercent,
			StaleImportEnabled: in.StaleImportEnabled, StaleImportDays: in.StaleImportDays,
			LowBalanceEnabled: previous.LowBalanceEnabled, Pillar3aEnabled: previous.Pillar3aEnabled,
			CancelByEnabled: previous.CancelByEnabled, CancelByDays: previous.CancelByDays,
		}
		if in.LowBalanceEnabled != nil {
			next.LowBalanceEnabled = *in.LowBalanceEnabled
		}
		if in.Pillar3aEnabled != nil {
			next.Pillar3aEnabled = *in.Pillar3aEnabled
		}
		if in.CancelByEnabled != nil {
			next.CancelByEnabled = *in.CancelByEnabled
		}
		if in.CancelByDays != nil {
			next.CancelByDays = *in.CancelByDays
		}
		n, err := db.Update(ctx, "notification_settings", next.values(), "user_id = ?", userID)
		if err != nil {
			return err
		}
		if n == 0 {
			v := next.values()
			v["user_id"] = userID
			if _, err := db.Insert(ctx, "notification_settings", v); err != nil {
				return err
			}
		}
		return audit.RecordUpdate(ctx,
			audit.Entry{UserID: userID, Action: "notification_setting.update", EntityID: userID, Summary: new("Notifications")},
			audit.Object(previous), audit.Object(next))
	})
}

// UserTriggers is a user with their settings.
type UserTriggers struct {
	UserID   string          `json:"userId"`
	Settings TriggerSettings `json:"settings"`
}

// UsersWithTriggers lists the users who have at least one trigger switched on.
func UsersWithTriggers(ctx context.Context) ([]UserTriggers, error) {
	type row struct {
		UserID string `db:"user_id"`
		TriggerSettings
	}
	rows, err := db.All[row](ctx, "SELECT "+db.Cols[row]("")+" FROM notification_settings ORDER BY created_at, user_id")
	if err != nil {
		return nil, err
	}
	out := []UserTriggers{}
	for _, r := range rows {
		if r.anyEnabled() {
			out = append(out, UserTriggers{r.UserID, r.TriggerSettings})
		}
	}
	// Who set up a channel and never saved the triggers has the default ones.
	others, err := db.All[string](ctx, `SELECT DISTINCT user_id FROM notification_channels
		WHERE user_id NOT IN (SELECT user_id FROM notification_settings) ORDER BY user_id`)
	for _, id := range others {
		out = append(out, UserTriggers{id, DefaultSettings})
	}
	return out, err
}

type channelRow struct {
	ID              string      `db:"id"`
	Kind            string      `db:"kind"`
	ConfigEncrypted string      `db:"config_encrypted"`
	Enabled         bool        `db:"enabled"`
	LastSuccessAt   *db.Instant `db:"last_success_at"`
	LastError       *string     `db:"last_error"`
	LastErrorAt     *db.Instant `db:"last_error_at"`
}

func channelRows(ctx context.Context, userID, where string, args ...any) ([]channelRow, error) {
	// One channel per kind, so this is a total order.
	return db.All[channelRow](ctx, "SELECT "+db.Cols[channelRow]("")+" FROM notification_channels WHERE user_id = ?"+where+" ORDER BY kind",
		append([]any{userID}, args...)...)
}

func channel(ctx context.Context, userID, kind string) (*channelRow, error) {
	rows, err := channelRows(ctx, userID, " AND kind = ?", kind)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

// ChannelConfig holds the settings of one channel; which fields are used
// depends on its kind. It is stored encrypted.
type ChannelConfig struct {
	ServerURL string `json:"serverUrl,omitempty"`
	Topic     string `json:"topic,omitempty"`
	URL       string `json:"url,omitempty"`
	To        string `json:"to,omitempty"`
	Token     string `json:"token,omitempty"`
	Secret    string `json:"secret,omitempty"`
}

// present is the object without its empty members: a field left out is not stored.
func present(members ...jsonx.Member) jsonx.Object {
	out := jsonx.Object{}
	for _, m := range members {
		if m.Value != "" {
			out = append(out, m)
		}
	}
	return out
}

func (c ChannelConfig) JSONObject() jsonx.Object {
	return present(jsonx.Member{Key: "serverUrl", Value: c.ServerURL}, jsonx.Member{Key: "topic", Value: c.Topic},
		jsonx.Member{Key: "url", Value: c.URL}, jsonx.Member{Key: "to", Value: c.To},
		jsonx.Member{Key: "token", Value: c.Token}, jsonx.Member{Key: "secret", Value: c.Secret})
}

// stored is the decrypted settings as they were written; an error for which
// crypto.IsUnreadable holds means they cannot be decrypted.
func stored(row *channelRow) (jsonx.Object, map[string]string, error) {
	plain, err := crypto.Decrypt(row.ConfigEncrypted)
	if err != nil {
		return nil, nil, err
	}
	var values map[string]string
	if err := json.Unmarshal([]byte(plain), &values); err != nil {
		return nil, nil, err
	}
	// The order the fields were written in, for showing them.
	object := jsonx.Object{}
	for _, k := range []string{"serverUrl", "topic", "url", "to"} {
		if v, ok := values[k]; ok {
			object = append(object, jsonx.Member{Key: k, Value: v})
		}
	}
	return object, values, nil
}

// GetChannelConfig is the decrypted settings of a channel; nil when it is not configured.
func GetChannelConfig(ctx context.Context, userID, kind string) (*ChannelConfig, error) {
	row, err := channel(ctx, userID, kind)
	if err != nil || row == nil {
		return nil, err
	}
	plain, err := crypto.Decrypt(row.ConfigEncrypted)
	if err != nil {
		return nil, err
	}
	var c ChannelConfig
	return &c, json.Unmarshal([]byte(plain), &c)
}

// MayUseEmail: email goes out through the instance's SMTP account to any
// address the sender picks, so only administrators may use it; users have no
// verified address of their own to restrict it to.
func MayUseEmail(ctx context.Context, userID string) (bool, error) {
	role, err := db.First[string](ctx, "SELECT role FROM users WHERE id = ? LIMIT 1", userID)
	return role != nil && *role == "admin", err
}

type SaveChannelOptions struct {
	// KeepSecret is the secret field ("token" or "secret") a blank form leaves
	// out. When the config lacks it, the stored value is kept.
	KeepSecret string `json:"keepSecret"`
	// DropSecret removes the stored secret instead (also allows a save when it cannot be read).
	DropSecret bool `json:"dropSecret"`
	// SecretSentTo is the field ("serverUrl" or "url") with the address the
	// secret is sent to. The stored secret is only kept while that address keeps
	// its origin (scheme, host, port); otherwise it must be re-entered.
	SecretSentTo string `json:"secretSentTo"`
}

// Why nothing was written.
const (
	// The address moved to another origin and no secret was given, so the stored one is not carried over.
	SecretOriginChanged = "secret_origin_changed"
	// The stored secret cannot be decrypted, and none was supplied nor dropping it allowed.
	SecretUnreadable = "secret_unreadable"
)

type SaveChannelResult struct {
	OK     bool   `json:"ok"`
	Reason string `json:"reason,omitempty"`
}

func (r SaveChannelResult) JSONObject() jsonx.Object {
	return append(jsonx.Object{{Key: "ok", Value: r.OK}}, present(jsonx.Member{Key: "reason", Value: r.Reason})...)
}

// sameOrigin: unparseable addresses never have the same origin.
func sameOrigin(a, b string) bool {
	x, err1 := safenet.ParseURL(a)
	y, err2 := safenet.ParseURL(b)
	return err1 == nil && err2 == nil && x.Origin() == y.Origin()
}

func (c ChannelConfig) fields() map[string]string {
	var out map[string]string
	b := jsonx.Marshal(c)
	if err := json.Unmarshal(b, &out); err != nil {
		log.Printf("channel settings could not be compared: %T", err)
	}
	return out
}

// SaveChannel stores the channel settings. Keeping the stored secret and the
// write happen in one transaction, so a concurrent save cannot be overwritten
// by a stale copy of its secret. The change log gets the channel's kind only,
// never an address, a topic or a secret.
func SaveChannel(ctx context.Context, userID, kind string, config ChannelConfig, options SaveChannelOptions) (SaveChannelResult, error) {
	return db.TxValue(ctx, "notification-channel:"+userID+":"+kind, func(ctx context.Context) (SaveChannelResult, error) {
		refused := func(reason string) (SaveChannelResult, error) { return SaveChannelResult{Reason: reason}, nil }
		next := config
		row, err := channel(ctx, userID, kind)
		if err != nil {
			return SaveChannelResult{}, err
		}
		var previous map[string]string
		unreadable := false
		if row != nil {
			_, previous, err = stored(row)
			if crypto.IsUnreadable(err) {
				unreadable = true
			} else if err != nil {
				return SaveChannelResult{}, err
			}
		}
		var field *string
		switch options.KeepSecret {
		case "token":
			field = &next.Token
		case "secret":
			field = &next.Secret
		}
		if field != nil && *field == "" {
			old := previous[options.KeepSecret]
			to := options.SecretSentTo
			if old != "" && to != "" && !sameOrigin(previous[to], next.fields()[to]) && !options.DropSecret {
				return refused(SecretOriginChanged)
			}
			// Explicitly removed: the stored secret is never copied.
			if !options.DropSecret {
				if old != "" {
					*field = old
				} else if unreadable {
					return refused(SecretUnreadable)
				}
			}
		}
		encrypted, err := crypto.Encrypt(jsonx.MarshalString(next))
		if err != nil {
			return SaveChannelResult{}, err
		}
		action, id := "notification_channel.create", ""
		if row == nil {
			id, err = db.Insert(ctx, "notification_channels", db.Values{"user_id": userID, "kind": kind, "config_encrypted": encrypted})
		} else {
			action, id = "notification_channel.update", row.ID
			_, err = db.Update(ctx, "notification_channels",
				db.Values{"config_encrypted": encrypted, "last_error": nil, "last_error_at": nil}, "id = ?", id)
		}
		if err != nil {
			return SaveChannelResult{}, err
		}
		// Compared as they would be stored, without the fields that are left out.
		if previous == nil || !audit.Equal(previous, next.fields()) {
			if _, err := audit.Record(ctx, audit.Entry{UserID: userID, Action: action, EntityID: id, Summary: new(channelLabels[kind])}); err != nil {
				return SaveChannelResult{}, err
			}
		}
		return SaveChannelResult{OK: true}, nil
	})
}

func SetChannelEnabled(ctx context.Context, userID, kind string, enabled bool) error {
	return db.TxLock(ctx, "notification-channel:"+userID+":"+kind, func(ctx context.Context) error {
		changed, err := db.UpdateRows[string](ctx, "notification_channels", db.Values{"enabled": enabled},
			"user_id = ? AND kind = ? AND enabled <> ?", userID, kind, enabled)
		if err != nil || len(changed) == 0 {
			return err
		}
		_, err = audit.Record(ctx, audit.Entry{
			UserID: userID, Action: "notification_channel.update", EntityID: changed[0], Summary: new(channelLabels[kind]),
			Before: audit.Snapshot{"sendsMessages": !enabled}, After: audit.Snapshot{"sendsMessages": enabled},
		})
		return err
	})
}

func DeleteChannel(ctx context.Context, userID, kind string) error {
	return db.TxLock(ctx, "notification-channel:"+userID+":"+kind, func(ctx context.Context) error {
		id, err := db.First[string](ctx, "DELETE FROM notification_channels WHERE user_id = ? AND kind = ? RETURNING id", userID, kind)
		if err != nil || id == nil {
			return err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "notification_channel.delete", EntityID: *id, Summary: new(channelLabels[kind])})
		return err
	})
}

// RecordChannelResult stores the outcome of a delivery; a nil reason is success.
func RecordChannelResult(ctx context.Context, userID, kind string, reason *string) error {
	set := db.Values{"last_success_at": clock.Now(), "last_error": nil, "last_error_at": nil}
	if reason != nil {
		set = db.Values{"last_error": *reason, "last_error_at": clock.Now()}
	}
	_, err := db.Update(ctx, "notification_channels", set, "user_id = ? AND kind = ?", userID, kind)
	return err
}

// ChannelView is everything the UI may see: no token, no secret.
type ChannelView struct {
	Kind    string `json:"kind"`
	Enabled bool   `json:"enabled"`
	// Fields are the settings that are not secret, by name.
	Fields    jsonx.Object `json:"fields"`
	HasSecret bool         `json:"hasSecret"`
	// NeedsReentry: the stored settings cannot be decrypted (KEPT_SECRET_KEY
	// changed): save them again or remove the channel.
	NeedsReentry  bool    `json:"needsReentry"`
	LastSuccessAt *int64  `json:"lastSuccessAt"`
	LastError     *string `json:"lastError"`
	LastErrorAt   *int64  `json:"lastErrorAt"`
}

func millis(t *db.Instant) *int64 {
	if t == nil {
		return nil
	}
	return new(t.Ms())
}

func ListChannels(ctx context.Context, userID string) ([]ChannelView, error) {
	rows, err := channelRows(ctx, userID, "")
	if err != nil {
		return nil, err
	}
	out := make([]ChannelView, 0, len(rows))
	for _, row := range rows {
		fields, values, err := stored(&row)
		unreadable := crypto.IsUnreadable(err)
		if unreadable {
			fields = jsonx.Object{}
		} else if err != nil {
			return nil, err
		}
		out = append(out, ChannelView{
			Kind: row.Kind, Enabled: row.Enabled, Fields: fields, HasSecret: values["token"] != "" || values["secret"] != "",
			NeedsReentry: unreadable, LastSuccessAt: millis(row.LastSuccessAt), LastError: row.LastError, LastErrorAt: millis(row.LastErrorAt),
		})
	}
	return out, nil
}

func ListEnabledChannelKinds(ctx context.Context, userID string) ([]string, error) {
	channels, err := ListChannels(ctx, userID)
	out := []string{}
	for _, c := range channels {
		if c.Enabled && !c.NeedsReentry {
			out = append(out, c.Kind)
		}
	}
	return out, err
}

// SentKeys are the keys of the events the user has been told about.
func SentKeys(ctx context.Context, userID string) (jsonx.Set, error) {
	keys, err := db.All[string](ctx, "SELECT event_key FROM notifications_sent WHERE user_id = ?", userID)
	return jsonx.NewSet(keys...), err
}

func MarkSent(ctx context.Context, userID string, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	rows := make([]db.Values, len(keys))
	for i, k := range keys {
		rows[i] = db.Values{"user_id": userID, "event_key": k}
	}
	return db.InsertAll(ctx, "notifications_sent", rows, "ON CONFLICT DO NOTHING")
}
