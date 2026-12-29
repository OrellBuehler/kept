// Package reminders collects what is worth a notification: for the hourly
// server-side run and for the devices that poll.
package reminders

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/notifications"
)

// Query is what the device wants to be reminded of. The settings live on the
// device (they are about its notifications, not the server's channels); a
// parameter that is left out switches that reminder off.
type Query struct {
	// BillDueDays: remind this many days before a bill is due.
	BillDueDays *int64  `json:"billDueDays"`
	BillOverdue *string `json:"billOverdue"`
	// BudgetPercent: remind when a budget is used to this percentage.
	BudgetPercent *int64 `json:"budgetPercent"`
	// StaleImportDays: remind when an account saw no import for this many days.
	StaleImportDays *int64 `json:"staleImportDays"`
	// LowBalance: remind when the forecast takes an account below zero or its limit.
	LowBalance *string `json:"lowBalance"`
	// Pillar3a: remind in December when the pillar 3a limit is not used up.
	Pillar3a *string `json:"pillar3a"`
	// CancelByDays: remind this many days before a recurring payment can no longer be cancelled.
	CancelByDays *int64 `json:"cancelByDays"`
}

var wholeNumber = regexp.MustCompile(`^\d{1,3}$`)

func number(p *form.Parser, name string, lo, hi int64) *int64 {
	return form.ConvertPtr(p.Maybe(name).Match(wholeNumber, "Use a whole number."), func(s string) (int64, string) {
		n, _ := strconv.ParseInt(s, 10, 64)
		if n > hi {
			return 0, "Too big: expected number to be <=" + strconv.FormatInt(hi, 10)
		}
		if n < lo {
			return 0, "Too small: expected number to be >=" + strconv.FormatInt(lo, 10)
		}
		return n, ""
	})
}

func ParseQuery(p *form.Parser) Query {
	flag := func(name string) *string { return p.Maybe(name).OneOf([]string{"true", "false"}).Ptr() }
	return Query{
		BillDueDays:     number(p, "billDueDays", 0, 60),
		BillOverdue:     flag("billOverdue"),
		BudgetPercent:   number(p, "budgetPercent", 1, 500),
		StaleImportDays: number(p, "staleImportDays", 1, 365),
		LowBalance:      flag("lowBalance"),
		Pillar3a:        flag("pillar3a"),
		CancelByDays:    number(p, "cancelByDays", 1, 90),
	}
}

type Bill struct {
	ID            string  `json:"id"`
	CreditorName  *string `json:"creditorName"`
	InvoiceNumber *string `json:"invoiceNumber"`
	// Remaining is the minor units still to pay, or nil when the bill has no amount.
	Remaining *int64 `json:"remaining"`
	Currency  string `json:"currency"`
	DueDate   string `json:"dueDate"`
	// CreditorIBAN is for the device's "Copy IBAN"; never part of a notification's text.
	CreditorIBAN *string `json:"creditorIban"`
}

type Event struct {
	// Key is stable: show each key once.
	Key   string `json:"key"`
	Title string `json:"title"`
	Body  string `json:"body"`
	Kind  string `json:"kind"`
}

type Reminders struct {
	// Today is the local date of the server, YYYY-MM-DD.
	Today string `json:"today"`
	// Events are what is worth a notification right now.
	Events []Event `json:"events"`
	// Bills are the open bills with a due date, for notifications the device schedules ahead.
	Bills []Bill `json:"bills"`
}

// Get is the reminders of a user at now (the current time when 0).
func Get(ctx context.Context, userID string, q Query, now db.Instant) (*Reminders, error) {
	is := func(v *string) bool { return v != nil && *v == "true" }
	or := func(v *int64, fallback int64) int64 {
		if v == nil {
			return fallback
		}
		return *v
	}
	settings := notifications.TriggerSettings{
		BillDueEnabled: q.BillDueDays != nil, BillDueDays: or(q.BillDueDays, 0),
		BillOverdueEnabled: is(q.BillOverdue),
		BudgetEnabled:      q.BudgetPercent != nil, BudgetPercent: or(q.BudgetPercent, 100),
		StaleImportEnabled: q.StaleImportDays != nil, StaleImportDays: or(q.StaleImportDays, 14),
		LowBalanceEnabled: is(q.LowBalance), Pillar3aEnabled: is(q.Pillar3a),
		CancelByEnabled: q.CancelByDays != nil, CancelByDays: or(q.CancelByDays, 14),
	}
	// Bills are always read: the device schedules its own "due" notifications from them.
	gather := settings
	gather.BillDueEnabled = true
	today := clock.Today()
	if now != 0 {
		today = dates.Format(now.Time())
	}
	facts, views, err := gatherFacts(ctx, userID, gather, today)
	if err != nil {
		return nil, err
	}
	out := &Reminders{Today: today, Events: []Event{}, Bills: []Bill{}}
	for _, e := range notifications.EvaluateTriggers(settings, facts) {
		kind, _, _ := strings.Cut(e.Key, ":")
		out.Events = append(out.Events, Event{e.Key, e.Title, e.Body, kind})
	}
	for _, b := range bills.OpenDue(views) {
		out.Bills = append(out.Bills, Bill{b.ID, b.CreditorName, b.InvoiceNumber, b.Remaining, b.Currency, *b.DueDate, b.CreditorIBAN})
	}
	return out, nil
}
