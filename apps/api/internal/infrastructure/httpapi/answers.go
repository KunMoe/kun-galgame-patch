package httpapi

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"reflect"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// Message answers a write that has nothing to return: it is the envelope's
// message, and data is null.
type Message string

const Done Message = "OK"

func (Message) MarshalJSON() ([]byte, error) { return []byte("null"), nil }

func (Message) Schema(huma.Registry) *huma.Schema { return &huma.Schema{Type: "null"} }

// Moved is where an id went when catalog merged its work or entry into another.
type Moved struct {
	MovedTo int64 `json:"moved_to"`
}

// MovedOr answers T, or Moved when MovedTo is set.
type MovedOr[T any] struct {
	Value   T
	MovedTo int64
}

func (m MovedOr[T]) MarshalJSONTo(enc *jsontext.Encoder) error {
	if m.MovedTo != 0 {
		return json.MarshalEncode(enc, Moved{m.MovedTo})
	}
	return json.MarshalEncode(enc, m.Value)
}

func (MovedOr[T]) Schema(r huma.Registry) *huma.Schema {
	return &huma.Schema{OneOf: []*huma.Schema{schemaOf[T](r), schemaOf[Moved](r)}}
}

func schemaOf[T any](r huma.Registry) *huma.Schema {
	t := reflect.TypeFor[T]()
	return r.Schema(t, true, t.Name())
}

// PathID stops where the integer columns do; a larger id failed in the driver.
type PathID struct {
	ID int `path:"id" minimum:"1" maximum:"2147483647"`
}

type PathID64 struct {
	ID int64 `path:"id" minimum:"1"`
}

// Reason is the optional body of a removal, kept for the record.
type Reason struct {
	Reason string `json:"reason" required:"false"`
}

const reasonMaxRunes = 500

func (r *Reason) Text() string {
	if r == nil {
		return ""
	}
	return ClampReason(r.Reason)
}

func ClampReason(s string) string {
	s = strings.TrimSpace(s)
	if runes := []rune(s); len(runes) > reasonMaxRunes {
		return string(runes[:reasonMaxRunes])
	}
	return s
}
