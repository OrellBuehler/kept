package reminders

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/OrellBuehler/kept/server/internal/db"
)

func TestCancelByReminders(t *testing.T) {
	d, err := db.Open(db.Config{Path: ":memory:", TransactionTimeoutMs: 60_000})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	previous := db.Use(d)
	t.Cleanup(func() { db.Use(previous); _ = d.Close() })
	userID, err := db.Insert(ctx, "users", db.Values{"username": "someone", "password_hash": "x", "role": "member"})
	if err != nil {
		t.Fatal(err)
	}
	id, err := db.Insert(ctx, "recurring_series", db.Values{
		"user_id": userID, "key": "streaming", "status": "confirmed", "name": "Example Streaming", "cadence": "monthly", "currency": "CHF",
		"amount": -1290, "first_date": "2026-01-05", "last_date": "2026-06-05", "last_amount": -1290, "occurrences": 6, "cancel_by": "2026-06-30",
	})
	if err != nil {
		t.Fatal(err)
	}
	key := "cancel-by:" + id + ":2026-06-30"
	soon := func(when string) []Event {
		return []Event{{key, "Cancellation deadline", "Cancel Example Streaming by 2026-06-30 (" + when + ").", "cancel-by"}}
	}
	last := func(when string) []Event {
		return []Event{{key + ":last", "Last chance to cancel", "Cancel Example Streaming by 2026-06-30 (" + when + ").", "cancel-by"}}
	}
	days := int64(14)
	for _, c := range []struct {
		day  int
		ask  *int64
		want []Event
	}{
		{15, &days, []Event{}},
		{16, &days, soon("in 14 days")},
		{28, &days, soon("in 2 days")},
		{29, &days, last("tomorrow")},
		{30, &days, last("today")},
		{31, &days, []Event{}},
		{16, nil, []Event{}},
	} {
		at := db.Instant(time.Date(2026, 6, c.day, 12, 0, 0, 0, time.Local).UnixMilli())
		got, err := Get(ctx, userID, Query{CancelByDays: c.ask}, at)
		if err != nil || !slices.Equal(got.Events, c.want) {
			t.Errorf("June %d: %v %+v", c.day, err, got)
		}
	}
}
