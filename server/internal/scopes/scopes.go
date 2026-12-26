// Package scopes is the catalogue of what a credential (API token, OAuth
// connection) may be allowed to do and see, and which choices cannot be combined.
package scopes

import (
	"slices"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

var All = []string{
	"bills:read",
	"transactions:read",
	"recurring:read",
	"categories:read",
	"accounts:read",
	"links:write",
	"balances:read",
	"budgets:read",
	"forecast:read",
	"investments:read",
	"pillar3a:read",
	"taxes:read",
	"changes:read",
	"bills:write",
	"matches:write",
	"transactions:write",
	"categories:write",
	"changes:revert",
}

var Labels = map[string]string{
	"bills:read":         "Read bills and their status",
	"transactions:read":  "Read payments",
	"recurring:read":     "Read recurring payments",
	"categories:read":    "Read categories",
	"accounts:read":      "Read account names and types",
	"links:write":        "Add and remove web links on bills and payments",
	"balances:read":      "Read account balances, savings goals and net worth",
	"budgets:read":       "Read budgets and spending per category",
	"forecast:read":      "Read the cash-flow forecast and planned items",
	"investments:read":   "Read investment holdings and their value",
	"pillar3a:read":      "Read pillar 3a accounts, contributions and limits",
	"taxes:read":         "Read tax years, deductions and reconciliation",
	"changes:read":       "Read the change log entries this token made",
	"bills:write":        "Create, edit, cancel and delete bills",
	"matches:write":      "Link payments to bills: link, unlink, dismiss suggestions, link automatically",
	"transactions:write": "Change the category and note of a payment",
	"categories:write":   "Create, edit and delete categories and category rules",
	"changes:revert":     "Undo changes this token made (also lets it read them)",
}

type Group struct {
	Title  string   `json:"title"`
	Scopes []string `json:"scopes"`
}

// Groups are the permissions the token form shows together.
var Groups = []Group{
	{"Read", []string{"bills:read", "transactions:read", "recurring:read", "categories:read", "accounts:read", "balances:read",
		"budgets:read", "forecast:read", "investments:read", "pillar3a:read", "taxes:read", "changes:read"}},
	{"Write", []string{"links:write", "bills:write", "matches:write", "transactions:write", "categories:write", "changes:revert"}},
}

// Implied: `changes:revert` needs to see the entries it reverts.
var Implied = map[string][]string{"changes:revert": {"changes:read"}}

// HiddenFields are the groups of fields a credential can be told never to
// receive: a hidden group is left out of every response of the external API and
// the MCP server.
var HiddenFields = []string{"amounts", "counterparties", "account_numbers", "descriptions", "notes"}

type HiddenLabel struct {
	Title       string `json:"title"`
	Noun        string `json:"noun"`
	Explanation string `json:"explanation"`
}

var HiddenLabels = map[string]HiddenLabel{
	"amounts":         {"Amounts", "amounts", "Every sum of money: payments, bills, balances, budgets, forecasts, investments and taxes."},
	"counterparties":  {"Names of who paid or was paid", "counterparty names", "Counterparties of payments and the creditors of bills."},
	"account_numbers": {"Account numbers and references", "account numbers and references", "IBANs, payment references and invoice numbers."},
	"descriptions":    {"Payment descriptions", "payment descriptions", "The booking text of payments and the message of bills."},
	"notes":           {"Your notes", "notes", "The notes you wrote on payments and bills."},
}

// Conflict is why a scope cannot honour some restrictions; an empty reason
// means it can. What completes "A token limited to … cannot ".
type Conflict struct {
	What           string
	Categories     string
	Accounts       string
	Amounts        string
	Counterparties string
	Descriptions   string
	AccountNumbers string
	Notes          string
}

func (c Conflict) JSONObject() jsonx.Object {
	out := jsonx.Object{{Key: "what", Value: c.What}}
	for _, m := range [][2]string{{"categories", c.Categories}, {"accounts", c.Accounts}, {"amounts", c.Amounts},
		{"counterparties", c.Counterparties}, {"descriptions", c.Descriptions}, {"account_numbers", c.AccountNumbers}, {"notes", c.Notes}} {
		if m[1] != "" {
			out = append(out, jsonx.Member{Key: m[0], Value: m[1]})
		}
	}
	return out
}

func (c Conflict) reason(kind string) string {
	switch kind {
	case "categories":
		return c.Categories
	case "accounts":
		return c.Accounts
	case "amounts":
		return c.Amounts
	case "counterparties":
		return c.Counterparties
	case "descriptions":
		return c.Descriptions
	case "account_numbers":
		return c.AccountNumbers
	}
	return c.Notes
}

// Conflicts lists the scopes whose data cannot honour a restriction: they
// aggregate across every category or account (or write rules that apply to all
// of them), or they are about a hidden group (a forecast is nothing without
// amounts) or write it. Such a scope is refused together with that restriction
// when a token is created, and ignored at request time if such a token exists
// anyway.
var Conflicts = map[string]Conflict{
	"recurring:read": {
		What:           "read recurring payments",
		Categories:     "they are detected across all categories",
		Accounts:       "they are detected across all accounts",
		Amounts:        "they list what each payment costs",
		Counterparties: "a recurring payment is named after its counterparty",
		Descriptions:   "a recurring payment is named after the payment text when it has no counterparty",
	},
	"balances:read": {
		What:       "read balances",
		Categories: "balances are not split by category",
		Amounts:    "balances are amounts",
	},
	"budgets:read": {
		What:       "read budgets",
		Categories: "budgets roll subcategories up",
		Accounts:   "spending is summed across all accounts",
		Amounts:    "budgets and spending are amounts",
	},
	"forecast:read": {
		What:       "read the forecast",
		Categories: "it projects every bill and planned item",
		Accounts:   "it projects every bill and planned item",
		Amounts:    "a forecast is made of amounts",
	},
	"investments:read": {
		What:       "read investments",
		Categories: "holdings are not split by category",
		Amounts:    "holdings are shown by value",
	},
	"pillar3a:read": {
		What:       "read pillar 3a",
		Categories: "contribution limits count across all categories",
		Accounts:   "contribution limits count across all accounts",
		Amounts:    "contributions and limits are amounts",
	},
	"taxes:read": {
		What:       "read taxes",
		Categories: "tax years are computed across all categories",
		Accounts:   "tax years are computed across all accounts",
		Amounts:    "tax years are made of amounts",
	},
	"bills:write": {
		What:           "create and edit bills",
		Amounts:        "a bill is written with its amount",
		Counterparties: "a bill is written with its creditor",
		AccountNumbers: "a bill is written with its IBAN, reference and invoice number",
		Descriptions:   "a bill is written with its message",
		Notes:          "a bill is written with its notes",
	},
	"matches:write": {
		What:           "link payments to bills",
		Amounts:        "linking a payment names the amount",
		AccountNumbers: "automatic linking compares references and IBANs, and which payments it links would reveal them",
	},
	"transactions:write": {
		What:  "change the category and note of a payment",
		Notes: "it overwrites your notes without being able to read them",
	},
	"categories:write": {
		What:           "change categories and rules",
		Categories:     "the category tree and its rules apply to everything",
		Accounts:       "rules apply to payments of every account",
		Amounts:        "rules match on money in or out, and applying them would show which payments are incoming",
		Counterparties: "rules match on counterparty text, and applying them would show which payments contain it",
		Descriptions:   "rules match on description text, and applying them would show which payments contain it",
		AccountNumbers: "rules match on a counterparty IBAN, and applying them would show which payments have it",
	},
}

// Restrictions of a credential; a nil list of ids means no restriction of that kind.
type Restrictions struct {
	CategoryIDs  []string `json:"categoryIds"`
	AccountIDs   []string `json:"accountIds"`
	HiddenFields []string `json:"hiddenFields"`
}

type ScopeConflict struct {
	Scope   string `json:"scope"`
	Message string `json:"message"`
}

// ScopeConflicts says why each scope clashes with the restrictions, as
// sentences; empty when the combination is fine.
func ScopeConflicts(scopes []string, r Restrictions) []ScopeConflict {
	out := []ScopeConflict{}
	var active []string
	if r.CategoryIDs != nil {
		active = append(active, "categories")
	}
	if r.AccountIDs != nil {
		active = append(active, "accounts")
	}
	for _, f := range HiddenFields {
		if slices.Contains(r.HiddenFields, f) {
			active = append(active, f)
		}
	}
	for _, scope := range scopes {
		conflict, ok := Conflicts[scope]
		if !ok {
			continue
		}
		for _, kind := range active {
			reason := conflict.reason(kind)
			if reason == "" {
				continue
			}
			who := "limited to " + kind
			if kind != "categories" && kind != "accounts" {
				who = "that must not see " + HiddenLabels[kind].Noun
			}
			out = append(out, ScopeConflict{scope, "A token " + who + " cannot " + conflict.What + ": " + reason + "."})
		}
	}
	return out
}

// NormalizeHidden is the stored form of a choice: the known groups in their
// fixed order, nil when none.
func NormalizeHidden(fields []string) []string {
	var out []string
	for _, f := range HiddenFields {
		if slices.Contains(fields, f) {
			out = append(out, f)
		}
	}
	return out
}

// List is a list of names that may be absent: nil is null, in JSON and in the
// database. Write it with DB.
type List []string

func (l List) RawJSON() []byte {
	if l == nil {
		return nil
	}
	return jsonx.Marshal([]string(l))
}

// DB is the column value.
func (l List) DB() db.JSON { return db.JSON(l.RawJSON()) }

const (
	TokenPrefix = "kept_"

	ExternalLinkMaxURL    = 2048
	ExternalLinkMaxLabel  = 200
	ExternalLinkMaxSource = 64
)

var ExternalLinkEntityTypes = []string{"bill", "transaction"}
