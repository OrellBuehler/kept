package imports

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/storage"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestUploadImportAndUndo(t *testing.T) {
	ctx := context.Background()
	d := must(db.Open(db.Config{Path: ":memory:", TransactionTimeoutMs: 60_000}))
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	db.Use(d)
	storage.Use(storage.NewMemory())
	t.Cleanup(func() { d.Close() })

	user := must(db.Insert(ctx, "users", db.Values{"username": "someone", "password_hash": "x", "role": "member"}))
	account := must(db.Insert(ctx, "accounts", db.Values{"user_id": user, "name": "Main", "type": "current", "currency": "CHF"}))
	other := must(db.Insert(ctx, "accounts", db.Values{"user_id": user, "name": "Other", "type": "current", "currency": "CHF"}))
	typed := must(db.Insert(ctx, "transactions", db.Values{
		"user_id": user, "account_id": account, "source": "manual", "external_id": "manual:1",
		"booking_date": "2024-03-04", "amount": -1250, "currency": "CHF", "counterparty_name": "Corner Bakery",
		"description": "Bread", "reversal": false,
	}))
	rows := func() []model.Transaction {
		list := must(db.All[model.Transaction](ctx, "SELECT "+db.Cols[model.Transaction]("")+" FROM transactions ORDER BY external_id"))
		for i := range list {
			list[i].UpdatedAt = 0
		}
		return list
	}
	before := rows()

	file := func(name, content string) *form.File {
		return &form.File{Name: name, Data: []byte("Date,Amount,Payee\n" + content)}
	}
	first := file("march.csv", "2024-03-02,100.00,Jane Example\n2024-03-05,-12.50,CORNER BAKERY 4321\n2024-03-06,-4.00,Kiosk\n2024-03-06,-4.00,Kiosk\n")

	// The one account is the choice of the user; csv needs a mapping first.
	if found := must(FindUploadAccount(ctx, user, first)); found.AccountID != nil || found.Message != ChooseAccountMessage {
		t.Fatalf("found %+v", found)
	}
	start := must(StartUpload(ctx, user, other, first))
	if !start.NeedsMapping {
		t.Fatal("expected the mapping page")
	}
	must(SaveCsvProfile(ctx, user, account, "Mine", json.RawMessage(
		`{"amountMode":"single","dateFormat":"YYYY-MM-DD","decimalSeparator":".","defaultCurrency":"CHF","columns":{"bookingDate":"Date","amount":"Amount","counterpartyName":"Payee"}}`)))
	moved := must(ChangePendingAccount(ctx, user, start.Meta.ID, account))
	if moved.NeedsMapping || moved.Meta.AccountID != account {
		t.Fatalf("moved %+v", moved)
	}
	if found := must(FindUploadAccount(ctx, user, first)); found.AccountID == nil || *found.AccountID != account {
		t.Fatalf("found %+v", found)
	}

	preview := must(BuildPreview(ctx, user, start.Meta.ID, PreviewOptions{}))
	if preview.Counts != (Counts{New: 4, ReplacesManual: 1, Total: 4}) || len(preview.Errors) != 0 {
		t.Fatalf("preview %+v %v", preview.Counts, preview.Errors)
	}
	done := must(ConfirmImport(ctx, user, start.Meta.ID, ConfirmOptions{AccountID: account}))
	if done.NewCount != 4 || done.ReplacedManual != 1 || len(rows()) != 4 {
		t.Fatalf("confirmed %+v, %d rows", done, len(rows()))
	}
	if _, err := ReadPending(ctx, user, start.Meta.ID); err == nil {
		t.Fatal("the upload is still there")
	}
	imported := rows()

	second := must(StartUpload(ctx, user, account, file("march-april.csv",
		"2024-03-05,-12.50,CORNER BAKERY 4321\n2024-03-06,-4.00,Kiosk\n2024-03-06,-4.00,Kiosk\n2024-04-01,-7.00,Kiosk\n")))
	again := must(ConfirmImport(ctx, user, second.Meta.ID, ConfirmOptions{}))
	if again.NewCount != 1 || again.DuplicateCount != 3 || len(rows()) != 5 {
		t.Fatalf("overlap %+v, %d rows", again, len(rows()))
	}

	undone := must(UndoImport(ctx, user, again.ImportID, account))
	if undone.RemovedTransactions != 1 || !reflect.DeepEqual(rows(), imported) {
		t.Fatalf("undo of the second: %+v", undone)
	}
	undone = must(UndoImport(ctx, user, done.ImportID, account))
	if undone.RemovedTransactions != 3 || undone.RestoredManual != 1 {
		t.Fatalf("undo of the first: %+v", undone)
	}
	after := rows()
	if len(after) != 1 || after[0].ID != typed || !reflect.DeepEqual(after, before) {
		t.Fatalf("rows differ: %+v\nwant %+v", after, before)
	}
}
