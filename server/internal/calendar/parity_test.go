package calendar_test

import (
	"context"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/calendar"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"calendar/feed.calendarFeed":        calendar.Feed,
		"calendar/ical.buildCalendar":       calendar.Build,
		"calendar/ical.escapeText":          calendar.EscapeText,
		"calendar/ical.foldLine":            calendar.FoldLine,
		"calendar/links.createCalendarLink": calendar.CreateLink,
		"calendar/links.listCalendarLinks":  calendar.ListLinks,
		"calendar/links.removeCalendarLink": calendar.RemoveLink,
		"calendar/links.updateCalendarLink": calendar.UpdateLink,
		"calendar/links.verifyCalendarToken": func(ctx context.Context, presented string, now *int64) (*calendar.FeedOwner, error) {
			if now == nil {
				return calendar.VerifyToken(ctx, presented)
			}
			// The recording's updated_at came from its real clock, not from the time passed in.
			recorded := clock.Now()
			clock.Freeze(clock.Instant(*now))
			owner, err := calendar.VerifyToken(ctx, presented)
			if err == nil {
				_, err = db.Exec(ctx, "UPDATE calendar_links SET updated_at = ? WHERE updated_at = ?", recorded, clock.Instant(*now))
			}
			return owner, err
		},
	}, nil)
}
