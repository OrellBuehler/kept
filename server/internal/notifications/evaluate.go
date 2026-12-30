package notifications

import (
	"fmt"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/money"
)

type BillFact struct {
	ID            string  `json:"id"`
	CreditorName  *string `json:"creditorName"`
	InvoiceNumber *string `json:"invoiceNumber"`
	Kind          string  `json:"kind"`
	Status        string  `json:"status"`
	Remaining     *int64  `json:"remaining"`
	Currency      string  `json:"currency"`
	DueDate       *string `json:"dueDate"`
	DueInDays     *int    `json:"dueInDays"`
	Overdue       bool    `json:"overdue"`
}

type BudgetFact struct {
	BudgetID     string `json:"budgetId"`
	CategoryName string `json:"categoryName"`
	Budget       int64  `json:"budget"`
	Spent        int64  `json:"spent"`
	Currency     string `json:"currency"`
	// Yearly: Budget and Spent are of the year of Facts.Month, not of the month.
	Yearly bool `json:"yearly"`
}

type AccountFact struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// LastImportDate is the local date of the last import or of the day the user
	// confirmed there was nothing new to import, whichever is later.
	LastImportDate string `json:"lastImportDate"`
}

// LowBalanceFact is an account the forecast takes below zero, or below the limit set for it.
type LowBalanceFact struct {
	AccountID string `json:"accountId"`
	Name      string `json:"name"`
	Currency  string `json:"currency"`
	// Date is the first day below the limit.
	Date     string `json:"date"`
	Balance  int64  `json:"balance"`
	Negative bool   `json:"negative"`
	// Already: the balance is below the limit today.
	Already bool `json:"already"`
}

type Pillar3aFact struct {
	Year int `json:"year"`
	// Left is still to be paid in to use the year's limit.
	Left int64 `json:"left"`
}

// CancelFact is a recurring payment that can be cancelled until a date the user entered.
type CancelFact struct {
	SeriesID string `json:"seriesId"`
	Name     string `json:"name"`
	CancelBy string `json:"cancelBy"`
	InDays   int    `json:"inDays"`
}

type Facts struct {
	// Today is the local date, YYYY-MM-DD.
	Today string `json:"today"`
	// Month is the one the budgets are evaluated for, YYYY-MM.
	Month       string           `json:"month"`
	Bills       []BillFact       `json:"bills"`
	Budgets     []BudgetFact     `json:"budgets"`
	Accounts    []AccountFact    `json:"accounts"`
	LowBalances []LowBalanceFact `json:"lowBalances"`
	// Pillar3a is nil when there is nothing to say, and outside December.
	Pillar3a *Pillar3aFact `json:"pillar3a"`
	// Cancellations are due within the days of the settings.
	Cancellations []CancelFact `json:"cancellations"`
}

const pillar3aCurrency = "CHF"

func billLabel(b BillFact) string {
	who := "A bill"
	if b.InvoiceNumber != nil {
		who = *b.InvoiceNumber
	}
	if b.CreditorName != nil {
		who = *b.CreditorName
	}
	if b.Remaining == nil {
		return who
	}
	return who + " (" + money.Format(*b.Remaining, b.Currency) + ")"
}

func days(n int) string {
	if n == 1 {
		return "1 day"
	}
	return fmt.Sprintf("%d days", n)
}

// EvaluateTriggers says which notifications the facts warrant. Telling each only
// once happens elsewhere, by Key.
func EvaluateTriggers(settings TriggerSettings, facts Facts) []Event {
	events := []Event{}
	add := func(key, title, body string) { events = append(events, Event{key, title, body}) }

	for _, b := range facts.Bills {
		open := b.Kind == "invoice" && (b.Status == "open" || b.Status == "partially_paid")
		if !open || b.DueDate == nil || b.DueInDays == nil {
			continue
		}
		due, in := *b.DueDate, *b.DueInDays
		if settings.BillOverdueEnabled && b.Overdue {
			add("bill-overdue:"+b.ID+":"+due, "Bill overdue", fmt.Sprintf("%s was due on %s (%s ago).", billLabel(b), due, days(-in)))
		} else if settings.BillDueEnabled && !b.Overdue && in >= 0 && int64(in) <= settings.BillDueDays {
			when := "today"
			if in != 0 {
				when = "in " + days(in)
			}
			add("bill-due:"+b.ID+":"+due, "Bill due soon", fmt.Sprintf("%s is due %s (%s).", billLabel(b), when, due))
		}
	}

	if settings.BudgetEnabled {
		for _, r := range facts.Budgets {
			if float64(r.Spent)*100 < float64(r.Budget)*float64(settings.BudgetPercent) {
				continue
			}
			period := facts.Month
			if r.Yearly {
				period = facts.Month[:4]
			}
			title := "Budget nearly used"
			if r.Spent > r.Budget {
				title = "Budget exceeded"
			}
			add(fmt.Sprintf("budget:%s:%s:%d", r.BudgetID, period, settings.BudgetPercent), title,
				fmt.Sprintf("%s: %s of %s spent in %s.", r.CategoryName, money.Format(r.Spent, r.Currency), money.Format(r.Budget, r.Currency), period))
		}
	}

	if settings.StaleImportEnabled {
		for _, a := range facts.Accounts {
			n := dates.Between(a.LastImportDate, facts.Today)
			if int64(n) < settings.StaleImportDays {
				continue
			}
			add("stale-import:"+a.ID+":"+a.LastImportDate, "Account not imported",
				fmt.Sprintf("%s was last imported %s ago (%s).", a.Name, days(n), a.LastImportDate))
		}
	}

	if settings.LowBalanceEnabled {
		for _, a := range facts.LowBalances {
			limit := "your limit"
			if a.Negative {
				limit = "zero"
			}
			what := "drops below " + limit + " on " + a.Date
			if a.Already {
				what = "is below " + limit + " today"
			}
			// By month, so a date that moves by a few days is not told again.
			add("low-balance:"+a.AccountID+":"+a.Date[:min(7, len(a.Date))], "Account runs low",
				fmt.Sprintf("%s %s (%s).", a.Name, what, money.Format(a.Balance, a.Currency)))
		}
	}

	if settings.Pillar3aEnabled && facts.Pillar3a != nil {
		p := facts.Pillar3a
		add(fmt.Sprintf("pillar3a:%d", p.Year), "Pillar 3a",
			fmt.Sprintf("%s can still be paid into pillar 3a for %d. It must arrive by 31 December.", money.Format(p.Left, pillar3aCurrency), p.Year))
	}

	if settings.CancelByEnabled {
		for _, c := range facts.Cancellations {
			key := "cancel-by:" + c.SeriesID + ":" + c.CancelBy
			title, when := "Cancellation deadline", "in "+days(c.InDays)
			// Missing the date can cost another year, so the end is told on its own.
			if c.InDays <= 1 {
				key, title, when = key+":last", "Last chance to cancel", "tomorrow"
			}
			if c.InDays == 0 {
				when = "today"
			}
			add(key, title, fmt.Sprintf("Cancel %s by %s (%s).", c.Name, c.CancelBy, when))
		}
	}
	return events
}

// Digest makes one message of a run's events, so a first run over old data does
// not flood the channel; nil without events.
func Digest(events []Event) *Message {
	switch len(events) {
	case 0:
		return nil
	case 1:
		return &Message{events[0].Title, events[0].Body}
	}
	lines := make([]string, len(events))
	for i, e := range events {
		lines[i] = e.Title + ": " + e.Body
	}
	return &Message{fmt.Sprintf("Kept: %d notifications", len(events)), strings.Join(lines, "\n")}
}
