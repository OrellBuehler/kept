package parity

import (
	"strings"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/db"
)

func differences(want, got any) string {
	var out []string
	differ("result", want, got, true, &out)
	return strings.Join(out, "\n")
}

func TestChangedFields(t *testing.T) {
	old := changedFields
	t.Cleanup(func() { changedFields, replayed = old, "" })
	want := map[string]any{"items": []any{map[string]any{"id": "a"}}, "types": []any{"x"}}
	got := map[string]any{"items": []any{map[string]any{"id": "a", "session": "s"}}, "types": []any{"x", "y"}}

	replayed = "page:(app)/settings/changes#load"
	if d := differences(want, got); !strings.Contains(d, "items[0].session: not expected") || !strings.Contains(d, "types: want 1 items") {
		t.Errorf("an undeclared change passes: %q", d)
	}
	changedFields = append(changedFields, struct{ In, Field string }{"page:(app)/settings/changes", "items[].session"},
		struct{ In, Field string }{"", "types"})
	if d := differences(want, got); d != "" {
		t.Error(d)
	}
	changedFields = append(changedFields, struct{ In, Field string }{"", "[].session"})
	if d := differences([]any{map[string]any{}}, []any{map[string]any{"session": "s"}}); d != "" {
		t.Error(d)
	}
	replayed = "page:(app)/accounts#load"
	if d := differences(want, got); !strings.Contains(d, "items[0].session") || strings.Contains(d, "types") {
		t.Errorf("another answer: %q", d)
	}
}

func TestSchemaSinceTheRecording(t *testing.T) {
	open(t)
	old := newRows
	t.Cleanup(func() { newRows = old })
	worlds := func(got ...table) string {
		c := recorded{Now: 1}
		want := []table{{Table: "categories", Columns: []string{"name", "id"}, Rows: [][]any{{"Food", "1"}}}}
		return strings.Join(compareWorlds(newNaming(c, nil), newNaming(c, nil), want, got), "\n")
	}
	all := func(name string, values map[string]any) table {
		t := table{Table: name, Rows: [][]any{nil}}
		for _, c := range db.Columns(name) {
			t.Columns = append(t.Columns, c.Name)
			t.Rows[0] = append(t.Rows[0], values[c.Name])
		}
		return t
	}

	food := map[string]any{"id": "1", "name": "Food", "color": "red"}
	if d := worlds(all("categories", food)); d != "" {
		t.Errorf("a column the recording does not know: %s", d)
	}
	food["name"] = "Rent"
	if d := worlds(all("categories", food)); !strings.Contains(d, ".name: want") {
		t.Errorf("a known column that differs passes: %q", d)
	}
	food["name"] = "Food"
	signIn := all("change_log", map[string]any{"id": "2", "action": "session.signIn"})
	if d := worlds(all("categories", food), signIn); !strings.Contains(d, "table change_log: want 0 rows, got 1") {
		t.Errorf("an undeclared row passes: %q", d)
	}
	newRows = append(newRows, struct{ Table, Column, Value string }{"change_log", "action", "session.signIn"})
	if d := worlds(all("categories", food), signIn); d != "" {
		t.Error(d)
	}
	if !recordedTable("change_log") || recordedTable("not_there") {
		t.Error("the tables of the recording are not found")
	}
}
