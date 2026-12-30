package recurring

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
)

const today = "2026-06-10"

func streaming(t *testing.T) (ctx context.Context, userID string, series func() View) {
	t.Helper()
	ctx = context.Background()
	userID, accountID := testDatabase(t)
	clock.Freeze(clock.Instant(time.Date(2026, 6, 10, 12, 0, 0, 0, time.Local).UnixMilli()))
	t.Cleanup(clock.Unfreeze)
	for i := 1; i <= 5; i++ {
		pay(t, userID, accountID, i, -1290)
	}
	if err := SyncRecurring(ctx, userID); err != nil {
		t.Fatal(err)
	}
	return ctx, userID, func() View {
		t.Helper()
		all, err := ListRecurring(ctx, userID, today)
		if err != nil || len(all) != 1 {
			t.Fatal(err, all)
		}
		return all[0]
	}
}

func pay(t *testing.T, userID, accountID string, month int, amount int64) {
	t.Helper()
	if _, err := db.Insert(context.Background(), "transactions", db.Values{
		"user_id": userID, "account_id": accountID, "source": "import", "external_id": fmt.Sprint(month, amount),
		"booking_date": fmt.Sprintf("2026-%02d-05", month), "amount": amount, "currency": "CHF", "counterparty_name": "Example Streaming",
	}); err != nil {
		t.Fatal(err)
	}
}

// edit sends the form of the page; a field that is not given is not sent.
func edit(t *testing.T, ctx context.Context, userID string, s View, fields map[string]any) error {
	t.Helper()
	sent := map[string]any{"name": s.Name, "cadence": s.Cadence, "amount": "12.90"}
	for k, v := range fields {
		sent[k] = v
	}
	p := form.ParseJSON(sent)
	in := ParseSeriesEdit(p)
	if !p.OK() {
		return fmt.Errorf("%v", p.Issues())
	}
	return EditSeries(ctx, userID, s.ID, in)
}

func TestCancelByIsKeptUnlessTheFormSendsIt(t *testing.T) {
	ctx, userID, series := streaming(t)
	if s := series(); s.CancelBy != nil || s.CancelInDays != nil {
		t.Fatalf("%+v", s)
	}
	if err := edit(t, ctx, userID, series(), map[string]any{"cancelBy": "2026-06-30"}); err != nil {
		t.Fatal(err)
	}
	if s := series(); s.CancelBy == nil || *s.CancelBy != "2026-06-30" || *s.CancelInDays != 20 {
		t.Fatalf("%+v", s)
	}
	// An app of 0.10.0 does not know the field.
	if err := edit(t, ctx, userID, series(), map[string]any{"name": "Films"}); err != nil {
		t.Fatal(err)
	}
	if s := series(); s.CancelBy == nil || s.Name != "Films" {
		t.Fatalf("%+v", s)
	}
	if err := edit(t, ctx, userID, series(), map[string]any{"cancelBy": ""}); err != nil {
		t.Fatal(err)
	}
	if s := series(); s.CancelBy != nil {
		t.Fatalf("%+v", s)
	}
	logged, err := db.All[string](ctx, `SELECT "after" FROM change_log WHERE user_id = ? ORDER BY seq`, userID)
	want := []string{`{"cancelBy":"2026-06-30","currency":"CHF"}`, `{"name":"Films","currency":"CHF"}`, `{"cancelBy":null,"currency":"CHF"}`}
	if err != nil || !slices.Equal(logged, want) {
		t.Fatal(err, logged)
	}
}

func TestCancelByHasToBeAhead(t *testing.T) {
	ctx, userID, series := streaming(t)
	for _, date := range []string{"2026-06-09", "2026-06-31", "soon"} {
		if err := edit(t, ctx, userID, series(), map[string]any{"cancelBy": date}); err == nil {
			t.Errorf("%s was taken", date)
		}
	}
	if err := edit(t, ctx, userID, series(), map[string]any{"cancelBy": today}); err != nil {
		t.Fatal(err)
	}
	// Once it has passed, the form still sends it back with the other fields.
	clock.Freeze(clock.Instant(time.Date(2026, 6, 12, 12, 0, 0, 0, time.Local).UnixMilli()))
	if err := edit(t, ctx, userID, series(), map[string]any{"name": "Films", "cancelBy": today}); err != nil {
		t.Fatal(err)
	}
	if e := errs.As(edit(t, ctx, userID, series(), map[string]any{"cancelBy": "2026-06-11"})); e == nil || e.Field != "cancelBy" {
		t.Fatalf("%+v", e)
	}
}

func TestDetectionLeavesTheCancelDateAlone(t *testing.T) {
	ctx, userID, series := streaming(t)
	if err := edit(t, ctx, userID, series(), map[string]any{"cancelBy": "2026-06-30"}); err != nil {
		t.Fatal(err)
	}
	accountID, err := db.Value[string](ctx, "SELECT id FROM accounts WHERE user_id = ?", userID)
	if err != nil {
		t.Fatal(err)
	}
	// Only the date was entered, so the amount still follows what is paid.
	for month := 6; month <= 12; month++ {
		pay(t, userID, accountID, month, -1500)
	}
	if err := SyncRecurring(ctx, userID); err != nil {
		t.Fatal(err)
	}
	if s := series(); s.Amount != -1500 || s.CancelBy == nil {
		t.Fatalf("%+v", s)
	}
	// Nor does a suggestion with a date go away when its payments do.
	if _, err := db.Delete(ctx, "transactions", "user_id = ?", userID); err != nil {
		t.Fatal(err)
	}
	if err := SyncRecurring(ctx, userID); err != nil {
		t.Fatal(err)
	}
	if s := series(); s.Status != Suggested || s.CancelBy == nil {
		t.Fatalf("%+v", s)
	}
	// Until the date has passed.
	if _, err := db.Update(ctx, "recurring_series", db.Values{"cancel_by": "2026-06-09"}, "user_id = ?", userID); err != nil {
		t.Fatal(err)
	}
	if err := SyncRecurring(ctx, userID); err != nil {
		t.Fatal(err)
	}
	if n, err := db.Value[int64](ctx, "SELECT COUNT(*) FROM recurring_series WHERE user_id = ?", userID); err != nil || n != 0 {
		t.Fatal(err, n)
	}
}

func TestCancelDeadlines(t *testing.T) {
	ctx, userID, series := streaming(t)
	id := series().ID
	deadlines := func(user, day string) []CancelDeadline {
		t.Helper()
		out, err := CancelDeadlines(ctx, user, day, 14)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if err := edit(t, ctx, userID, series(), map[string]any{"cancelBy": "2026-06-30"}); err != nil {
		t.Fatal(err)
	}
	for day, inDays := range map[string]int{"2026-06-15": -1, "2026-06-16": 14, "2026-06-30": 0, "2026-07-01": -1} {
		got, want := deadlines(userID, day), []CancelDeadline{}
		if inDays >= 0 {
			want = append(want, CancelDeadline{id, "Example Streaming", "2026-06-30", inDays})
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %+v", day, got)
		}
	}
	other, err := db.Insert(ctx, "users", db.Values{"username": "other", "password_hash": "x", "role": "member"})
	if err != nil {
		t.Fatal(err)
	}
	if got := deadlines(other, "2026-06-20"); len(got) != 0 {
		t.Errorf("another user got %+v", got)
	}
	if err := DismissSeries(ctx, userID, id); err != nil {
		t.Fatal(err)
	}
	if got := deadlines(userID, "2026-06-20"); len(got) != 0 {
		t.Errorf("dismissed: %+v", got)
	}
}
