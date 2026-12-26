package paperless

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/js"
)

// SavedViewRule is a filter rule of a saved view; Value is a string, number,
// boolean or nil.
type SavedViewRule struct {
	RuleType int64 `json:"rule_type"`
	Value    any   `json:"value"`
}

type ruleSpec struct{ param, kind string }

// Paperless-ngx web UI filter rule types to document list query parameters.
var rules = map[int64]ruleSpec{
	0: {"title__icontains", "text"}, 1: {"content__icontains", "text"}, 2: {"archive_serial_number", "int"},
	3: {"correspondent__id", "int"}, 4: {"document_type__id", "int"}, 5: {"is_in_inbox", "bool"},
	6: {"tags__id__all", "multi"}, 7: {"is_tagged", "bool"}, 8: {"created__date__lt", "date"},
	9: {"created__date__gt", "date"}, 10: {"created__year", "int"}, 11: {"created__month", "int"},
	12: {"created__day", "int"}, 13: {"added__date__lt", "date"}, 14: {"added__date__gt", "date"},
	15: {"modified__date__lt", "date"}, 16: {"modified__date__gt", "date"}, 17: {"tags__id__none", "multi"},
	18: {"archive_serial_number__isnull", "bool"}, 19: {"text", "text"}, 22: {"tags__id__in", "multi"},
	23: {"archive_serial_number__gt", "int"}, 24: {"archive_serial_number__lt", "int"}, 25: {"storage_path__id", "int"},
	26: {"correspondent__id__in", "multi"}, 27: {"correspondent__id__none", "multi"},
	28: {"document_type__id__in", "multi"}, 29: {"document_type__id__none", "multi"},
	30: {"storage_path__id__in", "multi"}, 31: {"storage_path__id__none", "multi"}, 32: {"owner__id", "int"},
	33: {"owner__id__in", "multi"}, 34: {"owner__isnull", "bool"}, 35: {"owner__id__none", "multi"},
	38: {"custom_fields__id__all", "multi"}, 39: {"custom_fields__id__in", "multi"},
	40: {"custom_fields__id__none", "multi"}, 41: {"has_custom_fields", "bool"}, 42: {"custom_field_query", "json"},
	43: {"created__date__lte", "date"}, 44: {"created__date__gte", "date"}, 45: {"added__date__lte", "date"},
	46: {"added__date__gte", "date"}, 47: {"mime_type", "text"}, 48: {"title_search", "text"}, 49: {"text", "text"},
}

var unsupportedRules = map[int64]string{
	20: "full-text query",
	21: "more like this",
	36: "custom field text",
	37: "shared by me",
}

// Translation is the query of a saved view, or why it cannot be applied.
type Translation struct {
	OK      bool    `json:"ok"`
	Query   Query   `json:"query,omitempty"`
	Message *string `json:"message,omitempty"`
}

var (
	intValue  = regexp.MustCompile(`^-?\d{1,12}$`)
	idValue   = regexp.MustCompile(`^\d{1,12}$`)
	dateValue = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

func convertRule(kind, raw string) (string, bool) {
	switch kind {
	case "bool":
		if raw == "true" || raw == "1" {
			return "1", true
		}
		if raw == "false" || raw == "0" {
			return "0", true
		}
	case "int":
		return raw, intValue.MatchString(raw)
	case "multi":
		parts := strings.Split(raw, ",")
		for i := range parts {
			parts[i] = js.Trim(parts[i])
		}
		ok := !slices.ContainsFunc(parts, func(p string) bool { return !idValue.MatchString(p) })
		return strings.Join(parts, ","), ok
	case "date":
		return raw, dateValue.MatchString(raw)
	case "json":
		return raw, json.Valid([]byte(raw))
	case "text":
		return raw, raw != "" && js.Len(raw) <= 500
	}
	return "", false
}

// TranslateFilterRules turns a saved view's rules into document list query
// parameters, like the Paperless web UI does. Unsupported rules are rejected so
// a view is never silently widened.
func TranslateFilterRules(list []SavedViewRule) Translation {
	merged := Query{}
	for _, rule := range list {
		spec, ok := rules[rule.RuleType]
		if !ok {
			message := fmt.Sprintf("This saved view uses an unknown filter (type %d). Choose another view or a tag.", rule.RuleType)
			if name := unsupportedRules[rule.RuleType]; name != "" {
				message = "This saved view uses a filter Kept cannot apply (" + name + "). Choose another view or a tag."
			}
			return Translation{Message: &message}
		}
		value, ok := "", rule.Value != nil
		if ok {
			raw := ""
			switch v := rule.Value.(type) {
			case string:
				raw = v
			case float64:
				raw = js.Num(v)
			default:
				raw = fmt.Sprint(v)
			}
			value, ok = convertRule(spec.kind, raw)
		}
		if !ok {
			return Translation{Message: new(fmt.Sprintf("This saved view has a filter value Kept cannot apply (filter type %d). Relative dates and empty values are not supported.", rule.RuleType))}
		}
		at := slices.IndexFunc(merged, func(p [2]string) bool { return p[0] == spec.param })
		switch {
		case at < 0:
			merged = append(merged, [2]string{spec.param, value})
		case spec.kind == "multi":
			merged[at][1] += "," + value
		default:
			merged[at][1] = value
		}
	}
	return Translation{OK: true, Query: merged}
}

type savedView struct {
	id    int64
	name  string
	rules []SavedViewRule
}

func readSavedView(s *shape, v value) savedView {
	get := s.object(v)
	out := savedView{}
	if s.bad {
		return out
	}
	out.id = s.int(get("id"))
	out.name = s.string(get("name"))
	if list := get("filter_rules"); list.present {
		for _, r := range s.list(list) {
			field := s.object(r)
			if s.bad {
				break
			}
			rule := SavedViewRule{RuleType: s.int(field("rule_type"))}
			switch x := field("value"); x.v.(type) {
			case nil, string, float64, bool:
				rule.Value = x.v
			default:
				s.fail(x)
			}
			out.rules = append(out.rules, rule)
		}
	}
	return out
}
