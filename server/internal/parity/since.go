package parity

import (
	"regexp"
	"slices"
	"strings"
)

// What the server does differently from the recording on purpose. Everything else in an answer is
// still compared, so a field that shows up by accident fails. What is listed here is compared by
// nothing: it needs a test of its own. Columns and tables the recording does not know need no entry.

// changedFields are fields of answers that are new or have another value. In is how the recorded name starts
// ("page:(app)/settings/changes", "" for any), Field the path below the answer ("items[].session", "[].session" in a list,
// "data.items[].session" in the body of a request, "change_log.after.color" in a JSON column).
var changedFields = []struct{ In, Field string }{}

// newRows are rows the recorded server never wrote, told apart by the value of a column
// ({"change_log", "action", "session.signIn"}).
var newRows = []struct{ Table, Column, Value string }{}

// replayed is the recorded name of the case being compared (set by replay).
var replayed string

var (
	position = regexp.MustCompile(`\[\d+\]`)
	outcome  = regexp.MustCompile(`^(?:result|fail|body)(?:\.|(\[\]))`)
)

func changedField(path string) bool {
	if len(changedFields) == 0 {
		return false
	}
	path = outcome.ReplaceAllString(position.ReplaceAllString(path, "[]"), "$1")
	for _, c := range changedFields {
		if c.Field == path && strings.HasPrefix(replayed, c.In) {
			return true
		}
	}
	return false
}

func isNewRow(table string, columns []string, row []any) bool {
	for _, r := range newRows {
		if at := slices.Index(columns, r.Column); r.Table == table && at >= 0 && row[at] == r.Value {
			return true
		}
	}
	return false
}
