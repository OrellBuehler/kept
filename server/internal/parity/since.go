package parity

import (
	"regexp"
	"slices"
	"strings"
)

// What the server does differently from the recording on purpose. Everything else in an answer is
// still compared, so a field that shows up by accident fails. What is listed here is compared by
// nothing: it needs a test of its own. Columns and tables the recording does not know need no entry.

// changedFields are fields of answers that are new or have another value. In is how the recorded name starts
// ("page:(app)/settings/changes", "" for any), Field the path below the answer ("items[].session", "[].session" in a list,
// "data.items[].session" in the body of a request, "change_log.after.color" in a JSON column).
var changedFields = []struct{ In, Field string }{
	// The audit log says from where, and has more filters and kinds of entries: internal/pages/changes/audit_test.go.
	{"page:(app)/settings/changes", "filters.session"},
	{"page:(app)/settings/changes", "filters.op"},
	{"page:(app)/settings/changes", "filters.from"},
	{"page:(app)/settings/changes", "filters.to"},
	{"page:(app)/settings/changes", "filters.q"},
	{"page:(app)/settings/changes", "items[].actor.session"},
	{"page:(app)/settings/changes", "items[].actor.address"},
	{"page:(app)/settings/changes", "items[].actor.client"},
	{"page:(app)/settings/changes", "actors[].prefix"},
	{"page:(app)/settings/changes", "actors[].active"},
	{"page:(app)/settings/changes", "entityTypes"},
	{"audit/refs.listChangeActors", "[].prefix"},
	{"audit/refs.listChangeActors", "[].active"},
	// The date a recurring payment can be cancelled until: internal/recurring/cancel_test.go, internal/reminders/cancel_test.go,
	// TestCancelByIsOnFromTheStart in internal/notifications and the 0.11.0 requests of internal/compat.
	{"recurring/series.listRecurring", "[].cancelBy"},
	{"recurring/series.listRecurring", "[].cancelInDays"},
	{"page:(app)/recurring", "series[].cancelBy"},
	{"page:(app)/recurring", "series[].cancelInDays"},
	{"page:(app)/recurring#load", "cancelByDays"},
	{"page:(app)/recurring?/edit", "values.cancelBy"},
	{"page:(app)#load", "cancelDeadlines"},
	{"notifications/run.gatherFacts", "cancellations"},
	{"notifications/store.getSettings", "cancelByEnabled"},
	{"notifications/store.getSettings", "cancelByDays"},
	{"notifications/store.usersWithTriggers", "[].settings.cancelByEnabled"},
	{"notifications/store.usersWithTriggers", "[].settings.cancelByDays"},
	{"page:(app)/settings/notifications", "settings.cancelByEnabled"},
	{"page:(app)/settings/notifications", "settings.cancelByDays"},
	{"endpoint:api/app/v1/pages/[...path]#GET", "data.series[].cancelBy"},
	{"endpoint:api/app/v1/pages/[...path]#GET", "data.series[].cancelInDays"},
	{"endpoint:api/app/v1/pages/[...path]#GET", "data.cancelByDays"},
	{"endpoint:api/app/v1/pages/[...path]#GET", "data.cancelDeadlines"},
	{"endpoint:api/app/v1/pages/[...path]#GET", "data.settings.cancelByEnabled"},
	{"endpoint:api/app/v1/pages/[...path]#GET", "data.settings.cancelByDays"},
	// Budgets are monthly or yearly: internal/budgets/budgets_test.go.
	{"categories/budgets.", "period"},
	{"categories/budgets.listBudgets", "[].period"},
	{"categories/budgets.budgetReport", "currencies[].yearly"},
	{"categories/budgets.", "change_log.after.period"},
	{"categories/budgets.", "change_log.before.period"},
	{"categories/categories.deleteCategory", "change_log.before.budgets[].period"},
	{"page:(app)/budgets", "report.currencies[].yearly"},
	{"page:(app)/budgets", "periods"},
	{"page:(app)/budgets", "values.period"},
	{"page:(app)/budgets", "change_log.after.period"},
	{"page:(app)/budgets", "change_log.before.period"},
	{"endpoint:api/app/v1/pages/", "data.report.currencies[].yearly"},
	{"endpoint:api/app/v1/pages/", "data.periods"},
	{"endpoint:api/app/v1/pages/", "data.values.period"},
	{"endpoint:api/app/v1/pages/", "change_log.after.period"},
	// The people of the health costs: internal/pages/health/health_test.go.
	{"page:(app)/settings/changes", "refs.people"},
	{"audit/refs.resolveReferences", "people"},
	{"audit/refs.collectReferenceIds", "person"},
	// The tax on the lump sum, with the canton and married it needs: internal/pension/lumpsumtax_test.go.
	{"page:(app)/pension", "cantons"},
	{"page:(app)/pension", "profile.canton"},
	{"page:(app)/pension", "profile.married"},
	{"page:(app)/pension", "projection.lumpSumTax"},
	{"page:(app)/pension?/saveProfile", "values.canton"},
	{"page:(app)/pension?/saveProfile", "values.married"},
	{"endpoint:api/app/v1/pages/[...path]#GET", "data.cantons"},
	{"endpoint:api/app/v1/pages/[...path]#GET", "data.profile.canton"},
	{"endpoint:api/app/v1/pages/[...path]#GET", "data.profile.married"},
	{"endpoint:api/app/v1/pages/[...path]#GET", "data.projection.lumpSumTax"},
	{"pension/overview.pensionOverview", "cantons"},
	{"pension/overview.pensionOverview", "profile.canton"},
	{"pension/overview.pensionOverview", "profile.married"},
	{"pension/overview.pensionOverview", "projection.lumpSumTax"},
	{"pension/profile.getProfile", "canton"},
	{"pension/profile.getProfile", "married"},
}

// newRows are rows the recorded server never wrote, told apart by the value of a column
// ({"change_log", "action", "session.signIn"}).
var newRows = []struct{ Table, Column, Value string }{
	// Sign-ins, keys and accounts are entries of the audit log: internal/pages/changes/audit_test.go.
	{"change_log", "entity_type", "session"},
	{"change_log", "entity_type", "password"},
	{"change_log", "entity_type", "two_factor"},
	{"change_log", "entity_type", "passkey"},
	{"change_log", "entity_type", "api_token"},
	{"change_log", "entity_type", "mcp_connection"},
	{"change_log", "entity_type", "calendar_link"},
	{"change_log", "entity_type", "user"},
	{"change_log", "entity_type", "backup"},
	{"change_log", "entity_type", "admin_check"},
}

// replayed is the recorded name of the case being compared (set by replay).
var replayed string

var (
	position = regexp.MustCompile(`\[\d+\]`)
	outcome  = regexp.MustCompile(`^(?:result|fail|body)(?:\.|(\[\]))`)
)

func changedField(path string) bool {
	if len(changedFields) == 0 {
		return false
	}
	path = outcome.ReplaceAllString(position.ReplaceAllString(path, "[]"), "$1")
	for _, c := range changedFields {
		if c.Field == path && strings.HasPrefix(replayed, c.In) {
			return true
		}
	}
	return false
}

func isNewRow(table string, columns []string, row []any) bool {
	for _, r := range newRows {
		if at := slices.Index(columns, r.Column); r.Table == table && at >= 0 && row[at] == r.Value {
			return true
		}
	}
	return false
}
