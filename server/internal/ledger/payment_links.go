package ledger

import (
	"fmt"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/dates"
)

// Query strings for the Payments list, for the rows that link into it. The list
// has to show what the row's figure counted: one currency, and no transfers
// between own accounts.

type Period struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type PaymentLink struct {
	Period
	// CategoryID nil is the payments without a category.
	CategoryID *string `json:"categoryId"`
	// Currency nil: the figure spans currencies.
	Currency  *string `json:"currency"`
	Direction string  `json:"direction"`
	// Direct is only the category itself, for a figure without its subcategories.
	Direct bool `json:"direct"`
}

// formEncode writes a value as browsers write query strings.
func formEncode(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '*', c == '-', c == '.', c == '_':
			b.WriteByte(c)
		case c == ' ':
			b.WriteByte('+')
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func PaymentsQueryString(q PaymentLink) string {
	var parts []string
	add := func(k, v string) { parts = append(parts, k+"="+formEncode(v)) }
	if q.CategoryID == nil {
		// This list leaves transfers out already.
		add("uncategorized", "true")
	} else {
		add("category", *q.CategoryID)
		add("transfers", "false")
	}
	if q.Direct {
		add("direct", "true")
	}
	if q.Currency != nil {
		add("currency", *q.Currency)
	}
	if q.Direction != "" {
		add("direction", q.Direction)
	}
	add("from", q.From)
	add("to", q.To)
	return "?" + strings.Join(parts, "&")
}

// LinkedNode is what NodeQuery takes of a node of the year review's diagram.
type LinkedNode struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Column int    `json:"column"`
}

// NodeQuery is the list behind a node of the diagram; false for the sums, which have none.
func NodeQuery(node LinkedNode, currency string, period Period) (string, bool) {
	uncategorized := node.Kind == "uncategorized"
	if !uncategorized && node.Kind != "income" && node.Kind != "expense" {
		return "", false
	}
	q := PaymentLink{Period: period, Currency: &currency}
	switch {
	case !uncategorized:
		id := ""
		if len(node.ID) > len(node.Kind) {
			id = node.ID[len(node.Kind)+1:]
		}
		q.CategoryID = &id
	case node.Column == 0:
		q.Direction = "in"
	default:
		q.Direction = "out"
	}
	return PaymentsQueryString(q), true
}

// LinkedChange is what ChangeQuery takes of a "vs last year" row.
type LinkedChange struct {
	CategoryID *string `json:"categoryId"`
	Side       string  `json:"side"`
	Amount     int64   `json:"amount"`
}

// ChangeQuery is this year's payments behind the row; false when there are none.
func ChangeQuery(change LinkedChange, currency string, period Period) (string, bool) {
	if change.Amount == 0 {
		return "", false
	}
	q := PaymentLink{Period: period, Currency: &currency, CategoryID: change.CategoryID}
	if change.CategoryID == nil {
		if q.Direction = "out"; change.Side == "income" {
			q.Direction = "in"
		}
	}
	return PaymentsQueryString(q), true
}

// MonthRange is the first and last day of a "YYYY-MM" month.
func MonthRange(month string) Period {
	from, to := dates.MonthBounds(month)
	return Period{from, to}
}
