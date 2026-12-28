package httpapi

import (
	"reflect"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// Seal finishes the document once every operation is registered. huma publishes
// a nil *struct as if it could never be null; encoding/json writes null unless
// the field is omitempty, and the web app's types come from this document.
func (r Router) Seal() {
	registry := r.api.OpenAPI().Components.Schemas
	for name, schema := range registry.Map() {
		// Validation already ignores unknown fields; published, the flag would
		// put an index signature on every generated type.
		schema.AdditionalProperties = nil
		t := registry.TypeFromRef("#/components/schemas/" + name)
		if t == nil {
			continue
		}
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if t.Kind() == reflect.Struct {
			allowNull(schema, t)
		}
	}
}

func allowNull(schema *huma.Schema, t reflect.Type) {
	for i := range t.NumField() {
		f := t.Field(i)
		name, options, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.Anonymous && name == "" {
			embedded := f.Type
			if embedded.Kind() == reflect.Pointer {
				embedded = embedded.Elem()
			}
			if embedded.Kind() == reflect.Struct {
				allowNull(schema, embedded)
			}
			continue
		}
		property := schema.Properties[name]
		if property == nil || property.Ref == "" || f.Type.Kind() != reflect.Pointer || strings.Contains(options, "omitempty") {
			continue
		}
		schema.Properties[name] = &huma.Schema{
			Description: property.Description,
			OneOf:       []*huma.Schema{{Ref: property.Ref}, {Type: "null"}},
		}
	}
}
