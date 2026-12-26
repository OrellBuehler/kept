package calendar

import (
	"context"
	"net/url"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/preferences"
)

type FeedOptions struct {
	UserID      string `json:"userId"`
	ShowAmounts bool   `json:"showAmounts"`
	// Origin is the public address of this instance, for the links to bills.
	Origin string `json:"origin"`
}

func toEvent(bill bills.WithStatus, origin, locale string, showAmounts bool) Event {
	link := origin + "/bills/" + url.PathEscape(bill.ID)
	creditor := ""
	if bill.CreditorName != nil {
		creditor = js.Trim(*bill.CreditorName)
	}
	if creditor == "" {
		creditor = "a bill"
	}
	summary := "Pay " + creditor
	if showAmounts && bill.Remaining != nil {
		summary += " · " + money.FormatIn(*bill.Remaining, bill.Currency, locale)
	}
	// Never the IBAN or payment reference: calendars are copied to third parties.
	description := []string{}
	if bill.InvoiceNumber != nil && *bill.InvoiceNumber != "" {
		description = append(description, "Invoice number: "+*bill.InvoiceNumber)
	}
	description = append(description, "Open in Kept: "+link)
	return Event{
		UID: "bill-" + bill.ID + "@kept", UpdatedAt: bill.UpdatedAt, Date: *bill.DueDate,
		Summary: summary, Description: strings.Join(description, "\n"), URL: link,
	}
}

// Feed is the calendar of one user's bills that are still to pay.
func Feed(ctx context.Context, o FeedOptions) (string, error) {
	views, err := bills.Views(ctx, o.UserID, bills.TodayLocal(clock.Now()))
	if err != nil {
		return "", err
	}
	prefs, err := preferences.Get(ctx, o.UserID)
	if err != nil {
		return "", err
	}
	events := []Event{}
	for _, bill := range bills.OpenDue(views) {
		events = append(events, toEvent(bill, o.Origin, prefs.Locale, o.ShowAmounts))
	}
	return Build("Kept", events), nil
}
