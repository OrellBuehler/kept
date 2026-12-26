package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

// schema is the part of JSON Schema the tools' inputs use, with the properties
// in their order, which is the order problems are reported in.
type schema struct {
	Type       string     `json:"type"`
	Properties properties `json:"properties"`
	Required   []string   `json:"required"`
	Items      *schema    `json:"items"`
	Enum       []string   `json:"enum"`
	AnyOf      []*schema  `json:"anyOf"`
	Const      *float64   `json:"const"`
	Pattern    string     `json:"pattern"`
	MinLength  *int       `json:"minLength"`
	MaxLength  *int       `json:"maxLength"`
	MinItems   *int       `json:"minItems"`
	MaxItems   *int       `json:"maxItems"`
	Minimum    *float64   `json:"minimum"`
	Maximum    *float64   `json:"maximum"`
}

type property struct {
	name string
	*schema
}

type properties []property

func (p *properties) UnmarshalJSON(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	if _, err := d.Token(); err != nil {
		return err
	}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return err
		}
		name, _ := key.(string)
		s := &schema{}
		if err := d.Decode(s); err != nil {
			return err
		}
		*p = append(*p, property{name, s})
	}
	return nil
}

var (
	datePattern  = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	monthPattern = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)
)

const nothingToChange = "Give a categoryId, a note, or both."

type checker struct{ found []string }

func (c *checker) fail(path []any, message string) {
	at := ""
	for i, p := range path {
		switch v := p.(type) {
		case int:
			if i == 0 {
				at = fmt.Sprint(v)
			} else {
				at += fmt.Sprintf("[%d]", v)
			}
		default:
			if i > 0 {
				at += "."
			}
			at += fmt.Sprint(v)
		}
	}
	if at != "" {
		message += " at " + at
	}
	c.found = append(c.found, message)
}

// problems checks the arguments of a call, in the order the schema names them.
func (s *schema) problems(v any) []string {
	c := &checker{}
	c.check(s, v, true, nil)
	return c.found
}

// check reports whether the value was of the right type.
func (c *checker) check(s *schema, v any, present bool, path []any) bool {
	if len(s.AnyOf) > 0 {
		if s.AnyOf[len(s.AnyOf)-1].Type == "null" {
			if present && v == nil {
				return true
			}
			return c.check(s.AnyOf[0], v, present, path)
		}
		// A choice of numbers.
		n, ok := v.(float64)
		if !ok || !slices.ContainsFunc(s.AnyOf, func(o *schema) bool { return o.Const != nil && n == *o.Const }) {
			c.fail(path, "Invalid input")
			return false
		}
		return true
	}
	if s.Enum != nil {
		if text, ok := v.(string); !ok || !slices.Contains(s.Enum, text) {
			c.fail(path, form.InvalidOption(s.Enum))
			return false
		}
		return true
	}
	// The bounds of a length hold for whatever has one, also a value of the wrong type.
	wrong := func(want string) bool {
		c.fail(path, form.Expected(want, v, present))
		c.length(s, v, path)
		return false
	}
	switch s.Type {
	case "string":
		text, ok := v.(string)
		if !ok {
			return wrong("string")
		}
		c.pattern(s, text, path)
		c.length(s, text, path)
	case "boolean":
		if _, ok := v.(bool); !ok {
			return wrong("boolean")
		}
	case "integer", "number":
		n, ok := v.(float64)
		if !ok {
			return wrong("number")
		}
		if s.Type == "integer" && n != math.Trunc(n) {
			c.fail(path, "Invalid input: expected int, received number")
			return true
		}
		if s.Minimum != nil && n < *s.Minimum {
			c.fail(path, "Too small: expected number to be >="+js.Num(*s.Minimum))
		}
		if s.Maximum != nil && n > *s.Maximum {
			c.fail(path, "Too big: expected number to be <="+js.Num(*s.Maximum))
		}
	case "array":
		list, ok := v.([]any)
		if !ok {
			return wrong("array")
		}
		// A list that is too long is refused before its items are looked at.
		if s.MaxItems != nil && len(list) > *s.MaxItems {
			c.length(s, list, path)
			return true
		}
		for i, item := range list {
			c.check(s.Items, item, true, append(slices.Clone(path), i))
		}
		c.length(s, list, path)
	case "object":
		o, ok := v.(map[string]any)
		if !ok {
			return wrong("object")
		}
		c.object(s, o, path)
	}
	return true
}

func (c *checker) pattern(s *schema, text string, path []any) {
	switch s.Pattern {
	case datePattern.String():
		shaped := datePattern.MatchString(text)
		if !shaped {
			c.fail(path, "Use YYYY-MM-DD.")
		}
		if _, err := time.Parse(time.DateOnly, text); err != nil || !shaped {
			c.fail(path, "Not a real date.")
		}
	case monthPattern.String():
		if !monthPattern.MatchString(text) {
			c.fail(path, "Enter a month as YYYY-MM.")
		}
	}
}

func (c *checker) length(s *schema, v any, path []any) {
	low, high := s.MinLength, s.MaxLength
	if s.Type == "array" {
		low, high = s.MinItems, s.MaxItems
	}
	var n int
	var what, unit string
	switch t := v.(type) {
	case string:
		n, what, unit = js.Len(t), "string", "characters"
	case []any:
		n, what, unit = len(t), "array", "items"
	default:
		return
	}
	atLeast, atMost := ">=", "<="
	if low != nil && high != nil && *low == *high {
		atLeast, atMost = "exactly ", "exactly "
	}
	if low != nil && n < *low {
		c.fail(path, fmt.Sprintf("Too small: expected %s to have %s%d %s", what, atLeast, *low, unit))
	}
	if high != nil && n > *high {
		c.fail(path, fmt.Sprintf("Too big: expected %s to have %s%d %s", what, atMost, *high, unit))
	}
}

func (c *checker) object(s *schema, o map[string]any, path []any) {
	typed := true
	for _, p := range s.Properties {
		value, has := o[p.name]
		if !has && !slices.Contains(s.Required, p.name) {
			continue
		}
		typed = c.check(p.schema, value, has, append(slices.Clone(path), p.name)) && typed
	}
	var unknown []string
	for _, k := range jsonx.SortedKeys(o) {
		if !slices.ContainsFunc(s.Properties, func(p property) bool { return p.name == k }) {
			unknown = append(unknown, `"`+k+`"`)
		}
	}
	if len(unknown) == 1 {
		c.fail(path, "Unrecognized key: "+unknown[0])
	} else if len(unknown) > 1 {
		c.fail(path, "Unrecognized keys: "+strings.Join(unknown, ", "))
	}
	// A change of a payment in a list must change something; alone, the tool says so itself.
	_, category := o["categoryId"]
	_, note := o["note"]
	if _, change := o["paymentId"]; change && len(path) > 0 && typed && !category && !note {
		c.fail(path, nothingToChange)
	}
}
