package ledger

import (
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
)

var (
	PaymentSorts      = []string{"date", "amount", "counterparty", "account"}
	SortOrders        = []string{"asc", "desc"}
	PaymentDirections = []string{"all", "in", "out"}
)

const (
	DefaultPaymentSort  = "date"
	DefaultSortOrder    = "desc"
	DefaultUpcomingDays = 90
	MaxUpcomingDays     = 365
)

// defaultOrder is the order of a sort when the caller names none: newest and
// largest first, names A to Z.
func defaultOrder(sort string) string {
	if sort == "counterparty" || sort == "account" {
		return "asc"
	}
	return "desc"
}

// PaymentFilters are the filters of the all-accounts list. The amount bounds are
// decimal text ("12.50", signed: outgoing is negative) read in each payment's
// own currency, because the accounts have different ones.
type PaymentFilters struct {
	From      *string `json:"from,omitempty"`
	To        *string `json:"to,omitempty"`
	Q         *string `json:"q,omitempty"`
	MinAmount *string `json:"minAmount,omitempty"`
	MaxAmount *string `json:"maxAmount,omitempty"`
	// AtLeast and AtMost are unsigned and compared with the absolute amount.
	AtLeast    *string  `json:"atLeast,omitempty"`
	AtMost     *string  `json:"atMost,omitempty"`
	AccountIDs []string `json:"accountIds,omitempty"`
	// CategoryID is this category and its subcategories, with Direct the category alone.
	CategoryID    *string `json:"categoryId,omitempty"`
	Direct        *bool   `json:"direct,omitempty"`
	Uncategorized *bool   `json:"uncategorized,omitempty"`
	Direction     *string `json:"direction,omitempty"`
	Currency      *string `json:"currency,omitempty"`
	// Transfers false leaves out transfers between own accounts, as budgets and dashboard do.
	Transfers *bool `json:"transfers,omitempty"`
}

// PaymentsFormValues is what the filter form shows again: the text as typed,
// enums as the value in effect.
type PaymentsFormValues struct {
	Account       []string `json:"account"`
	Category      string   `json:"category"`
	Uncategorized bool     `json:"uncategorized"`
	From          string   `json:"from"`
	To            string   `json:"to"`
	Q             string   `json:"q"`
	Min           string   `json:"min"`
	Max           string   `json:"max"`
	AtLeast       string   `json:"atLeast"`
	AtMost        string   `json:"atMost"`
	Direction     string   `json:"direction"`
	Currency      string   `json:"currency"`
	Direct        bool     `json:"direct"`
	Transfers     bool     `json:"transfers"`
}

type PaymentsQuery struct {
	Filters  PaymentFilters     `json:"filters"`
	Raw      PaymentsFormValues `json:"raw"`
	Sort     string             `json:"sort"`
	Order    string             `json:"order"`
	Page     int                `json:"page"`
	PageSize int                `json:"pageSize"`
	// Days is the horizon of the upcoming payments.
	Days int `json:"days"`
	// Errors: invalid values are ignored and reported here, keyed by param name.
	Errors form.Errors `json:"errors"`
}

const maxAccountFilter = 100

var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

func isIDParam(v string) bool { return v != "" && js.Len(v) <= 64 }

func stringBool(v string) (value, ok bool) {
	switch js.Lower(v) {
	case "true", "1", "yes", "on", "y", "enabled":
		return true, true
	case "false", "0", "no", "off", "n", "disabled":
		return false, true
	}
	return false, false
}

func oneOf(options []string) string { return "Use one of: " + strings.Join(options, ", ") + "." }

// ParsePaymentsQuery reads `account` (repeatable, or comma-separated),
// `category`, `direct`, `uncategorized`, `from`, `to`, `q`, `min`, `max`,
// `atLeast`, `atMost`, `direction`, `currency`, `transfers`, `sort`, `order`,
// `page`, `pageSize` and `days`. A value that does not parse is ignored and
// reported; the rest still applies. `uncategorized` is ignored while a category
// is chosen, `direct` while none is. defaultPageSize 0 is DefaultPageSize.
func ParsePaymentsQuery(params url.Values, defaultPageSize int) PaymentsQuery {
	if defaultPageSize == 0 {
		defaultPageSize = DefaultPageSize
	}
	get := func(k string) string { return param(params, k) }
	out := PaymentsQuery{Errors: form.Errors{}}
	f := &out.Filters

	account := []string{}
	for _, list := range params["account"] {
		for _, v := range strings.Split(list, ",") {
			if v = js.Trim(v); v != "" && !slices.Contains(account, v) {
				account = append(account, v)
			}
		}
	}
	account = account[:min(len(account), maxAccountFilter)]
	ids := []string{}
	for _, v := range account {
		if isIDParam(v) {
			ids = append(ids, v)
		}
	}
	if len(ids) != len(account) {
		out.Errors.Add("account", "Choose an account from the list.")
	}
	if len(ids) > 0 {
		f.AccountIDs = ids
	}

	out.Raw = PaymentsFormValues{Account: ids, Category: get("category"), From: get("from"), To: get("to"), Q: get("q"),
		Min: get("min"), Max: get("max"), AtLeast: get("atLeast"), AtMost: get("atMost"), Direction: "all", Transfers: true}
	raw := &out.Raw

	if category := raw.Category; category != "" {
		if isIDParam(category) {
			f.CategoryID = &category
		} else {
			out.Errors.Add("category", "Choose a category from the list.")
			raw.Category = ""
		}
	}
	flag := func(name string) (value, set bool) {
		v := get(name)
		if v == "" {
			return false, false
		}
		value, ok := stringBool(v)
		if !ok {
			out.Errors.Add(name, "Use true or false.")
		}
		return value, ok
	}
	yes, no := true, false
	if on, _ := flag("uncategorized"); on && f.CategoryID == nil {
		raw.Uncategorized, f.Uncategorized = true, &yes
	}
	if on, _ := flag("direct"); on && f.CategoryID != nil {
		raw.Direct, f.Direct = true, &yes
	}
	if on, set := flag("transfers"); set && !on {
		raw.Transfers, f.Transfers = false, &no
	}
	if v := get("currency"); v != "" {
		if c := js.Upper(v); currencyCode.MatchString(c) {
			raw.Currency, f.Currency = c, &c
		} else {
			out.Errors.Add("currency", "Enter a 3-letter currency code.")
		}
	}

	dateBound(raw.From, "from", &f.From, &out.Errors)
	dateBound(raw.To, "to", &f.To, &out.Errors)
	f.Q = given(js.Head(raw.Q, 200))
	for _, b := range []struct {
		name, raw string
		dst       **string
	}{{"min", raw.Min, &f.MinAmount}, {"max", raw.Max, &f.MaxAmount}} {
		if b.raw == "" {
			continue
		}
		if v := b.raw; isAmountBound(v) {
			*b.dst = &v
		} else {
			out.Errors.Add(b.name, form.BadAmount)
		}
	}
	for _, b := range []struct {
		name, raw string
		dst       **string
	}{{"atLeast", raw.AtLeast, &f.AtLeast}, {"atMost", raw.AtMost, &f.AtMost}} {
		if b.raw == "" {
			continue
		}
		if v, ok := plainAmountBound(b.raw); ok {
			*b.dst = &v
		} else {
			out.Errors.Add(b.name, form.BadAmount)
		}
	}

	if v := get("direction"); v != "" {
		if slices.Contains(PaymentDirections, v) {
			raw.Direction = v
			if v != "all" {
				f.Direction = &v
			}
		} else {
			out.Errors.Add("direction", oneOf(PaymentDirections))
		}
	}
	out.Sort = DefaultPaymentSort
	if v := get("sort"); v != "" {
		if slices.Contains(PaymentSorts, v) {
			out.Sort = v
		} else {
			out.Errors.Add("sort", oneOf(PaymentSorts))
		}
	}
	out.Order = defaultOrder(out.Sort)
	if v := get("order"); v != "" {
		if slices.Contains(SortOrders, v) {
			out.Order = v
		} else {
			out.Errors.Add("order", oneOf(SortOrders))
		}
	}
	out.Days = DefaultUpcomingDays
	if get("days") != "" {
		if n := intParam(params, "days", 0); n >= 1 && n <= MaxUpcomingDays {
			out.Days = n
		} else {
			out.Errors.Add("days", "Use 1 to 365 days.")
		}
	}
	out.Page = max(1, intParam(params, "page", 1))
	out.PageSize = min(MaxPageSize, max(1, intParam(params, "pageSize", defaultPageSize)))
	return out
}
