package db

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

// Instant is a timestamp column; see clock.Instant.
type Instant = clock.Instant

func Now() Instant { return clock.Now() }

// JSON is a JSON column: `json` on PostgreSQL, JSON text on SQLite. Nil is SQL NULL.
type JSON []byte

// ToJSON encodes a value for a JSON column; a nil value is NULL.
func ToJSON(v any) JSON {
	b := jsonx.Marshal(v)
	if string(b) == "null" {
		return nil
	}
	return b
}

func (j JSON) RawJSON() []byte { return j }

// Into decodes the column; NULL leaves dst as it is.
func (j JSON) Into(dst any) error {
	if j == nil {
		return nil
	}
	return json.Unmarshal(j, dst)
}

func (j JSON) Value() (driver.Value, error) {
	if j == nil {
		return nil, nil
	}
	return string(j), nil
}

func (j *JSON) Scan(src any) error {
	switch v := src.(type) {
	case nil:
		*j = nil
	case string:
		*j = JSON(v)
	case []byte:
		*j = append(JSON(nil), v...)
	default:
		// The PostgreSQL driver hands back a decoded document.
		*j = JSON(jsonx.Marshal(v))
	}
	return nil
}

func (j *JSON) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*j = nil
		return nil
	}
	*j = append(JSON(nil), b...)
	return nil
}

type Kind int

const (
	Text Kind = iota
	Int
	Bool
	Time
	JSONKind
	Bytes
)

// Generated marks a column whose value is made here, not by the database.
type Generated int

const (
	GenNone Generated = iota
	GenID
	GenSeq
)

type Column struct {
	Name string
	Kind Kind
	Gen  Generated
}

var tables = map[string][]Column{}

// RegisterTable declares a table; called by the generated model package.
func RegisterTable(name string, columns []Column) { tables[name] = columns }

// Columns describes a table's columns.
func Columns(table string) []Column {
	c, ok := tables[table]
	if !ok {
		panic(fmt.Sprintf("db: unknown table %q", table))
	}
	return c
}

func Tables() map[string][]Column { return tables }
