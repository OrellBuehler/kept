// Package errs holds the user-facing errors of the domain packages and the
// log-safe description of unexpected ones.
package errs

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"modernc.org/sqlite"
)

const (
	NotFoundCode = "not_found"
	Conflict     = "conflict"
	Invalid      = "invalid"
)

// Error is an expected, user-facing failure of an operation. Field names the
// form field the message belongs to, when there is one. Name is the error class
// of the operation ("LedgerError" unless set), Reason tells its cases apart.
type Error struct {
	Code    string
	Message string
	Field   string
	Name    string
	Reason  string
}

func (e *Error) Error() string { return e.Message }

func New(code, message string) *Error { return &Error{Code: code, Message: message} }

func ForField(code, message, field string) *Error {
	return &Error{Code: code, Message: message, Field: field}
}

func Newf(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// NotFound is the error for an id that does not exist for this user.
func NotFound(what string) *Error { return New(NotFoundCode, what+" not found.") }

// ChangedMeanwhile reports a row this change relied on that a concurrent change removed.
func ChangedMeanwhile() *Error { return New(Conflict, "That changed meanwhile, try again.") }

// As returns the user-facing error in err's chain, or nil.
func As(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return nil
}

// Is reports whether err is a user-facing error with that code.
func Is(err error, code string) bool {
	e := As(err)
	return e != nil && e.Code == code
}

const (
	sqliteUnique     = 2067
	sqlitePrimaryKey = 1555
	sqliteForeignKey = 787
)

func SQLState(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.Code
	}
	return ""
}

func sqliteCode(err error) int {
	var lite *sqlite.Error
	if errors.As(err, &lite) {
		return lite.Code()
	}
	return 0
}

func IsUniqueViolation(err error) bool {
	c := sqliteCode(err)
	return c == sqliteUnique || c == sqlitePrimaryKey || SQLState(err) == "23505"
}

// IsUniqueViolationOn reports a violation of one unique index. PostgreSQL names
// the index, SQLite the columns.
func IsUniqueViolationOn(err error, index, table string, columns ...string) bool {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.Code == "23505" && pg.ConstraintName == index
	}
	if !IsUniqueViolation(err) {
		return false
	}
	names := make([]string, len(columns))
	for i, c := range columns {
		names[i] = table + "." + c
	}
	return strings.Contains(err.Error(), "UNIQUE constraint failed: "+strings.Join(names, ", ")+" (") ||
		strings.HasSuffix(err.Error(), "UNIQUE constraint failed: "+strings.Join(names, ", "))
}

func IsForeignKeyViolation(err error) bool {
	return sqliteCode(err) == sqliteForeignKey || SQLState(err) == "23503"
}

func IsRetryableConflict(err error) bool {
	s := SQLState(err)
	return s == "40P01" || s == "40001"
}

var safeIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)

// Describe names the types and codes in err's chain, never a message: those of
// database errors can hold descriptions, amounts, IBANs and password hashes.
func Describe(err error) string {
	if err == nil {
		return "unknown"
	}
	var names []string
	for e, depth := err, 0; e != nil && depth < 5; e, depth = errors.Unwrap(e), depth+1 {
		names = append(names, strings.TrimPrefix(reflect.TypeOf(e).String(), "*"))
	}
	out := strings.Join(names, " > ")
	var parts []string
	if c := sqliteCode(err); c != 0 {
		parts = append(parts, fmt.Sprintf("sqlite=%d", c))
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		parts = append(parts, "sqlstate="+pg.Code)
		if safeIdentifier.MatchString(pg.ConstraintName) {
			parts = append(parts, "constraint="+pg.ConstraintName)
		}
	}
	var ours *Error
	if errors.As(err, &ours) {
		parts = append(parts, ours.Code)
	}
	if len(parts) > 0 {
		out += " [" + strings.Join(parts, " ") + "]"
	}
	return out
}
