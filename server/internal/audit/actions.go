package audit

import (
	"slices"
	"strings"
)

// What an action does to its entity; a revert undoes it by the inverse.
const (
	Create = "create"
	Update = "update"
	Delete = "delete"
	Other  = "other"
)

var Ops = []string{Create, Update, Delete, Other}

// Action is a recorded change and what it does. The entity type is the part of
// the name before the dot. An Other action is history only, never revertible.
type Action struct{ Name, Op string }

// Actions lists every action the log records.
var Actions = []Action{
	{"bill.create", Create},
	{"bill.update", Update},
	{"bill.cancel", Update},
	{"bill.uncancel", Update},
	{"bill.delete", Delete},
	{"allocation.create", Create},
	{"allocation.auto_match", Create},
	{"allocation.delete", Delete},
	{"match_dismissal.create", Create},
	{"match_dismissal.delete", Delete},
	{"transaction.create", Create},
	{"transaction.update", Update},
	{"transaction.delete", Delete},
	{"transaction.categorize", Other},
	{"receipt.create", Create},
	{"receipt.delete", Delete},
	{"transaction.split", Other},
	{"category.create", Create},
	{"category.update", Update},
	{"category.delete", Delete},
	{"category_rule.create", Create},
	{"category_rule.update", Update},
	{"category_rule.delete", Delete},
	{"category_rule.apply", Other},
	{"account.create", Create},
	{"account.update", Update},
	{"account.archive", Update},
	{"account.unarchive", Update},
	{"account.check", Update},
	{"account.delete", Delete},
	{"institution.create", Create},
	{"institution.update", Update},
	{"institution.delete", Delete},
	{"snapshot.create", Create},
	{"snapshot.delete", Delete},
	{"budget.create", Create},
	{"budget.update", Update},
	{"budget.delete", Delete},
	{"planned_item.create", Create},
	{"planned_item.update", Update},
	{"planned_item.delete", Delete},
	{"forecast_setting.update", Update},
	{"savings_goal.create", Create},
	{"savings_goal.update", Update},
	{"savings_goal.delete", Delete},
	{"recurring_series.update", Update},
	{"tax_year.create", Create},
	{"tax_year.update", Update},
	{"tax_year.delete", Delete},
	{"tax_credit.create", Create},
	{"tax_credit.update", Update},
	{"tax_credit.delete", Delete},
	{"deduction_mapping.update", Update},
	{"preference.update", Update},
	{"import.confirm", Other},
	{"import.undo", Other},
	{"external_link.create", Create},
	{"external_link.update", Update},
	{"external_link.delete", Delete},
	{"security.create", Create},
	{"security.update", Update},
	{"security.delete", Delete},
	{"trade.create", Create},
	{"trade.update", Update},
	{"trade.delete", Delete},
	{"security_price.create", Create},
	{"security_price.update", Update},
	{"security_price.delete", Delete},
	{"market_data_setting.update", Update},
	{"portfolio.create", Create},
	{"portfolio.update", Update},
	{"portfolio.close", Update},
	{"portfolio.reopen", Update},
	{"portfolio.delete", Delete},
	{"portfolio_value.create", Create},
	{"portfolio_value.update", Update},
	{"portfolio_value.delete", Delete},
	{"pillar3a_contribution.create", Create},
	{"pillar3a_contribution.annotate", Create},
	{"pillar3a_contribution.update", Update},
	{"pillar3a_contribution.delete", Delete},
	{"pillar3a_year.update", Update},
	{"pension_certificate.create", Create},
	{"pension_certificate.update", Update},
	{"pension_certificate.delete", Delete},
	{"pension_profile.update", Update},
	{"health_person.create", Create},
	{"health_person.update", Update},
	{"health_person.delete", Delete},
	{"health_cost.create", Create},
	{"health_cost.update", Update},
	{"health_cost.delete", Delete},
	{"notification_setting.update", Update},
	{"notification_channel.create", Create},
	{"notification_channel.update", Update},
	{"notification_channel.delete", Delete},
	{"transfer.create", Create},
	{"transfer.delete", Delete},
	{"csv_profile.create", Create},
	{"csv_profile.update", Update},
	{"csv_profile.delete", Delete},
	{"integration.create", Create},
	{"integration.update", Update},
	{"integration.delete", Delete},
	{"payment_file.create", Create},
	{"payment_file.delete", Delete},
	{"session.create", Create},
	{"session.refuse", Other},
	{"session.delete", Delete},
	{"password.update", Update},
	{"password.reset", Update},
	{"two_factor.enable", Update},
	{"two_factor.disable", Update},
	{"two_factor.renew_codes", Update},
	{"two_factor.use_code", Other},
	{"two_factor.reset", Update},
	{"passkey.create", Create},
	{"passkey.update", Update},
	{"passkey.delete", Delete},
	{"api_token.create", Create},
	{"api_token.update", Update},
	{"api_token.revoke", Delete},
	{"mcp_connection.allow", Other},
	{"mcp_connection.create", Create},
	{"mcp_connection.update", Update},
	{"mcp_connection.revoke", Delete},
	{"calendar_link.create", Create},
	{"calendar_link.update", Update},
	{"calendar_link.delete", Delete},
	{"user.create", Create},
	{"user.delete", Delete},
	{"user.reset_two_factor", Update},
	{"user.reset_password", Update},
	{"backup.create_link", Create},
	{"backup.download", Other},
	{"admin_check.fail", Other},
	{"admin_check.limit", Other},
}

// SecurityTypes are the entity types that are about signing in, keys and other
// people's accounts rather than about financial data.
var SecurityTypes = []string{"session", "password", "two_factor", "passkey", "api_token", "mcp_connection", "calendar_link", "user", "backup", "admin_check"}

// EntityTypes lists every entity type once.
var EntityTypes = func() (out []string) {
	for _, a := range Actions {
		if kind, _, _ := strings.Cut(a.Name, "."); !slices.Contains(out, kind) {
			out = append(out, kind)
		}
	}
	return out
}()

var ops = func() map[string]string {
	out := make(map[string]string, len(Actions))
	for _, a := range Actions {
		out[a.Name] = a.Op
	}
	return out
}()

// OpOf is what an action does; Other for an unknown one.
func OpOf(action string) string {
	if op, ok := ops[action]; ok {
		return op
	}
	return Other
}
