package recurring

import (
	"context"
	"fmt"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/db"
)

// Detection runs outside the transaction, so these change the rows while it
// runs and expect a result over the new ones.
func TestSyncDetectsAgainWhenTheRowsChange(t *testing.T) {
	for name, c := range map[string]struct {
		changes, runs int
	}{
		"once":          {1, 2},
		"every attempt": {maxSyncAttempts, maxSyncAttempts + 1},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			userID, accountID := testDatabase(t)
			add := func(n int, date string) {
				if _, err := db.Insert(ctx, "transactions", db.Values{
					"user_id": userID, "account_id": accountID, "source": "import", "external_id": fmt.Sprint(n),
					"booking_date": date, "amount": -1290, "currency": "CHF", "counterparty_name": "Example Streaming",
				}); err != nil {
					t.Fatal(err)
				}
			}
			for i := 1; i <= 3; i++ {
				add(i, fmt.Sprintf("2026-%02d-05", i))
			}
			runs := 0
			detect = func(rows []DetectInput) []DetectedSeries {
				runs++
				if runs <= c.changes {
					add(3+runs, fmt.Sprintf("2026-%02d-05", 3+runs))
				}
				return DetectSeries(rows)
			}
			t.Cleanup(func() { detect = DetectSeries })

			if err := SyncRecurring(ctx, userID); err != nil {
				t.Fatal(err)
			}
			series, err := ListRecurring(ctx, userID, "2026-12-01")
			if err != nil {
				t.Fatal(err)
			}
			if runs != c.runs || len(series) != 1 || series[0].Occurrences != int64(3+c.changes) {
				t.Fatalf("%d runs, series %+v", runs, series)
			}
		})
	}
}

func testDatabase(t *testing.T) (userID, accountID string) {
	t.Helper()
	d, err := db.Open(db.Config{Path: ":memory:", TransactionTimeoutMs: 60_000})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	previous := db.Current()
	db.Use(d)
	t.Cleanup(func() {
		db.Use(previous)
		_ = d.Close()
	})
	userID, err = db.Insert(ctx, "users", db.Values{"username": "someone", "password_hash": "x", "role": "member"})
	if err != nil {
		t.Fatal(err)
	}
	accountID, err = db.Insert(ctx, "accounts", db.Values{"user_id": userID, "name": "Example", "type": "current", "currency": "CHF"})
	if err != nil {
		t.Fatal(err)
	}
	return userID, accountID
}
