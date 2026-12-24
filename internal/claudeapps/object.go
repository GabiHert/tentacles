package claudeapps

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
)

// object is a JSON object that keeps the order of its keys and the text of its
// values, so that writing it back changes nothing that was not edited.
type object []member

type member struct {
	key string
	val json.RawMessage // compact
}

func parseObject(text []byte) (object, error) {
	var compact bytes.Buffer
	if err := json.Compact(&compact, text); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(&compact)
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errors.New("not an object")
	}
	var o object
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		m := member{key: t.(string)}
		if err := dec.Decode(&m.val); err != nil {
			return nil, err
		}
		o = append(o, m)
	}
	return o, nil
}

// get returns the last value of key, the one a reader of the file sees.
func (o object) get(key string) (json.RawMessage, bool) {
	for _, m := range slices.Backward(o) {
		if m.key == key {
			return m.val, true
		}
	}
	return nil, false
}

// set replaces key where it is, or adds it at the end.
func (o *object) set(key string, val json.RawMessage) {
	found := false
	for i := range *o {
		if (*o)[i].key == key {
			(*o)[i].val, found = val, true
		}
	}
	if !found {
		*o = append(*o, member{key, val})
	}
}

func (o *object) remove(key string) {
	*o = slices.DeleteFunc(*o, func(m member) bool { return m.key == key })
}

func (o object) raw() json.RawMessage {
	b := []byte{'{'}
	for i, m := range o {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(append(append(b, encode(m.key)...), ':'), m.val...)
	}
	return append(b, '}')
}

func (o object) indented() ([]byte, error) {
	var out bytes.Buffer
	if err := json.Indent(&out, o.raw(), "", "  "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}

// encode is json.Marshal without escaping <, > and &.
func encode(v any) json.RawMessage {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v) // strings and string slices cannot fail
	return bytes.TrimRight(b.Bytes(), "\n")
}
