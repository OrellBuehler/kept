package calendar

import (
	"context"
	"regexp"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/crypto"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/model"
)

const (
	MaxLinks    = 10
	LinkNameMax = 64
)

type LinkInput struct {
	Name        string `json:"name"`
	ShowAmounts bool   `json:"showAmounts"`
}

func ParseLink(p *form.Parser) LinkInput {
	var in LinkInput
	if _, sent := p.Raw("name"); !sent {
		p.Abort("name", "Enter a name.")
	} else {
		in.Name = p.Str("name").Trim().Min(1, "Enter a name.").
			Max(LinkNameMax, "Name must be at most "+strconv.Itoa(LinkNameMax)+" characters.").Get()
	}
	// A checkbox: left out means off.
	v := p.Maybe("showAmounts").Get()
	in.ShowAmounts = v == "on" || v == "true"
	return in
}

type LinkInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ShowAmounts bool   `json:"showAmounts"`
	LastUsedAt  *int64 `json:"lastUsedAt"`
	CreatedAt   int64  `json:"createdAt"`
}

type CreatedLink struct {
	ID    string `json:"id"`
	Token string `json:"token"`
}

// 32 random bytes as base64url.
var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// CreateLink returns the token, which exists nowhere else: only its hash is stored.
func CreateLink(ctx context.Context, userID string, in LinkInput) (*CreatedLink, error) {
	created := &CreatedLink{db.ID(), crypto.Token(32)}
	err := db.TxLock(ctx, "calendar-links:"+userID, func(ctx context.Context) error {
		existing, err := db.Value[int64](ctx, "SELECT count(*) FROM calendar_links WHERE user_id = ?", userID)
		if err != nil {
			return err
		}
		if existing >= MaxLinks {
			return errs.New(errs.Invalid, "You can have at most "+strconv.Itoa(MaxLinks)+" calendar links. Remove one first.")
		}
		now := clock.Now()
		if _, err := db.Insert(ctx, "calendar_links", db.Values{
			"id": created.ID, "user_id": userID, "name": in.Name, "show_amounts": in.ShowAmounts, "token_hash": auth.HashToken(created.Token),
			"created_at": now, "updated_at": now,
		}); err != nil {
			return err
		}
		return auth.LogEvent(ctx, "calendar_link_created", userID, "", auth.Subject{ID: created.ID, Name: in.Name, After: settings(in)})
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

var linkColumns = db.Cols[model.CalendarLink]("")

func ListLinks(ctx context.Context, userID string) ([]LinkInfo, error) {
	rows, err := db.All[model.CalendarLink](ctx, "SELECT "+linkColumns+" FROM calendar_links WHERE user_id = ? ORDER BY created_at DESC, id", userID)
	if err != nil {
		return nil, err
	}
	out := make([]LinkInfo, len(rows))
	for i, r := range rows {
		out[i] = LinkInfo{r.ID, r.Name, r.ShowAmounts, auth.Millis(r.LastUsedAt), int64(r.CreatedAt)}
	}
	return out, nil
}

func settings(in LinkInput) audit.Snapshot {
	return audit.Snapshot{"name": in.Name, "showAmounts": in.ShowAmounts}
}

func findLink(ctx context.Context, userID, id string) (LinkInput, error) {
	row, err := db.First[model.CalendarLink](ctx, "SELECT "+linkColumns+" FROM calendar_links WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
	if err != nil {
		return LinkInput{}, err
	}
	if row == nil {
		return LinkInput{}, errs.NotFound("Calendar link")
	}
	return LinkInput{row.Name, row.ShowAmounts}, nil
}

func UpdateLink(ctx context.Context, userID, id string, in LinkInput) error {
	return db.Tx(ctx, func(ctx context.Context) error {
		before, err := findLink(ctx, userID, id)
		if err != nil {
			return err
		}
		if _, err := db.Update(ctx, "calendar_links", db.Values{"name": in.Name, "show_amounts": in.ShowAmounts}, "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		b, a, changed := audit.Diff(settings(before), settings(in))
		if !changed {
			return nil
		}
		return auth.LogEvent(ctx, "calendar_link_updated", userID, "", auth.Subject{ID: id, Name: in.Name, Before: b, After: a})
	})
}

func RemoveLink(ctx context.Context, userID, id string) error {
	return db.Tx(ctx, func(ctx context.Context) error {
		before, err := findLink(ctx, userID, id)
		if err != nil {
			return err
		}
		if _, err := db.Delete(ctx, "calendar_links", "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		return auth.LogEvent(ctx, "calendar_link_revoked", userID, "", auth.Subject{ID: id, Name: before.Name, Before: settings(before)})
	})
}

// FeedOwner is whose feed a presented token shows, and how.
type FeedOwner struct {
	UserID      string `json:"userId"`
	ShowAmounts bool   `json:"showAmounts"`
}

// VerifyToken is the link behind a presented token, or nil. lastUsedAt is
// refreshed at most once per throttle period.
func VerifyToken(ctx context.Context, presented string) (*FeedOwner, error) {
	if !tokenPattern.MatchString(presented) {
		return nil, nil
	}
	row, err := db.First[model.CalendarLink](ctx, "SELECT "+linkColumns+" FROM calendar_links WHERE token_hash = ? LIMIT 1", auth.HashToken(presented))
	if row == nil || err != nil {
		return nil, err
	}
	now := clock.Now()
	stale := now.Add(-auth.LastUsedThrottleMs)
	if row.LastUsedAt == nil || *row.LastUsedAt <= stale {
		if _, err := db.Update(ctx, "calendar_links", db.Values{"last_used_at": now}, "id = ? AND (last_used_at IS NULL OR last_used_at < ?)", row.ID, stale); err != nil {
			return nil, err
		}
	}
	return &FeedOwner{row.UserID, row.ShowAmounts}, nil
}
