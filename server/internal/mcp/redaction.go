package mcp

import (
	"slices"

	"github.com/OrellBuehler/kept/server/internal/externalapi"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

var hide, hideAll = externalapi.Hide, externalapi.HideAll

type rules = []externalapi.Rule

// paymentRules are those of the shape paymentOut gives a payment.
func paymentRules(p string) rules {
	return rules{
		hide(p+"amount", "amounts"), hide(p+"counterpartyName", "counterparties"),
		hide(p+"description", "descriptions"), hide(p+"note", "notes"),
		hide(p+"splits[].amount", "amounts"), hide(p+"splits[].note", "notes"),
	}
}

// Entries whose summary names a creditor, an invoice number or a counterparty.
func namesSomeone(h jsonx.Object) bool {
	kind, _ := h.Get("entityType").(string)
	return slices.Contains([]string{"bill", "allocation", "match_dismissal", "transaction"}, kind)
}

// redactions are what a tool's answer holds that belongs to a group. A tool
// without an entry is refused when anything is hidden.
var redactions = externalapi.Redactions{
	"whoami": {},

	"list_bills": externalapi.BillRules("items[]."),
	"get_bill": append(externalapi.BillRules(""),
		hide("allocations[].amount", "amounts"), hide("allocations[].counterpartyName", "counterparties")),
	"create_bill":        externalapi.BillRules(""),
	"update_bill":        externalapi.BillRules(""),
	"set_bill_cancelled": externalapi.BillRules(""),
	"delete_bill":        {},

	"list_match_suggestions": {
		hide("items[].amount", "amounts"),
		hide("items[].bill.creditorName", "counterparties"),
		hide("items[].bill.invoiceNumber", "account_numbers"),
		hide("items[].bill.amount", "amounts"),
		hide("items[].payment.amount", "amounts"),
		hide("items[].payment.counterpartyName", "counterparties"),
		hide("items[].payment.description", "descriptions"),
		// Which rule found a pair (a reference, an IBAN) says what the pair shares.
		hide("items[].rule", "account_numbers|amounts"),
	},
	"list_payment_candidates": append(paymentRules("items[]."),
		hide("items[].unallocated", "amounts"), hide("items[].suggestedAmount", "amounts")),
	"allocate_payment":   {},
	"remove_allocation":  {},
	"dismiss_suggestion": {},
	"run_auto_match":     {},

	"list_transactions":   paymentRules("items[]."),
	"get_transaction":     paymentRules(""),
	"update_transaction":  paymentRules(""),
	"update_transactions": {},

	"list_accounts": {},
	"get_balances": append(hideAll("accounts[].", "amounts", "balance", "cashBalance", "holdingsValue"),
		hide("totals[].balance", "amounts")),
	"get_net_worth": {hide("series[].points[].amount", "amounts")},

	"list_categories": {},
	"list_category_rules": {
		hide("items[].counterpartyContains", "counterparties"),
		hide("items[].descriptionContains", "descriptions"),
		hide("items[].matchesIban", "account_numbers"),
	},
	"create_category":      {},
	"update_category":      {},
	"delete_category":      {},
	"create_category_rule": {},
	"update_category_rule": {},
	"delete_category_rule": {},
	"apply_category_rules": {},

	"get_budgets": slices.Concat(
		hideAll("currencies[].", "amounts", "totalBudget", "totalSpent"),
		hideAll("currencies[].budgets[].", "amounts", "budget", "spent", "remaining", "over"),
		hideAll("currencies[].yearly.", "amounts", "totalBudget", "totalSpent"),
		hideAll("currencies[].yearly.budgets[].", "amounts", "budget", "spent", "remaining", "over"),
		rules{hide("currencies[].unbudgeted[].spent", "amounts")},
	),
	"list_savings_goals": append(hideAll("items[].", "amounts", "target", "saved", "remaining", "percent", "status", "monthsLeft", "monthly"),
		hide("items[].name", "notes")),
	"list_recurring_payments": append(rules{hide("items[].name", "counterparties|descriptions")},
		hideAll("items[].", "amounts", "amount", "monthlyCost", "annualCost", "lastAmount")...),
	"get_forecast": slices.Concat(
		hideAll("accounts[].", "amounts", "startBalance", "endBalance", "lowest", "warningDate", "negativeDate"),
		rules{hide("items[].amount", "amounts")},
		externalapi.ForecastLabelRules("items[]."),
		hideAll("unassigned[].", "amounts", "inflow", "outflow"),
	),
	"list_upcoming_payments": append(rules{hide("items[].amount", "amounts")}, externalapi.ForecastLabelRules("items[].")...),
	"list_planned_items":     {hide("items[].amount", "amounts"), hide("items[].label", "notes")},
	"get_investments": slices.Concat(
		hideAll("totals[].", "amounts", "value", "cost", "gain"),
		rules{hide("securities[].price", "amounts")},
		hideAll("securities[].positions[].", "amounts", "value", "cost", "gain"),
	),
	"get_pillar3a": slices.Concat(
		hideAll("years[].", "amounts", "limit", "ordinary", "buyIn", "gap", "overLimit"),
		hideAll("portfolios[].", "amounts", "latestValue", "contributed", "gain", "reportedGain", "returnPercent"),
		rules{hide("totals", "amounts")},
	),
	"list_tax_years": {hide("items[].balance", "amounts"), hide("items[].authority", "counterparties")},
	"get_tax_year": {
		hide("authority", "counterparties"),
		hide("assessedTotal", "amounts"),
		hide("balance", "amounts"),
		hide("rows[].difference", "amounts"),
		hide("rows[].payment.amount", "amounts"),
		hide("rows[].payment.counterparty", "counterparties"),
		hide("rows[].taxOffice.amount", "amounts"),
		hide("rows[].taxOffice.description", "descriptions"),
	},

	"list_changes":   {externalapi.HideWhen("items[].summary", "counterparties|account_numbers", namesSomeone)},
	"revert_change":  {},
	"revert_changes": {},
}
