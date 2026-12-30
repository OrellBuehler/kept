package revert

import (
	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/notifications"
)

var settingColumns = map[string]string{
	"billDueEnabled": "bill_due_enabled", "billDueDays": "bill_due_days", "billOverdueEnabled": "bill_overdue_enabled",
	"budgetEnabled": "budget_enabled", "budgetPercent": "budget_percent", "staleImportEnabled": "stale_import_enabled",
	"staleImportDays": "stale_import_days", "lowBalanceEnabled": "low_balance_enabled", "pillar3aEnabled": "pillar3a_enabled",
	"cancelByEnabled": "cancel_by_enabled", "cancelByDays": "cancel_by_days",
}

var notificationSettingHandler = handler{
	// The key saving the settings takes.
	lock:    func(userID string, _ Entry) string { return "notification-settings:" + userID },
	blocker: unblocked,
	revert: func(c *revertCtx) (inverse, error) {
		var out inverse
		before, after, err := bothSnapshots(c.entry)
		if err != nil {
			return out, err
		}
		current, err := db.First[notifications.TriggerSettings](c, "SELECT "+db.Cols[notifications.TriggerSettings]("")+
			" FROM notification_settings WHERE user_id = ? LIMIT 1", c.userID)
		if err != nil {
			return out, err
		}
		if current == nil {
			return out, conflict("The notification settings no longer exist.")
		}
		if err := assertUnchanged(audit.Object(*current), after, "The notification settings"); err != nil {
			return out, err
		}
		if _, err := db.Update(c, "notification_settings", present(before, settingColumns), "user_id = ?", c.userID); err != nil {
			return out, err
		}
		return inverse{action: "notification_setting.update", entityID: c.entry.EntityID, summary: c.entry.Summary,
			before: after.values(), after: before.values()}, nil
	},
}
