// Package pyjson is what the stored JSON texts need to be what Python wrote: an object of strings that keeps the order
// its keys came in (a Python dict does; a Go map does not), and json.dumps's way of writing it (", " and ": ", every
// character beyond ASCII as \uXXXX).
package pyjson

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf16"
)

// Map is an object of strings in the order its keys were first set, as a Python dict is.
type Map struct {
	keys   []string
	values map[string]string
}

// NewMap is an empty map.
func NewMap() *Map { return &Map{values: map[string]string{}} }

// Get is the value of key.
func (m *Map) Get(key string) (string, bool) {
	value, ok := m.values[key]
	return value, ok
}

// Set puts value at key: a new key goes last, an old one keeps its place.
func (m *Map) Set(key, value string) {
	if _, ok := m.values[key]; !ok {
		m.keys = append(m.keys, key)
	}
	m.values[key] = value
}

// Delete takes key out (nothing if it isn't there).
func (m *Map) Delete(key string) {
	if _, ok := m.values[key]; !ok {
		return
	}
	delete(m.values, key)
	for i, k := range m.keys {
		if k == key {
			m.keys = append(m.keys[:i:i], m.keys[i+1:]...)
			break
		}
	}
}

// Keys are the keys in their order.
func (m *Map) Keys() []string { return append([]string(nil), m.keys...) }

// Len is the number of keys.
func (m *Map) Len() int { return len(m.keys) }

// Equal tells whether both have the same keys and values (the order doesn't count, as with dicts).
func (m *Map) Equal(other *Map) bool {
	if m.Len() != other.Len() {
		return false
	}
	for k, v := range m.values {
		if w, ok := other.values[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// MarshalJSON writes the compact form, in order (what an answer carries).
func (m *Map) MarshalJSON() ([]byte, error) {
	var out bytes.Buffer
	out.WriteByte('{')
	for i, k := range m.keys {
		if i > 0 {
			out.WriteByte(',')
		}
		key, _ := json.Marshal(k)
		value, _ := json.Marshal(m.values[k])
		out.Write(key)
		out.WriteByte(':')
		out.Write(value)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

// Dumps is json.dumps(dict): what is stored.
func (m *Map) Dumps() string {
	var out strings.Builder
	out.WriteByte('{')
	for i, k := range m.keys {
		if i > 0 {
			out.WriteString(", ")
		}
		out.WriteString(Quote(k))
		out.WriteString(": ")
		out.WriteString(Quote(m.values[k]))
	}
	out.WriteByte('}')
	return out.String()
}

// Quote is json.dumps(text): in double quotes, with everything beyond ASCII written as \uXXXX.
func Quote(text string) string {
	var out strings.Builder
	out.WriteByte('"')
	for _, r := range text {
		switch {
		case r == '"':
			out.WriteString(`\"`)
		case r == '\\':
			out.WriteString(`\\`)
		case r == '\n':
			out.WriteString(`\n`)
		case r == '\r':
			out.WriteString(`\r`)
		case r == '\t':
			out.WriteString(`\t`)
		case r == '\b':
			out.WriteString(`\b`)
		case r == '\f':
			out.WriteString(`\f`)
		case r < 0x20:
			fmt.Fprintf(&out, `\u%04x`, r)
		case r <= 0x7f:
			out.WriteRune(r)
		case r > 0xffff:
			high, low := utf16.EncodeRune(r)
			fmt.Fprintf(&out, `\u%04x\u%04x`, high, low)
		default:
			fmt.Fprintf(&out, `\u%04x`, r)
		}
	}
	out.WriteByte('"')
	return out.String()
}

// Pair is one member of a JSON object.
type Pair struct {
	Key   string
	Value json.RawMessage
}

// Members are the members of a JSON object in the order they came, as Python's json.loads builds a dict: of a key
// that comes twice the last value counts, at the first one's place. ok is false when body isn't one JSON object.
func Members(body []byte) (pairs []Pair, ok bool) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	token, err := decoder.Token()
	if delim, isDelim := token.(json.Delim); err != nil || !isDelim || delim != '{' {
		return nil, false
	}
	at := map[string]int{}
	for decoder.More() {
		token, err := decoder.Token()
		key, isString := token.(string)
		if err != nil || !isString {
			return nil, false
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, false
		}
		if i, seen := at[key]; seen {
			pairs[i].Value = value
		} else {
			at[key] = len(pairs)
			pairs = append(pairs, Pair{key, value})
		}
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') {
		return nil, false
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, false
	}
	return pairs, true
}

// ParseMap reads a stored object of strings. Members whose value isn't a string are left out (Python keeps them, and
// every use of them finds that nothing in the catalogues is equal to them). ok is false when text isn't a JSON object.
func ParseMap(text string) (m *Map, ok bool) {
	pairs, ok := Members([]byte(text))
	if !ok {
		return nil, false
	}
	m = NewMap()
	for _, p := range pairs {
		var value *string
		if json.Unmarshal(p.Value, &value) == nil && value != nil {
			m.Set(p.Key, *value)
		}
	}
	return m, true
}

// Changes is an object of strings and nulls, in the order its keys came: what a request asks to put on or take off.
type Changes struct {
	Keys   []string
	Values map[string]*string
}

// UnmarshalJSON reads the object in order (Members).
func (c *Changes) UnmarshalJSON(body []byte) error {
	pairs, ok := Members(body)
	if !ok {
		return fmt.Errorf("pyjson: not an object")
	}
	c.Keys, c.Values = nil, map[string]*string{}
	for _, p := range pairs {
		var value *string
		if err := json.Unmarshal(p.Value, &value); err != nil {
			return err
		}
		c.Keys = append(c.Keys, p.Key)
		c.Values[p.Key] = value
	}
	return nil
}

// DumpsBools is json.dumps(list of bools): "[true, false]", what the lessons store.
func DumpsBools(list []bool) string {
	var out strings.Builder
	out.WriteByte('[')
	for i, b := range list {
		if i > 0 {
			out.WriteString(", ")
		}
		if b {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	}
	out.WriteByte(']')
	return out.String()
}

// DumpsStrings is json.dumps(list of str): `["a", "\u00e4"]`.
func DumpsStrings(list []string) string {
	var out strings.Builder
	out.WriteByte('[')
	for i, s := range list {
		if i > 0 {
			out.WriteString(", ")
		}
		out.WriteString(Quote(s))
	}
	out.WriteByte(']')
	return out.String()
}
