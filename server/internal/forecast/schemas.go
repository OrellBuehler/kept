package forecast

import (
	"slices"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
)

// Horizons are the days a forecast can look ahead.
var Horizons = []int{30, 60, 90}

func ParseHorizon(value string) int {
	n, err := strconv.ParseFloat(js.Trim(value), 64)
	if err == nil && slices.Contains(Horizons, int(n)) && n == float64(int(n)) {
		return int(n)
	}
	return 30
}

// PlannedItemInput keeps the amount as text: its number of decimals depends on
// the currency, which is only known once the account is looked up.
type PlannedItemInput struct {
	Label     string  `json:"label"`
	Date      string  `json:"date"`
	Direction string  `json:"direction"`
	Amount    string  `json:"amount"`
	AccountID *string `json:"accountId"`
	// Currency is only used without an account; otherwise the account's wins.
	Currency *string `json:"currency"`
}

func ParsePlannedItem(p *form.Parser) PlannedItemInput {
	return PlannedItemInput{
		Label:     p.Str("label").Trim().Min(1, "Description is required.").Max(80, "Description must be at most 80 characters.").Get(),
		Date:      form.Date(p, "date"),
		Direction: p.Str("direction").OneOf([]string{"income", "expense"}, "Choose income or expense.").Get(),
		Amount:    p.Str("amount").Trim().Min(1, "Enter an amount.").Get(),
		AccountID: form.OptionalID(p, "accountId"),
		Currency:  p.Opt("currency").Currency().Ptr(),
	}
}

type AccountSettingsInput struct {
	AccountID      string  `json:"accountId"`
	Threshold      *string `json:"threshold"`
	DefaultPayment *string `json:"defaultPayment"`
}

func ParseAccountSettings(p *form.Parser) AccountSettingsInput {
	return AccountSettingsInput{
		AccountID:      form.ID(p, "accountId"),
		Threshold:      p.Maybe("threshold").Trim().Ptr(),
		DefaultPayment: p.Maybe("defaultPayment").Ptr(),
	}
}
