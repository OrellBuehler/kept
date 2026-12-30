// Package notifications tells people about bills, budgets and accounts through
// the channels they configured: ntfy, a webhook or email.
package notifications

import "github.com/OrellBuehler/kept/server/internal/errs"

var (
	ChannelKinds  = []string{"ntfy", "webhook", "email"}
	channelLabels = map[string]string{"ntfy": "ntfy", "webhook": "Webhook", "email": "Email"}
)

type Message struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

type Event struct {
	// Key is stable per event, e.g. `bill-overdue:<billId>:<dueDate>`; used to notify once.
	Key   string `json:"key"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

// channelError is a failed delivery. reason is short and never contains message
// content; it is stored and shown in the UI.
func channelError(code, reason string) error {
	return &errs.Error{Name: "ChannelError", Code: code, Message: code, Reason: reason}
}

// ChannelFailure is the channel error in err's chain, or nil; its Reason may be shown.
func ChannelFailure(err error) *errs.Error {
	if e := errs.As(err); e != nil && e.Name == "ChannelError" {
		return e
	}
	return nil
}

type TriggerSettings struct {
	BillDueEnabled     bool  `db:"bill_due_enabled" json:"billDueEnabled"`
	BillDueDays        int64 `db:"bill_due_days" json:"billDueDays"`
	BillOverdueEnabled bool  `db:"bill_overdue_enabled" json:"billOverdueEnabled"`
	BudgetEnabled      bool  `db:"budget_enabled" json:"budgetEnabled"`
	BudgetPercent      int64 `db:"budget_percent" json:"budgetPercent"`
	StaleImportEnabled bool  `db:"stale_import_enabled" json:"staleImportEnabled"`
	StaleImportDays    int64 `db:"stale_import_days" json:"staleImportDays"`
	LowBalanceEnabled  bool  `db:"low_balance_enabled" json:"lowBalanceEnabled"`
	Pillar3aEnabled    bool  `db:"pillar3a_enabled" json:"pillar3aEnabled"`
	CancelByEnabled    bool  `db:"cancel_by_enabled" json:"cancelByEnabled"`
	CancelByDays       int64 `db:"cancel_by_days" json:"cancelByDays"`
}

// DefaultSettings has only the cancel-by reminder on: nobody gets one without entering a date.
var DefaultSettings = TriggerSettings{BillDueDays: 3, BudgetPercent: 100, StaleImportDays: 14, CancelByEnabled: true, CancelByDays: 14}

func (s TriggerSettings) anyEnabled() bool {
	return s.BillDueEnabled || s.BillOverdueEnabled || s.BudgetEnabled || s.StaleImportEnabled || s.LowBalanceEnabled || s.Pillar3aEnabled ||
		s.CancelByEnabled
}
