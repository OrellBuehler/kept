package mcp

import (
	"slices"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/budgets"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/externalapi"
	"github.com/OrellBuehler/kept/server/internal/forecast"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/goals"
	"github.com/OrellBuehler/kept/server/internal/holdings"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/quantity"
	"github.com/OrellBuehler/kept/server/internal/tax"
)

const maxForecastItems = 200

func balanceOut(b tax.Balance, currency string) jsonx.Object {
	var remaining, note any
	if b.Basis == "payments" {
		note = "Based on your payments. The tax office's statement is not entered yet."
	} else {
		remaining = decimalOrNil(b.Remaining, currency)
	}
	return object("paidByMe", decimal(b.PaidByMe, currency), "creditedByOffice", decimal(b.CreditedByOffice, currency),
		"difference", decimal(b.Difference, currency), "assessedTotal", decimalOrNil(b.AssessedTotal, currency),
		"remaining", remaining, "basis", b.Basis, "note", note, "outcome", b.Outcome,
		"amountDue", decimal(b.AmountDue, currency), "refundExpected", decimal(b.RefundExpected, currency))
}

func init() {
	handlers["list_savings_goals"] = func(c *toolContext, _ arguments) (any, error) {
		// Computed over all goals first: they share balances.
		all, err := goals.ListGoals(c.ctx, c.userID, c.today)
		if err != nil {
			return nil, err
		}
		all = slices.DeleteFunc(all, func(g goals.View) bool { return !c.grant.Visibility.AccountAllowed(g.AccountID) })
		named := c.holds("accounts:read")
		return object("asOf", c.today, "items", each(all, func(g goals.View) jsonx.Object {
			return object("id", g.ID, "name", g.Name, "accountId", g.AccountID, "accountName", when(named, g.AccountName),
				"accountArchived", g.AccountArchived, "currency", g.Currency, "target", decimal(g.Target, g.Currency), "targetDate", g.TargetDate,
				"saved", decimal(g.Saved, g.Currency), "remaining", decimal(g.Remaining, g.Currency), "percent", g.Percent,
				"status", g.Status, "monthsLeft", g.MonthsLeft, "monthly", decimalOrNil(g.Monthly, g.Currency))
		})), nil
	}

	handlers["get_budgets"] = func(c *toolContext, args arguments) (any, error) {
		month := c.today[:7]
		if args.has("month") {
			month = args.text("month")
		}
		report, err := budgets.BudgetReport(c.ctx, c.userID, month, "")
		if err != nil {
			return nil, err
		}
		// Category names belong to categories:read; the ids stay.
		named := c.holds("categories:read")
		label := func(parent *string, name string) any {
			if parent != nil && *parent != "" {
				name = *parent + " / " + name
			}
			return when(named, name)
		}
		section := func(s budgets.Section, currency string) jsonx.Object {
			return object("totalBudget", decimal(s.TotalBudget, currency), "totalSpent", decimal(s.TotalSpent, currency),
				"budgets", each(s.Rows, func(r budgets.BudgetRow) jsonx.Object {
					return object("categoryId", r.CategoryID, "category", label(r.ParentName, r.CategoryName), "budget", decimal(r.Budget, currency),
						"spent", decimal(r.Spent, currency), "remaining", decimal(r.Remaining, currency), "over", r.Over)
				}))
		}
		return object("month", report.Month, "currencies", each(report.Currencies, func(x budgets.CurrencyBudgetReport) jsonx.Object {
			out := append(object("currency", x.Currency), section(x.Section, x.Currency)...)
			if len(x.Yearly.Rows) > 0 {
				out = append(out, object("yearly", section(x.Yearly, x.Currency))...)
			}
			return append(out, object(
				"unbudgeted", each(x.Unbudgeted, func(u budgets.UnbudgetedRow) jsonx.Object {
					return object("categoryId", u.CategoryID, "category", label(u.ParentName, u.CategoryName), "spent", decimal(u.Spent, x.Currency))
				}))...)
		})), nil
	}

	handlers["list_recurring_payments"] = func(c *toolContext, args arguments) (any, error) {
		query := map[string]any{"limit": strconv.Itoa(args.limit())}
		for _, k := range []string{"cursor", "status"} {
			if args.has(k) {
				query[k] = args.text(k)
			}
		}
		p := form.ParseJSON(query)
		q := externalapi.ParseRecurringQuery(p)
		if err := parsedQuery(p); err != nil {
			return nil, err
		}
		page, err := externalapi.ListRecurring(c.ctx, c.userID, &c.grant.Visibility, q)
		if err != nil {
			return nil, err
		}
		return object("items", each(page.Items, func(s externalapi.RecurringSeries) jsonx.Object {
			return object("id", s.ID, "status", s.Status, "name", s.Name, "cadence", s.Cadence, "currency", s.Currency,
				"amount", decimal(s.Amount, s.Currency), "monthlyCost", decimal(s.MonthlyCost, s.Currency), "annualCost", decimal(s.AnnualCost, s.Currency),
				"firstDate", s.FirstDate, "lastDate", s.LastDate, "lastAmount", decimal(s.LastAmount, s.Currency),
				"occurrences", s.Occurrences, "nextExpected", s.NextExpected, "overdue", s.Overdue, "accountClosed", s.AccountClosed)
		}), "nextCursor", page.NextCursor), nil
	}

	handlers["get_forecast"] = func(c *toolContext, args arguments) (any, error) {
		days := 30
		if n := args.number("days"); n != nil {
			days = *n
		}
		f, err := forecast.Load(c.ctx, c.userID, c.today, days)
		if err != nil {
			return nil, err
		}
		items := f.Items[:min(len(f.Items), maxForecastItems)]
		// Account names belong to accounts:read, the creditor of a bill to
		// bills:read and the payee of a recurring payment to recurring:read.
		named := c.holds("accounts:read")
		shown := func(source string) bool {
			return (source != "bill" || c.holds("bills:read")) && (source != "recurring" || c.holds("recurring:read"))
		}
		return object("from", f.From, "to", f.To,
			"accounts", each(f.Accounts, func(a forecast.AccountProjection) jsonx.Object {
				var warning any
				if a.Warning != nil {
					warning = a.Warning.Date
				}
				return object("accountId", a.AccountID, "name", when(named, a.Name), "currency", a.Currency, "hasBalance", a.HasBalance,
					"startBalance", decimal(a.StartBalance, a.Currency), "endBalance", decimal(a.EndBalance, a.Currency),
					"lowest", object("date", a.Lowest.Date, "balance", decimal(a.Lowest.Balance, a.Currency)),
					"warningDate", warning, "negativeDate", a.NegativeDate)
			}),
			"items", each(items, func(i forecast.ProjectedItem) jsonx.Object {
				return object("date", i.Date, "amount", decimal(i.Amount, i.Currency), "currency", i.Currency, "accountId", i.AccountID,
					"source", i.Source, "label", when(shown(i.Source), i.Label))
			}),
			"itemsTruncated", len(f.Items) > len(items),
			"unassigned", each(f.Unassigned, func(u forecast.UnassignedTotal) jsonx.Object {
				return object("currency", u.Currency, "inflow", decimal(u.Inflow, u.Currency), "outflow", decimal(u.Outflow, u.Currency), "count", u.Count)
			}),
			"unprojectedBills", f.UnprojectedBills), nil
	}

	handlers["list_upcoming_payments"] = func(c *toolContext, args arguments) (any, error) {
		r, err := externalapi.ListUpcomingPayments(c.ctx, c.userID, c.grant,
			externalapi.UpcomingQuery{Days: args.number("days"), AccountID: args.optional("accountId")}, c.today)
		if err != nil {
			return nil, err
		}
		items := []any{}
		for _, i := range r.Items {
			items = append(items, object("date", i.Date, "amount", decimal(i.Amount, i.Currency), "currency", i.Currency, "accountId", i.AccountID,
				"accountName", i.AccountName, "source", i.Source, "label", i.Label, "ref", i.Ref))
		}
		return object("from", r.From, "to", r.To, "items", items), nil
	}

	handlers["list_planned_items"] = func(c *toolContext, _ arguments) (any, error) {
		all, err := forecast.ListPlannedItems(c.ctx, c.userID)
		if err != nil {
			return nil, err
		}
		return object("items", each(all, func(p forecast.PlannedItemView) jsonx.Object {
			return object("id", p.ID, "date", p.Date, "amount", decimal(p.Amount, p.Currency), "currency", p.Currency,
				"label", p.Label, "accountId", p.AccountID)
		})), nil
	}

	handlers["get_investments"] = func(c *toolContext, _ arguments) (any, error) {
		o, err := holdings.InvestmentsOverview(c.ctx, c.userID, c.today, c.grant.Visibility)
		if err != nil {
			return nil, err
		}
		named := c.holds("accounts:read")
		fixed := func(v int64) string { return quantity.Format(v, 0) }
		return object("asOf", c.today,
			"totals", each(o.Totals, func(t holdings.CurrencyTotal) jsonx.Object {
				return object("currency", t.Currency, "value", decimal(t.Value, t.Currency), "cost", decimal(t.Cost, t.Currency),
					"gain", decimal(t.Gain, t.Currency), "estimated", t.Estimated)
			}),
			"securities", each(o.Securities, func(g *holdings.SecurityGroup) jsonx.Object {
				return object("securityId", g.SecurityID, "name", g.Name, "priceCurrency", g.Currency, "quantity", fixed(g.Quantity),
					"price", fixed(g.Price), "priceDate", g.PriceDate,
					"positions", each(g.Positions, func(p holdings.AccountPosition) jsonx.Object {
						return object("accountId", p.AccountID, "accountName", when(named, p.AccountName), "accountCurrency", p.AccountCurrency,
							"quantity", fixed(p.Quantity), "value", decimal(p.Value, p.AccountCurrency), "cost", decimal(p.Cost, p.AccountCurrency),
							"gain", decimal(p.Gain, p.AccountCurrency), "estimated", p.Estimated)
					}))
			})), nil
	}

	handlers["get_pillar3a"] = func(c *toolContext, _ arguments) (any, error) {
		o, err := holdings.Pillar3aOverview(c.ctx, c.userID, c.today)
		if err != nil {
			return nil, err
		}
		named := c.holds("accounts:read")
		chf := func(v int64) string { return decimal(v, "CHF") }
		optional := func(v *int64) any { return decimalOrNil(v, "CHF") }
		return object("asOf", o.Today, "currency", "CHF",
			"years", each(o.Years, func(y holdings.Pillar3aYear) jsonx.Object {
				return object("year", y.Year, "deduction", y.Deduction, "limit", chf(y.Limit), "limitUnconfirmed", y.LimitUnconfirmed,
					"ordinary", chf(y.Ordinary), "buyIn", chf(y.BuyIn), "gap", chf(y.Gap), "overLimit", chf(y.OverLimit), "buyInEligible", y.BuyInEligible)
			}),
			"portfolios", each(o.Portfolios, func(p holdings.Pillar3aPortfolio) jsonx.Object {
				// Hundredths of a percent have the two decimals of CHF.
				return object("portfolioId", p.PortfolioID, "accountId", p.AccountID, "accountName", when(named, p.AccountName), "name", p.Name,
					"archived", p.Archived, "closedOn", p.ClosedOn, "latestValue", optional(p.LatestValue), "latestValueDate", p.LatestValueDate,
					"contributed", chf(p.Contributed), "gain", optional(p.Gain), "reportedGain", optional(p.ReportedGain), "returnPercent", optional(p.ReturnBps))
			}),
			"totals", object("value", chf(o.Totals.Value), "contributed", chf(o.Totals.Contributed), "gain", chf(o.Totals.Gain),
				"accountsValue", chf(o.Totals.AccountsValue)),
			"ageBenefitDrawn", o.AgeBenefitDrawn), nil
	}

	handlers["list_tax_years"] = func(c *toolContext, _ arguments) (any, error) {
		all, err := tax.ListTaxYears(c.ctx, c.userID)
		if err != nil {
			return nil, err
		}
		return object("items", each(all, func(y tax.YearSummary) jsonx.Object {
			return object("year", y.Year, "authority", y.Authority, "currency", y.Currency, "balance", balanceOut(y.Balance, y.Currency),
				"discrepancies", y.Discrepancies, "reconciled", y.Reconciled)
		})), nil
	}

	handlers["get_tax_year"] = func(c *toolContext, args arguments) (any, error) {
		year := args.number("year")
		r, err := tax.ReconcileYear(c.ctx, c.userID, int64(*year), tax.MatchOptions{})
		if err != nil {
			return nil, err
		}
		if r == nil {
			return nil, errs.New(errs.NotFoundCode, "Tax year not found.")
		}
		cur := r.Year.Currency
		// The payment's counterparty belongs to transactions:read.
		payments := c.holds("transactions:read")
		return object("year", r.Year.Year, "authority", r.Year.Authority, "currency", cur,
			"assessedTotal", decimalOrNil(r.Year.AssessedTotal, cur), "balance", balanceOut(r.Balance, cur),
			"counts", r.Counts, "reconciled", r.Reconciled,
			"rows", each(r.Rows, func(row tax.Row) jsonx.Object {
				var payment, office any
				if m := row.Mine; m != nil {
					payment = object("paymentId", m.TransactionID, "amount", decimal(m.Amount, cur), "counterparty", when(payments, m.Label), "via", m.Via)
				}
				if o := row.Office; o != nil {
					office = object("amount", decimal(o.Amount, cur), "description", o.Description)
				}
				return object("kind", row.Kind, "date", row.Date, "difference", decimal(row.Difference, cur), "payment", payment, "taxOffice", office)
			})), nil
	}
}
