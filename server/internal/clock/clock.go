// Package clock is the only source of the current time, so tests can replay a fixed moment.
package clock

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strconv"
	"sync/atomic"
	"time"
)

// Instant is a moment in epoch milliseconds: an integer column on SQLite and
// timestamp(3) with time zone on PostgreSQL. In JSON it is an ISO 8601 string,
// as a JavaScript Date is; convert to int64 where the output is a plain number.
type Instant int64

var fixed atomic.Pointer[Instant]

// Postgres selects how an Instant is sent to the database; set when one is opened.
var Postgres atomic.Bool

func Now() Instant {
	if f := fixed.Load(); f != nil {
		return *f
	}
	return Instant(time.Now().UnixMilli())
}

// Freeze fixes the current time until Unfreeze. Tests only.
func Freeze(t Instant) { fixed.Store(&t) }
func Unfreeze()        { fixed.Store(nil) }

// Today is the server's local calendar date as YYYY-MM-DD.
func Today() string { return Now().Time().Format(time.DateOnly) }

func (t Instant) Ms() int64       { return int64(t) }
func (t Instant) Time() time.Time { return time.UnixMilli(int64(t)).In(time.Local) }
func (t Instant) ISO() string {
	return time.UnixMilli(int64(t)).UTC().Format("2006-01-02T15:04:05.000Z")
}
func (t Instant) Add(ms int64) Instant { return t + Instant(ms) }

func (t Instant) MarshalJSON() ([]byte, error) { return []byte(`"` + t.ISO() + `"`), nil }

func (t *Instant) UnmarshalJSON(b []byte) error {
	if n, err := strconv.ParseInt(string(b), 10, 64); err == nil {
		*t = Instant(n)
		return nil
	}
	var tagged struct {
		Date *int64 `json:"$date"`
	}
	if len(b) > 0 && b[0] == '{' {
		if err := json.Unmarshal(b, &tagged); err != nil || tagged.Date == nil {
			return fmt.Errorf("not an instant")
		}
		*t = Instant(*tagged.Date)
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	at, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return err
	}
	*t = Instant(at.UnixMilli())
	return nil
}

func (t Instant) Value() (driver.Value, error) {
	if Postgres.Load() {
		return time.UnixMilli(int64(t)).UTC(), nil
	}
	return int64(t), nil
}

func (t *Instant) Scan(src any) error {
	switch v := src.(type) {
	case int64:
		*t = Instant(v)
	case float64:
		*t = Instant(int64(v))
	case time.Time:
		*t = Instant(v.UnixMilli())
	default:
		return fmt.Errorf("cannot read %T as an instant", src)
	}
	return nil
}
