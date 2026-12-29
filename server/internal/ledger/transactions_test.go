package ledger

import (
	"context"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/db"
)

// A phone sends a payment when it is typed, and again when no answer came.
func TestRequestID(t *testing.T) {
	d, err := db.Open(db.Config{Path: ":memory:", TransactionTimeoutMs: 60_000})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	previous := db.Use(d)
	defer func() { db.Use(previous); _ = d.Close() }()

	user, err := db.Insert(ctx, "users", db.Values{"username": "someone", "password_hash": "x", "role": "member"})
	if err != nil {
		t.Fatal(err)
	}
	account, err := CreateAccount(ctx, user, AccountInput{Name: "Checking", Type: "current", Currency: "CHF"})
	if err != nil {
		t.Fatal(err)
	}
	booked, err := db.Insert(ctx, "transactions", db.Values{"user_id": user, "account_id": account.ID, "source": "import",
		"external_id": "row-1", "booking_date": "2026-03-10", "amount": -500, "currency": "CHF", "counterparty_name": "Example Shop", "reversal": false})
	if err != nil {
		t.Fatal(err)
	}

	add := func(requestID string, typedNow bool) string {
		t.Helper()
		v, err := CreateManualTransaction(ctx, user, account.ID, TransactionInput{BookingDate: "2026-03-10", Amount: -500}, nil, &requestID, typedNow)
		if err != nil {
			t.Fatal(err)
		}
		return v.ID
	}
	const first, second = "2f1c1f0e-5b7a-4c0e-9d57-6f3a0b8f4e11", "2f1c1f0e-5b7a-4c0e-9d57-6f3a0b8f4e12"

	typed := add(first, true)
	if typed == booked {
		t.Error("a payment typed now is taken for the one in the statement")
	}
	if again := add(first, true); again != typed {
		t.Error("typed twice under one id, saved twice")
	}
	if late := add(first, false); late != typed {
		t.Error("sent again later, saved twice")
	}
	if late := add(second, false); late != booked {
		t.Error("a payment sent late is not found in the statement")
	}
}
