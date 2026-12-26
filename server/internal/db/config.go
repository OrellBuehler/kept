package db

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

type Config struct {
	Postgres bool
	// Path of the SQLite file, or ":memory:".
	Path string
	// URL contains the password: never log it or put it in an error message.
	URL                  string
	PoolMax              int
	StatementTimeoutMs   int64
	TransactionTimeoutMs int64
	ApplicationName      string
	// Prepare is false for connection poolers in transaction mode (PgBouncer).
	Prepare bool
}

var (
	wholeNumber = regexp.MustCompile(`^\d{1,9}$`)
	appName     = regexp.MustCompile(`^[A-Za-z0-9_.:@/-]{1,63}$`)
)

const dayMs = 24 * 60 * 60 * 1000

// ReadConfig reads DATABASE_URL (PostgreSQL) or DATABASE_PATH (SQLite) and the
// KEPT_DB_* tuning variables. Messages name variables and never their values.
func ReadConfig(getenv func(string) string) (Config, error) {
	invalid := func(problem string) (Config, error) {
		return Config{}, fmt.Errorf("Invalid database configuration (%s)", problem)
	}
	raw := strings.TrimSpace(getenv("DATABASE_URL"))
	if raw == "" {
		path := getenv("DATABASE_PATH")
		if path == "" {
			path = "./data/kept.db"
		}
		return Config{Path: path, TransactionTimeoutMs: 60_000}, nil
	}
	lower := strings.ToLower(raw)
	if !strings.HasPrefix(lower, "postgres://") && !strings.HasPrefix(lower, "postgresql://") {
		return invalid("DATABASE_URL: must start with postgres:// or postgresql://; unset it to use SQLite at DATABASE_PATH")
	}
	var problems []string
	if u, err := url.Parse(raw); err != nil || u.Hostname() == "" {
		problems = append(problems, "DATABASE_URL: must be a valid postgres:// or postgresql:// URL with a host")
	}
	number := func(key, what string, fallback, min, max int64) int64 {
		v := strings.TrimSpace(getenv(key))
		if v == "" {
			return fallback
		}
		if !wholeNumber.MatchString(v) {
			problems = append(problems, key+": must be "+what)
			return fallback
		}
		n, _ := strconv.ParseInt(v, 10, 64)
		if n < min {
			problems = append(problems, fmt.Sprintf("%s: Too small: expected number to be >=%d", key, min))
		} else if n > max {
			problems = append(problems, fmt.Sprintf("%s: Too big: expected number to be <=%d", key, max))
		}
		return n
	}
	c := Config{Postgres: true, URL: raw}
	c.PoolMax = int(number("KEPT_DB_POOL_MAX", "a whole number", 10, 1, 500))
	c.StatementTimeoutMs = number("KEPT_DB_STATEMENT_TIMEOUT_MS", "a whole number of milliseconds", 30_000, 0, dayMs)
	c.TransactionTimeoutMs = number("KEPT_DB_TRANSACTION_TIMEOUT_MS", "a whole number of milliseconds", 60_000, 0, dayMs)
	c.ApplicationName = strings.TrimSpace(getenv("KEPT_DB_APPLICATION_NAME"))
	if c.ApplicationName == "" {
		c.ApplicationName = "kept"
	} else if !appName.MatchString(c.ApplicationName) {
		problems = append(problems, "KEPT_DB_APPLICATION_NAME: must be 1-63 characters of A-Za-z0-9_.:@/-")
	}
	switch v := strings.TrimSpace(getenv("KEPT_DB_PREPARE")); v {
	case "", "true":
		c.Prepare = true
	case "false":
	default:
		problems = append(problems, `KEPT_DB_PREPARE: Invalid option: expected one of "true"|"false"`)
	}
	if len(problems) > 0 {
		return invalid(strings.Join(problems, "; "))
	}
	return c, nil
}
