package paperless

import (
	"context"
	"log"
	"regexp"
	"slices"
	"strconv"
	"sync"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/crypto"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/money"
)

var billStatuses = bills.StatusNames

var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

// MonetaryString is the only form a Paperless monetary custom field accepts:
// an uppercase ISO code followed by the amount with two decimals. Currencies
// with another exponent do not fit and give nil.
func MonetaryString(amount int64, currency string) *string {
	if MonetaryProblem(amount, currency) != nil {
		return nil
	}
	return new(currency + money.Decimal(amount, 2))
}

// MonetaryProblem says why an amount cannot be written to a monetary field, or nil.
func MonetaryProblem(amount int64, currency string) *string {
	switch {
	case amount <= 0:
		return new("non_positive")
	case !currencyCode.MatchString(currency) || money.Exponent(currency) != 2:
		return new("unsupported_currency")
	}
	return nil
}

// PushPlan is what to write: Paperless custom field id to value.
type PushPlan struct {
	Values map[string]string `json:"values"`
	Notes  []string          `json:"notes"`
}

func BuildPushPlan(bill bills.WithStatus, mapping FieldMapping) PushPlan {
	plan := PushPlan{Values: map[string]string{}, Notes: []string{}}
	set := func(field *int64, v string) { plan.Values[strconv.FormatInt(*field, 10)] = v }
	if mapping.Amount != nil && bill.Amount != nil {
		switch problem := MonetaryProblem(*bill.Amount, bill.Currency); {
		case problem == nil:
			set(mapping.Amount, *MonetaryString(*bill.Amount, bill.Currency))
		case *problem == "non_positive":
			plan.Notes = append(plan.Notes, "The bill amount is not positive and was not pushed.")
		default:
			plan.Notes = append(plan.Notes, "Amounts in "+bill.Currency+" cannot be written to a Paperless monetary field.")
		}
	}
	if mapping.DueDate != nil && bill.DueDate != nil {
		set(mapping.DueDate, *bill.DueDate)
	}
	if mapping.Reference != nil && bill.Reference != nil {
		set(mapping.Reference, js.Head(*bill.Reference, 128))
	}
	if mapping.Status != nil {
		v, ok := mapping.StatusValues[bill.Status]
		if !ok && len(mapping.StatusValues) == 0 {
			v, ok = bill.Status, true
		}
		if ok {
			set(mapping.Status, v)
		} else {
			plan.Notes = append(plan.Notes, `No Paperless value is mapped for the status "`+bill.Status+`".`)
		}
	}
	return plan
}

// sorted is the values in the numeric order of their field ids.
func (p PushPlan) sorted() jsonx.Object {
	out := jsonx.Object{}
	keys := jsonx.SortedKeys(p.Values)
	slices.SortFunc(keys, js.CompareNumeric)
	for _, k := range keys {
		out = append(out, jsonx.Member{Key: k, Value: p.Values[k]})
	}
	return out
}

func HashPlan(plan PushPlan) string {
	entries := [][]string{}
	for _, m := range plan.sorted() {
		entries = append(entries, []string{m.Key, m.Value.(string)})
	}
	return crypto.SHA256(jsonx.MarshalString(entries))
}

// PushResult is "pushed", "unchanged" or "skipped" with a reason.
type PushResult struct {
	Status string   `json:"status"`
	Reason *string  `json:"reason,omitempty"`
	Notes  []string `json:"notes"`
}

type documentMeta struct {
	modified      *string
	userCanChange bool
}

func readMeta(s *shape, v value) documentMeta {
	get := s.object(v)
	out := documentMeta{userCanChange: true}
	if s.bad {
		return out
	}
	s.int(get("id"))
	out.modified = s.nullishString(get("modified"))
	if c := get("user_can_change"); c.v != nil {
		b, ok := c.v.(bool)
		if !ok {
			s.fail(c)
		}
		out.userCanChange = b
	}
	return out
}

func skipped(reason string, notes ...string) *PushResult {
	return &PushResult{Status: "skipped", Reason: &reason, Notes: append([]string{}, notes...)}
}

// PushBill writes the bill's mapped fields to its linked document; other fields
// are untouched.
func PushBill(ctx context.Context, userID, billID string) (*PushResult, error) {
	l, err := db.First[link](ctx, "SELECT "+linkColumns+" FROM paperless_documents WHERE user_id = ? AND bill_id = ? ORDER BY paperless_id, id LIMIT 1", userID, billID)
	if err != nil {
		return nil, err
	}
	if l == nil {
		return skipped("not_linked"), nil
	}
	row, err := db.First[ConnectionRow](ctx, "SELECT "+connectionColumns+" FROM paperless_connections WHERE user_id = ? AND id = ? LIMIT 1", userID, l.ConnectionID)
	if err != nil {
		return nil, err
	}
	if row == nil || !row.Enabled {
		return skipped("disabled"), nil
	}
	mapping, err := fieldMapping(row)
	if err != nil {
		return nil, err
	}
	if mapping == nil || mapping.Amount == nil && mapping.DueDate == nil && mapping.Reference == nil && mapping.Status == nil {
		return skipped("no_mapping"), nil
	}

	bill, err := bills.ViewOf(ctx, userID, billID, bills.TodayLocal(db.Now()))
	if err != nil {
		return nil, err
	}
	plan := BuildPushPlan(bill, *mapping)
	if len(plan.Values) == 0 {
		return skipped("nothing_to_push", plan.Notes...), nil
	}
	hash := HashPlan(plan)
	if l.LastPushedHash != nil {
		if *l.LastPushedHash == hash {
			return &PushResult{Status: "unchanged", Notes: plan.Notes}, nil
		}
		// Remembered read-only result: no refetch until the values or the document change.
		if *l.LastPushedHash == "ro:"+hash {
			return skipped("read_only", plan.Notes...), nil
		}
	}

	c, err := clientForRow(ctx, row, 0)
	if err != nil {
		return nil, err
	}
	path := "documents/" + strconv.FormatInt(l.PaperlessID, 10)
	read := request{query: Query{{"fields", "id,modified,user_can_change"}}}
	meta, err := fetch(ctx, c, path, read, readMeta)
	if err == nil {
		if !meta.userCanChange {
			if err := updateLink(ctx, userID, l.ID, db.Values{"last_pushed_hash": "ro:" + hash}); err != nil {
				return nil, err
			}
			return skipped("read_only", plan.Notes...), nil
		}
		body := jsonx.Marshal(jsonx.Object{
			{Key: "documents", Value: []int64{l.PaperlessID}},
			{Key: "method", Value: "modify_custom_fields"},
			{Key: "parameters", Value: jsonx.Object{
				{Key: "add_custom_fields", Value: plan.sorted()},
				{Key: "remove_custom_fields", Value: []int64{}},
			}},
		})
		_, err = c.json(ctx, "documents/bulk_edit", request{method: "POST", body: body, contentType: "application/json"})
	}
	if hasCode(err, "not_found") {
		return skipped("gone", plan.Notes...), nil
	}
	if err != nil {
		return nil, err
	}
	if err := rememberServerInfo(ctx, row, c); err != nil {
		return nil, err
	}
	if err := updateLink(ctx, userID, l.ID, db.Values{"last_pushed_hash": hash}); err != nil {
		return nil, err
	}

	// The write bumped `modified`; remember it so the next sync does not re-import our own change.
	after, err := fetch(ctx, c, path, read, readMeta)
	if e := asError(err); e != nil {
		log.Printf("paperless: could not read back modified %s", e.Code)
	} else if err != nil {
		return nil, err
	} else if after.modified != nil {
		if ms, err := parseModified(document{modified: *after.modified}); err == nil {
			if err := updateLink(ctx, userID, l.ID, db.Values{"modified": ms}); err != nil {
				return nil, err
			}
		}
	}
	return &PushResult{Status: "pushed", Notes: plan.Notes}, nil
}

var (
	pushesMu sync.Mutex
	pushes   = map[string]*queue{}
)

// PushBillSafely is PushBill for listeners: serialised per bill, failures are
// recorded on the connection (code only) and logged, never returned.
func PushBillSafely(ctx context.Context, userID, billID string) (out *PushResult) {
	inOrder(&pushesMu, pushes, userID+":"+billID, func() {
		result, err := PushBill(ctx, userID, billID)
		if err == nil {
			out = result
			return
		}
		if e := errs.As(err); e != nil && e.Code == errs.NotFoundCode {
			return
		}
		code := errorCode(err)
		log.Printf("paperless push failed %s", code)
		row, err := GetConnectionRow(ctx, userID)
		if err == nil && row != nil {
			err = recordConnectionState(ctx, row, db.Values{"last_error": "push_" + code})
		}
		if err != nil {
			log.Printf("paperless: could not record the failed push: %s", errs.Describe(err))
		}
	})
	return out
}

// PushAllLinked re-checks every linked bill; only those whose values changed
// touch the network.
func PushAllLinked(ctx context.Context, userID string) (int, error) {
	ids, err := db.All[string](ctx, "SELECT bill_id FROM paperless_documents WHERE user_id = ? AND bill_id IS NOT NULL ORDER BY paperless_id, id", userID)
	if err != nil {
		return 0, err
	}
	pushed := 0
	for _, id := range ids {
		if r := PushBillSafely(ctx, userID, id); r != nil && r.Status == "pushed" {
			pushed++
		}
	}
	return pushed, nil
}
