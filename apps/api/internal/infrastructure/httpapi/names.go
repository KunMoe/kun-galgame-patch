package httpapi

import (
	"path"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// Names that mean nothing outside their package.
var vague = map[string]bool{
	"Page": true, "Item": true, "State": true, "Config": true, "Change": true, "Entry": true,
	"Group": true, "Kind": true, "Record": true, "Job": true, "Variable": true, "Matrix": true,
}

// namer names a schema after its Go type, and after its domain as well when the
// name is vague or another domain already has it: CommentPage, RatingItem.
func namer() func(reflect.Type, string) string {
	owners := map[string]reflect.Type{}
	return func(t reflect.Type, hint string) string {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if t.Name() == "" {
			return huma.DefaultSchemaNamer(t, hint)
		}
		name := huma.DefaultSchemaNamer(t, hint)
		if owner, taken := owners[name]; vague[name] || taken && owner != t {
			name = huma.DefaultSchemaNamer(qualified{t}, hint)
		}
		owners[name] = t
		return name
	}
}

type qualified struct{ reflect.Type }

var qualifiedName = regexp.MustCompile(`[\w\-./]+\.\w+`)

// Layer packages say nothing about whose type it is.
var layers = []string{"service", "handler", "model", "dto", "repository", "client"}

func (q qualified) Name() string {
	name := q.Type.Name()
	if !strings.Contains(name, "[") {
		return domainOf(q.PkgPath()) + name
	}
	return qualifiedName.ReplaceAllStringFunc(name, func(arg string) string {
		dot := strings.LastIndex(arg, ".")
		return domainOf(arg[:dot]) + arg[dot+1:]
	})
}

func domainOf(pkg string) string {
	domain := path.Base(pkg)
	if slices.Contains(layers, domain) {
		domain = path.Base(path.Dir(pkg))
	}
	return strings.ToUpper(domain[:1]) + domain[1:]
}
