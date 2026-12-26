package externalapi

import (
	"context"
	"regexp"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/forecast"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/ledger"
)

type UpcomingPayments struct {
	From  string                     `json:"from"`
	To    string                     `json:"to"`
	Items []forecast.UpcomingPayment `json:"items"`
}

type UpcomingQuery struct {
	Days      *int    `json:"days"`
	AccountID *string `json:"accountId"`
}

var digits3 = regexp.MustCompile(`^\d{1,3}$`)

func ParseUpcomingQuery(p *form.Parser) UpcomingQuery {
	return UpcomingQuery{
		Days:      wholeParam(p, "days", digits3, ledger.MaxUpcomingDays),
		AccountID: p.Maybe("accountId").Min(1).Max(64).Ptr(),
	}
}

// ListUpcomingPayments is the payments expected from today on, soonest first.
// Bills are only listed with the bills:read permission, recurring payments with
// recurring:read, account names with accounts:read; the grant's account
// restriction narrows the list (a token with one cannot hold forecast:read, so
// this is a second line of defence). today is "" for the current day.
func ListUpcomingPayments(ctx context.Context, userID string, grant *auth.Grant, q UpcomingQuery, today string) (UpcomingPayments, error) {
	if today == "" {
		today = clock.Today()
	}
	days := ledger.DefaultUpcomingDays
	if q.Days != nil {
		days = *q.Days
	}
	sources := []string{"planned"}
	if grant.HasScope("bills:read") {
		sources = append(sources, "bill")
	}
	if grant.HasScope("recurring:read") {
		sources = append(sources, "recurring")
	}
	opts := forecast.UpcomingOptions{Today: today, Days: &days, Visibility: &grant.Visibility, Sources: sources}
	if q.AccountID != nil {
		opts.AccountIDs = []string{*q.AccountID}
	}
	items, err := forecast.Upcoming(ctx, userID, opts)
	if err != nil {
		return UpcomingPayments{}, err
	}
	if !grant.HasScope("accounts:read") {
		for i := range items {
			items[i].AccountName = nil
		}
	}
	return UpcomingPayments{today, dates.AddDays(today, days), items}, nil
}
