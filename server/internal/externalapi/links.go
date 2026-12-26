package externalapi

import (
	"context"
	"regexp"
	"strconv"
	"unicode"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/oauth"
	"github.com/OrellBuehler/kept/server/internal/visibility"
)

const (
	// MaxLinksPerEntity is what one bill or transaction may carry.
	MaxLinksPerEntity = 20
	maxURL            = 2048
	maxLabel          = 200
	maxSource         = 64
)

// Link is a link a companion app attached to a bill or a transaction.
type Link struct {
	ID         string `json:"id"`
	EntityType string `json:"entityType"`
	EntityID   string `json:"entityId"`
	// Source is the app that created the link.
	Source    string `json:"source"`
	Label     string `json:"label"`
	URL       string `json:"url"`
	CreatedAt string `json:"createdAt"`
}

type LinkInput struct {
	Source string `json:"source"`
	Label  string `json:"label"`
	URL    string `json:"url"`
}

// hasControlOrSpace finds control and invisible format characters (zero width,
// bidi overrides), which can disguise text, and with spaces the space too.
func hasControlOrSpace(value string, spaces bool) bool {
	for _, c := range value {
		if c < 0x20 || c >= 0x7f && c <= 0x9f || spaces && c == 0x20 || unicode.Is(unicode.Cf, c) {
			return true
		}
	}
	return false
}

// Only the plain "scheme://host" spelling: "https:///x" and "https:\\host" would be silently repaired.
var plainWebURL = regexp.MustCompile(`(?i)^https?://[^/\\?#@]`)

// normalizeLinkURL is an absolute http(s) URL without credentials, as a browser would read it.
func normalizeLinkURL(raw string) (string, bool) {
	text := js.Trim(raw)
	// Tabs and newlines would be dropped silently, which would make two spellings one link.
	if text == "" || hasControlOrSpace(text, true) || !plainWebURL.MatchString(text) {
		return "", false
	}
	return oauth.HTTPURL(text)
}

func linkText(p *form.Parser, name string, maximum int, what string) string {
	return p.Str(name).Trim().Min(1, what+" is required.").
		Refine(func(v string) bool { return !hasControlOrSpace(v, false) }, what+" has control characters.").Then().
		Max(maximum, what+" must be at most "+strconv.Itoa(maximum)+" characters.").Get()
}

func parseLink(p *form.Parser) LinkInput {
	in := LinkInput{
		Source: linkText(p, "source", maxSource, "Source"),
		Label:  linkText(p, "label", maxLabel, "Label"),
	}
	raw := p.Str("url").Max(maxURL, "URL must be at most "+strconv.Itoa(maxURL)+" characters.").Then()
	if value := raw.Ptr(); value != nil && js.Len(*value) <= maxURL {
		normalised, ok := normalizeLinkURL(*value)
		switch {
		case !ok:
			p.Fail("url", "Use an absolute http or https URL without credentials.")
		case js.Len(normalised) > maxURL:
			p.Fail("url", "URL is too long.")
		default:
			in.URL = normalised
		}
	}
	return in
}

func linkOf(r model.ExternalLink) Link {
	return Link{r.ID, r.EntityType, r.EntityID, r.Source, r.Label, r.URL, r.CreatedAt.ISO()}
}

// entityVisible: the user owns the entity and, for a transaction, a restricted token may see it.
func entityVisible(ctx context.Context, userID, entityType, entityID string, v *visibility.Visibility) (bool, error) {
	if entityType == "bill" {
		id, err := db.First[string](ctx, "SELECT id FROM bills WHERE user_id = ? AND id = ? LIMIT 1", userID, entityID)
		return id != nil, err
	}
	cond, extra := v.Transactions("t")
	id, err := db.First[string](ctx, "SELECT t.id FROM transactions t WHERE t.user_id = ? AND t.id = ?"+cond+" LIMIT 1", append([]any{userID, entityID}, extra...)...)
	return id != nil, err
}

// AssertLinkable fails with "not found" for an entity the user does not own or the token may not see.
func AssertLinkable(ctx context.Context, userID, entityType, entityID string, v *visibility.Visibility) error {
	ok, err := entityVisible(ctx, userID, entityType, entityID, v)
	if err != nil || ok {
		return err
	}
	if entityType == "bill" {
		return notFound("Bill")
	}
	return notFound("Transaction")
}

var linkColumns = db.Cols[model.ExternalLink]("")

func ListLinks(ctx context.Context, userID, entityType, entityID string) ([]Link, error) {
	rows, err := db.All[model.ExternalLink](ctx, "SELECT "+linkColumns+" FROM external_links WHERE user_id = ? AND entity_type = ? AND entity_id = ? ORDER BY created_at, id", userID, entityType, entityID)
	out := []Link{}
	for _, r := range rows {
		out = append(out, linkOf(r))
	}
	return out, err
}

// LinksByEntity is the links of several entities at once (for the detail screens), by entity id.
func LinksByEntity(ctx context.Context, userID, entityType string, entityIDs []string) (jsonx.Map[[]Link], error) {
	var out jsonx.Map[[]Link]
	if len(entityIDs) == 0 {
		return out, nil
	}
	rows, err := db.All[model.ExternalLink](ctx, "SELECT "+linkColumns+" FROM external_links WHERE user_id = ? AND entity_type = ? AND entity_id IN (?) ORDER BY created_at, id", userID, entityType, entityIDs)
	for _, r := range rows {
		list, _ := out.Get(r.EntityID)
		out.Set(r.EntityID, append(list, linkOf(r)))
	}
	return out, err
}

type CreatedLink struct {
	Link    Link `json:"link"`
	Created bool `json:"created"`
}

// CreateLink adds a link, or refreshes the label of the identical one (same
// entity, source and URL): posting twice is safe.
func CreateLink(ctx context.Context, userID, entityType, entityID string, in LinkInput) (CreatedLink, error) {
	var out CreatedLink
	err := db.TxLock(ctx, locks.ExternalLinks(userID), func(ctx context.Context) error {
		const same = "user_id = ? AND entity_type = ? AND entity_id = ?"
		existing, err := db.First[model.ExternalLink](ctx, "SELECT "+linkColumns+" FROM external_links WHERE "+same+" AND source = ? AND url = ? LIMIT 1",
			userID, entityType, entityID, in.Source, in.URL)
		if err != nil {
			return err
		}
		if existing != nil {
			if _, err := db.Update(ctx, "external_links", db.Values{"label": in.Label}, "id = ?", existing.ID); err != nil {
				return err
			}
			row := *existing
			row.Label = in.Label
			out = CreatedLink{linkOf(row), false}
			return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "external_link.update", EntityID: existing.ID, Summary: &in.Label},
				audit.Snapshot{"label": existing.Label}, audit.Snapshot{"label": in.Label})
		}
		count, err := db.Value[int64](ctx, "SELECT count(*) FROM external_links WHERE "+same, userID, entityType, entityID)
		if err != nil {
			return err
		}
		if count >= MaxLinksPerEntity {
			return apiError(409, "At most "+strconv.Itoa(MaxLinksPerEntity)+" links per "+entityType+".")
		}
		row, err := db.InsertRow[model.ExternalLink](ctx, "external_links", db.Values{
			"user_id": userID, "entity_type": entityType, "entity_id": entityID, "source": in.Source, "label": in.Label, "url": in.URL,
		})
		if err != nil {
			return err
		}
		out = CreatedLink{linkOf(*row), true}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "external_link.create", EntityID: row.ID, Summary: &row.Label,
			After: audit.Snapshot{"source": row.Source, "label": row.Label, "url": row.URL, "linkedType": entityType, "linkedId": entityID}})
		return err
	})
	return out, err
}

// DeleteLink deletes a link of this user. A transaction link that a restricted
// token cannot see is "not found", like a link of another user, as is an orphan.
func DeleteLink(ctx context.Context, userID, linkID string, v *visibility.Visibility) error {
	link, err := db.First[model.ExternalLink](ctx, "SELECT "+linkColumns+" FROM external_links WHERE user_id = ? AND id = ? LIMIT 1", userID, linkID)
	if err != nil {
		return err
	}
	if link == nil {
		return notFound("Link")
	}
	visible, err := entityVisible(ctx, userID, link.EntityType, link.EntityID, v)
	if err != nil {
		return err
	}
	if !visible {
		return notFound("Link")
	}
	return db.Tx(ctx, func(ctx context.Context) error {
		deleted, err := db.Delete(ctx, "external_links", "user_id = ? AND id = ?", userID, linkID)
		if err != nil || deleted == 0 {
			return err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "external_link.delete", EntityID: linkID, Summary: &link.Label,
			Before: audit.Snapshot{"source": link.Source, "label": link.Label, "url": link.URL, "linkedType": link.EntityType, "linkedId": link.EntityID}})
		return err
	})
}

// SweepOrphanedLinks removes links whose bill or transaction no longer exists.
// Reads never show them; this only frees the rows.
func SweepOrphanedLinks(ctx context.Context) error {
	for entity, table := range map[string]string{"bill": "bills", "transaction": "transactions"} {
		if _, err := db.Delete(ctx, "external_links", "entity_type = ? AND NOT EXISTS (SELECT 1 FROM "+table+" e WHERE e.id = external_links.entity_id)", entity); err != nil {
			return err
		}
	}
	return nil
}
