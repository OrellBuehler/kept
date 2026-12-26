package bills

import "github.com/OrellBuehler/kept/server/internal/db"

// TodayLocal is the day of now as YYYY-MM-DD in the server's local time zone.
func TodayLocal(now db.Instant) string { return now.Time().Format("2006-01-02") }
