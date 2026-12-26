package mcp

import (
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/dashboard"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/externalapi"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

const maxNetWorthYears = 10

func listQuery(args arguments) (externalapi.Paging, error) {
	query := map[string]any{"limit": strconv.Itoa(args.limit())}
	if args.has("cursor") {
		query["cursor"] = args.text("cursor")
	}
	p := form.ParseJSON(query)
	q := externalapi.ParseListQuery(p)
	return q, parsedQuery(p)
}

func init() {
	handlers["list_accounts"] = func(c *toolContext, args arguments) (any, error) {
		q, err := listQuery(args)
		if err != nil {
			return nil, err
		}
		page, err := externalapi.ListAccounts(c.ctx, c.userID, &c.grant.Visibility, q)
		if err != nil {
			return nil, err
		}
		return object("items", each(page.Items, func(a externalapi.Account) jsonx.Object {
			return object("id", a.ID, "name", a.Name, "currency", a.Currency, "type", a.Type, "archived", a.Archived)
		}), "nextCursor", page.NextCursor), nil
	}

	handlers["get_balances"] = func(c *toolContext, _ arguments) (any, error) {
		all, err := dashboard.AccountBalances(c.ctx, c.userID, c.today)
		if err != nil {
			return nil, err
		}
		rows := all[:0:0]
		for _, a := range all {
			if c.grant.Visibility.AccountAllowed(a.ID) {
				rows = append(rows, a)
			}
		}
		// An account's name and type belong to accounts:read.
		labelled := c.holds("accounts:read")
		return object("asOf", c.today,
			"accounts", each(rows, func(a dashboard.AccountBalance) jsonx.Object {
				var holdings any
				if a.Holdings != nil {
					holdings = decimal(a.Holdings.Value, a.Currency)
				}
				return object("id", a.ID, "name", when(labelled, a.Name), "type", when(labelled, a.Type), "currency", a.Currency,
					"balance", decimal(a.Balance, a.Currency), "cashBalance", decimal(a.CashBalance, a.Currency), "holdingsValue", holdings,
					"lastBookingDate", a.LastBookingDate, "stale", a.Stale, "noData", a.NoData)
			}),
			"totals", each(dashboard.BalanceTotals(rows), func(t dashboard.CurrencyTotal) jsonx.Object {
				return object("currency", t.Currency, "balance", decimal(t.Balance, t.Currency), "accountCount", t.AccountCount)
			})), nil
	}

	handlers["get_net_worth"] = func(c *toolContext, args arguments) (any, error) {
		to, from, step := c.today, "", "month"
		if args.has("to") {
			to = args.text("to")
		}
		if args.has("from") {
			from = args.text("from")
		} else {
			from = dates.AddMonths(to, -12)
		}
		if args.has("step") {
			step = args.text("step")
		}
		if from > to {
			return nil, errs.New(errs.Invalid, "from must not be after to.")
		}
		if from < dates.AddMonths(to, -12*maxNetWorthYears) {
			return nil, errs.New(errs.Invalid, "The range may span at most "+strconv.Itoa(maxNetWorthYears)+" years.")
		}
		series, err := dashboard.NetWorthSeries(c.ctx, c.userID, dashboard.NetWorthOptions{From: from, To: to, Step: step, Today: c.today})
		if err != nil {
			return nil, err
		}
		return object("series", each(series, func(s dashboard.NetWorthCurrencySeries) jsonx.Object {
			return object("currency", s.Currency, "points", each(s.Points, func(p dashboard.NetWorthPoint) jsonx.Object {
				return object("date", p.Date, "amount", decimal(p.Amount, s.Currency))
			}))
		})), nil
	}
}
