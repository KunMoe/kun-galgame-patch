// Package jsonb holds the Go side of the jsonb columns.
package jsonb

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
)

// Strings is a jsonb array of strings. SQL NULL and JSON null both read as an
// empty list, and a nil list is written as [] rather than null.
type Strings []string

func (s *Strings) Scan(value any) error {
	var raw []byte
	switch v := value.(type) {
	case nil:
	case []byte:
		raw = v
	case string:
		raw = []byte(v)
	default:
		return fmt.Errorf("jsonb.Strings: cannot scan %T", value)
	}
	if len(raw) == 0 || string(raw) == "null" {
		*s = Strings{}
		return nil
	}
	return json.Unmarshal(raw, s)
}

func (s Strings) Value() (driver.Value, error) {
	if s == nil {
		return "[]", nil
	}
	b, err := json.Marshal([]string(s))
	return string(b), err
}
