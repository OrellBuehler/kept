package paperless

import (
	"math"
	"strconv"
)

// shape remembers the first place where an answer of Paperless is not what it
// should be; the message names it as a dotted path.
type shape struct {
	bad bool
	at  string
}

// value is one place of an answer. present is false for a missing member.
type value struct {
	v       any
	at      string
	present bool
}

func (s *shape) fail(v value) {
	if !s.bad {
		s.bad, s.at = true, v.at
	}
}

func (v value) child(key string, c any, present bool) value {
	if v.at != "" {
		key = v.at + "." + key
	}
	return value{c, key, present}
}

// object returns a reader of the members of an object.
func (s *shape) object(v value) func(key string) value {
	m, ok := v.v.(map[string]any)
	if !ok {
		s.fail(v)
		return func(string) value { return value{} }
	}
	return func(key string) value {
		c, present := m[key]
		return v.child(key, c, present)
	}
}

func (s *shape) list(v value) []value {
	l, ok := v.v.([]any)
	if !ok {
		s.fail(v)
		return nil
	}
	out := make([]value, len(l))
	for i, c := range l {
		out[i] = v.child(strconv.Itoa(i), c, true)
	}
	return out
}

func (s *shape) string(v value) string {
	t, ok := v.v.(string)
	if !ok {
		s.fail(v)
	}
	return t
}

// nullishString is a text that may be missing or null.
func (s *shape) nullishString(v value) *string {
	if v.v == nil {
		return nil
	}
	t := s.string(v)
	return &t
}

func (s *shape) number(v value) float64 {
	n, ok := v.v.(float64)
	if !ok {
		s.fail(v)
	}
	return n
}

func (s *shape) int(v value) int64 {
	n := s.number(v)
	if n != math.Trunc(n) || math.Abs(n) > 1<<53-1 {
		s.fail(v)
	}
	return int64(n)
}

type listPage[T any] struct {
	next    string
	results []T
}

func readPage[T any](s *shape, v value, item func(*shape, value) T) listPage[T] {
	get := s.object(v)
	out := listPage[T]{results: []T{}}
	if s.bad {
		return out
	}
	if count := get("count"); count.present {
		s.number(count)
	}
	if next := s.nullishString(get("next")); next != nil {
		out.next = *next
	}
	for _, r := range s.list(get("results")) {
		out.results = append(out.results, item(s, r))
	}
	return out
}
