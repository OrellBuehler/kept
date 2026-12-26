package audit

// What an action does to its entity; a revert undoes it by the inverse.
const (
	Create = "create"
	Update = "update"
	Delete = "delete"
	Other  = "other"
)

// Action is a recorded change and what it does. The entity type is the part of
// the name before the dot. An Other action is history only, never revertible.
type Action struct{ Name, Op string }

// Actions lists every action the change log records.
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
}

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
