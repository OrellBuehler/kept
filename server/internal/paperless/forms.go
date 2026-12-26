package paperless

import (
	"regexp"
	"slices"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/form"
)

// SaveForm is the form of the connection itself.
type SaveForm struct {
	BaseURL           string
	Token             *string
	AllowInsecureTLS  bool
	DifferentInstance bool
}

func ParseSaveForm(p *form.Parser) SaveForm {
	return SaveForm{
		BaseURL:           p.Str("baseUrl").Trim().Min(1, "Enter the address of your Paperless server.").Get(),
		Token:             p.Maybe("token").Ptr(),
		AllowInsecureTLS:  p.Checkbox("allowInsecureTls"),
		DifferentInstance: p.Checkbox("differentInstance"),
	}
}

func oneOf(p *form.Parser, name, message string, options ...string) string {
	v, _ := p.Raw(name)
	s, ok := v.(string)
	if !ok || !slices.Contains(options, s) {
		p.Fail(name, message)
		return ""
	}
	return s
}

var formID = regexp.MustCompile(`^\d{1,12}$`)

func positiveID(f *form.Field) int64 {
	raw := f.Trim().Match(formID, "Enter a number.").Refine(func(s string) bool {
		n, err := strconv.ParseInt(s, 10, 64)
		return err != nil || n > 0
	}, "Enter a number.")
	if !raw.OK() {
		return 0
	}
	n, _ := strconv.ParseInt(raw.Get(), 10, 64)
	return n
}

type SourceForm struct {
	Kind string
	ID   int64
}

func ParseSourceForm(p *form.Parser) SourceForm {
	return SourceForm{
		Kind: oneOf(p, "kind", "Choose a tag or a saved view.", "tag", "saved_view"),
		ID:   positiveID(p.Str("id")),
	}
}

// ParseMappingForm reads the field mapping.
func ParseMappingForm(p *form.Parser) FieldMapping {
	// Without an explicit intent an empty post (e.g. sent before the form was ready) must not wipe the mapping.
	intent := oneOf(p, "intent", "Choose save or clear.", "save", "clear")
	field := func(name string) *int64 {
		v, ok := p.Raw(name)
		if s, isText := v.(string); !ok || isText && p.Text(name, s).Trim().Get() == "" {
			return nil
		}
		n := positiveID(p.Str(name))
		if n == 0 {
			return nil
		}
		return &n
	}
	out := FieldMapping{Amount: field("amount"), DueDate: field("dueDate"), Reference: field("reference"), Status: field("status"),
		StatusValues: statusValues{}}
	for _, status := range billStatuses {
		name := "statusValue_" + status
		if v := p.Maybe(name).Trim().Max(128, "At most 128 characters.").Ptr(); v != nil && *v != "" {
			out.StatusValues[status] = *v
		}
	}
	if !p.OK() {
		return out
	}
	if intent == "clear" {
		return FieldMapping{StatusValues: statusValues{}}
	}
	seen := map[int64]bool{}
	count := 0
	for _, id := range []*int64{out.Amount, out.DueDate, out.Reference, out.Status} {
		if id != nil {
			seen[*id] = true
			count++
		}
	}
	if len(seen) != count {
		p.Fail("form", "Each Paperless field can be used for one Kept field only.")
	}
	if count == 0 && len(out.StatusValues) == 0 {
		p.Fail("form", "Choose at least one field, or use Clear mapping.")
	}
	return out
}

func ParseToggleForm(p *form.Parser) bool {
	return oneOf(p, "enabled", "Choose on or off.", "true", "false") == "true"
}
