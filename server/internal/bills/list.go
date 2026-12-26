package bills

import (
	"cmp"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/money"
)

var ListStatuses = []string{"all", "open", "overdue", "paid", "refund", "cancelled"}

const (
	ListPageSize   = 25
	maxQueryLength = 200
	// Shorter fragments such as "ch" or "rf" would match almost every IBAN or reference.
	minCompactMatch = 4
)

type ListQuery struct {
	Q      string `json:"q"`
	Status string `json:"status"`
	Page   int    `json:"page"`
}

var listPagePattern = regexp.MustCompile(`^\d{1,6}$`)

func ParseListQuery(params url.Values) ListQuery {
	out := ListQuery{Q: js.Trim(js.Head(js.Trim(params.Get("q")), maxQueryLength)), Status: "all", Page: 1}
	if s := params.Get("status"); slices.Contains(ListStatuses, s) {
		out.Status = s
	}
	if p := params.Get("page"); listPagePattern.MatchString(p) {
		n, _ := strconv.Atoi(p)
		out.Page = max(1, n)
	}
	return out
}

func MatchesStatus(v WithStatus, status string) bool {
	switch status {
	case "all":
		return true
	case "open":
		return (v.Status == "open" || v.Status == "partially_paid") && !v.Overdue
	case "overdue":
		return v.Overdue
	case "paid":
		return v.Status == "paid"
	case "refund":
		return v.Status == "credit_due" || v.Status == "overpaid" && v.Kind == "invoice"
	case "cancelled":
		return v.Status == "cancelled"
	}
	return false
}

func stripSpaces(s string) string { return js.Lower(js.StripSpace(s)) }

func bySortKey(a, b WithStatus) int {
	key := func(v WithStatus) *string {
		if v.DueDate != nil {
			return v.DueDate
		}
		return v.IssueDate
	}
	ka, kb := key(a), key(b)
	switch {
	case ka == nil && kb != nil:
		return 1
	case ka != nil && kb == nil:
		return -1
	case ka != nil && *ka != *kb:
		return cmp.Compare(*kb, *ka)
	}
	return cmp.Or(cmp.Compare(b.CreatedAt, a.CreatedAt), cmp.Compare(a.ID, b.ID))
}

// FilterOptions: ReturnedFieldsOnly limits the text search to what the MCP tools
// return of a bill (creditor, invoice number, notes, an exact amount): a search
// over fields no tool shows (the message, the reference, the IBAN) would let a
// caller recover them by guessing prefixes. Hidden takes the groups a credential
// must not see out of the search: a search that matched a hidden field would
// confirm guesses at it.
type FilterOptions struct {
	ReturnedFieldsOnly bool     `json:"returnedFieldsOnly"`
	Hidden             []string `json:"hidden"`
}

// TextSearchable says whether any text field of a bill can be searched at all with these groups hidden.
func TextSearchable(hidden []string, returnedFieldsOnly bool) bool {
	has := func(g string) bool { return slices.Contains(hidden, g) }
	return !has("amounts") || !has("counterparties") || !has("account_numbers") || !has("notes") ||
		!returnedFieldsOnly && !has("descriptions")
}

type ListFilter struct {
	Q      string `json:"q"`
	Status string `json:"status"`
}

// Filter is the bills of a status that match the search text, latest due first.
func Filter(views []WithStatus, filter ListFilter, options FilterOptions) []WithStatus {
	text := js.Lower(js.Trim(filter.Q))
	compact := stripSpaces(filter.Q)
	has := func(g string) bool { return slices.Contains(options.Hidden, g) }
	var amount *int64
	if text != "" && !has("amounts") {
		if v, err := money.Parse(text, 2); err == nil {
			amount = &v
		}
	}
	matches := func(v WithStatus) bool {
		if text == "" {
			return true
		}
		if amount != nil && v.Amount != nil && *v.Amount == *amount {
			return true
		}
		var fields []*string
		if !has("counterparties") {
			fields = append(fields, v.CreditorName)
		}
		if !has("account_numbers") {
			fields = append(fields, v.InvoiceNumber)
		}
		if !options.ReturnedFieldsOnly && !has("descriptions") {
			fields = append(fields, v.Message)
		}
		if !has("notes") {
			fields = append(fields, v.Notes)
		}
		for _, f := range fields {
			if f != nil && strings.Contains(js.Lower(*f), text) {
				return true
			}
		}
		if !options.ReturnedFieldsOnly && !has("account_numbers") && js.Len(compact) >= minCompactMatch {
			for _, f := range []*string{v.Reference, v.CreditorIBAN} {
				if f != nil && strings.Contains(stripSpaces(*f), compact) {
					return true
				}
			}
		}
		return false
	}
	out := []WithStatus{}
	for _, v := range views {
		if MatchesStatus(v, filter.Status) && matches(v) {
			out = append(out, v)
		}
	}
	slices.SortStableFunc(out, bySortKey)
	return out
}

type Page struct {
	Items     []WithStatus `json:"items"`
	Total     int          `json:"total"`
	Page      int          `json:"page"`
	PageSize  int          `json:"pageSize"`
	PageCount int          `json:"pageCount"`
}

// Paginate is one page of a list, ListPageSize long unless a size is given.
func Paginate(list []WithStatus, page int, pageSize ...int) Page {
	size := ListPageSize
	if len(pageSize) > 0 {
		size = max(1, pageSize[0])
	}
	total := len(list)
	count := max(1, (total+size-1)/size)
	current := min(max(1, page), count)
	items := list[min(total, (current-1)*size):min(total, current*size)]
	if items == nil {
		items = []WithStatus{}
	}
	return Page{items, total, current, size, count}
}
