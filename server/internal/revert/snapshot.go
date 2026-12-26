package revert

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

// Snapshot is a stored before or after of an entry, its keys in the order they
// were written. Entries of earlier versions may lack fields: a missing one reads
// as nil and is left alone when values are written back.
type Snapshot struct{ members jsonx.Object }

func (s *Snapshot) UnmarshalJSON(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	v, err := decodeValue(d)
	if err != nil {
		return err
	}
	s.members, _ = v.(jsonx.Object)
	return nil
}

func (s Snapshot) JSONObject() jsonx.Object { return s.members }

// decodeValue reads the next value with objects as jsonx.Object.
func decodeValue(d *json.Decoder) (any, error) {
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch x := t.(type) {
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return n, nil
		}
		return x.Float64()
	case json.Delim:
		if x == '[' {
			list := []any{}
			for d.More() {
				v, err := decodeValue(d)
				if err != nil {
					return nil, err
				}
				list = append(list, v)
			}
			_, err = d.Token()
			return list, err
		}
		object := jsonx.Object{}
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return nil, err
			}
			v, err := decodeValue(d)
			if err != nil {
				return nil, err
			}
			object = append(object, jsonx.Member{Key: fmt.Sprint(key), Value: v})
		}
		_, err = d.Token()
		return object, err
	}
	return t, nil
}

func (s *Snapshot) lookup(key string) (any, bool) {
	if s != nil {
		for _, m := range s.members {
			if m.Key == key {
				return m.Value, true
			}
		}
	}
	return nil, false
}

// Get is a field's value, nil when missing.
func (s *Snapshot) Get(key string) any { v, _ := s.lookup(key); return v }

func (s *Snapshot) has(key string) bool { _, ok := s.lookup(key); return ok }

func (s *Snapshot) keys() []string {
	if s == nil {
		return nil
	}
	out := make([]string, len(s.members))
	for i, m := range s.members {
		out[i] = m.Key
	}
	return out
}

func (s *Snapshot) str(key string) string { v, _ := s.Get(key).(string); return v }

func (s *Snapshot) strPtr(key string) *string {
	if v, ok := s.Get(key).(string); ok {
		return &v
	}
	return nil
}

func (s *Snapshot) num(key string) int64 { v, _ := s.Get(key).(int64); return v }

// values is the snapshot as it goes back into an entry.
func (s *Snapshot) values() audit.Snapshot {
	if s == nil {
		return nil
	}
	out := audit.Snapshot{}
	for _, m := range s.members {
		out[m.Key] = m.Value
	}
	return out
}

func (s *Snapshot) without(keys ...string) *Snapshot {
	out := &Snapshot{jsonx.Object{}}
	if s != nil {
		for _, m := range s.members {
			if !slices.Contains(keys, m.Key) {
				out.members = append(out.members, m)
			}
		}
	}
	return out
}

// over is base with the fields of s laid over it.
func (s *Snapshot) over(base audit.Snapshot) audit.Snapshot {
	out := audit.Snapshot{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range s.values() {
		out[k] = v
	}
	return out
}

// into reads a snapshot value into a struct by its json names.
func into[T any](v any) (T, error) {
	var out T
	err := json.Unmarshal(jsonx.Marshal(v), &out)
	return out, err
}

func equal(a, b any) bool { return reflect.DeepEqual(jsonx.Tree(a), jsonx.Tree(b)) }

func (s *Snapshot) set(key string, value any) {
	for i, m := range s.members {
		if m.Key == key {
			s.members[i].Value = value
			return
		}
	}
	s.members = append(s.members, jsonx.Member{Key: key, Value: value})
}
