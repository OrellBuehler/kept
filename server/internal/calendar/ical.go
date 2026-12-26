// Package calendar publishes a user's open bills as an iCalendar feed behind
// secret links.
package calendar

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/OrellBuehler/kept/server/internal/clock"
)

type Event struct {
	UID string `json:"uid"`
	// UpdatedAt is the DTSTAMP: not the time of the request, so unchanged data gives the same file.
	UpdatedAt int64 `json:"updatedAt"`
	// Date of the all-day event, YYYY-MM-DD.
	Date        string `json:"date"`
	Summary     string `json:"summary"`
	Description string `json:"description"`
	URL         string `json:"url"`
}

const maxLineOctets = 75

var textEscapes = strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\n", `\n`)

// EscapeText is RFC 5545 TEXT escaping; control characters other than tab and newline are dropped.
func EscapeText(value string) string {
	value = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(value)
	value = strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\t' && r != '\n' || r == 0x7f {
			return -1
		}
		return r
	}, value)
	return textEscapes.Replace(value)
}

// FoldLine folds a content line at 75 octets, between characters and never inside one.
func FoldLine(line string) string {
	var b strings.Builder
	octets := 0
	for _, r := range line {
		size := utf8.RuneLen(r)
		if octets+size > maxLineOctets {
			// The leading space of a continuation line counts towards its length.
			b.WriteString("\r\n ")
			octets = 1
		}
		b.WriteRune(r)
		octets += size
	}
	return b.String()
}

func basicDate(t time.Time) string { return t.Format("20060102") }

func eventLines(e Event) []string {
	day, err := time.Parse(time.DateOnly, e.Date)
	if err != nil {
		day = time.Time{}
	}
	return []string{
		"BEGIN:VEVENT",
		"UID:" + e.UID,
		"DTSTAMP:" + clock.Instant(e.UpdatedAt).Time().UTC().Format("20060102T150405Z"),
		"DTSTART;VALUE=DATE:" + basicDate(day),
		"DTEND;VALUE=DATE:" + basicDate(day.AddDate(0, 0, 1)),
		"SUMMARY:" + EscapeText(e.Summary),
		"DESCRIPTION:" + EscapeText(e.Description),
		"URL:" + e.URL,
		"TRANSP:TRANSPARENT",
		"CLASS:PRIVATE",
		"END:VEVENT",
	}
}

func Build(name string, events []Event) string {
	lines := []string{
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"PRODID:-//Kept//Kept//EN",
		"CALSCALE:GREGORIAN",
		"METHOD:PUBLISH",
		"NAME:" + EscapeText(name),
		"X-WR-CALNAME:" + EscapeText(name),
		"REFRESH-INTERVAL;VALUE=DURATION:PT6H",
		"X-PUBLISHED-TTL:PT6H",
	}
	for _, e := range events {
		lines = append(lines, eventLines(e)...)
	}
	lines = append(lines, "END:VCALENDAR")
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(FoldLine(l) + "\r\n")
	}
	return b.String()
}
