package service

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"kun-galgame-patch-api/pkg/problem"
)

// Parameter parsing shared by every collection on the face. Exported where the
// resource collections, which take no PatchQuery, need the same rule.

// ParseCursor decodes the platform's opaque cursor.
func ParseCursor(q url.Values) (int, *problem.Problem) {
	raw := q.Get("cursor")
	if raw == "" {
		return 0, nil
	}
	invalid := problem.Param(problem.CodeInvalidCursor, "cursor", problem.ReasonInvalidFormat,
		"pass the next_cursor from a previous page of this collection")
	payload, ok := strings.CutPrefix(raw, "cur_")
	if !ok {
		return 0, invalid
	}
	decoded, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return 0, invalid
	}
	n, err := strconv.Atoi(string(decoded))
	if err != nil || n < 0 {
		return 0, invalid
	}
	return n, nil
}

// EncodeCursor mints the platform's opaque cursor, byte for byte the encoding
// infra's collect.EncodeOffset produces.
func EncodeCursor(offset int) *string {
	if offset <= 0 {
		return nil
	}
	out := "cur_" + base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(offset)))
	return &out
}

func ParseInclude(q url.Values, allowed []string) (Includes, *problem.Problem) {
	out := Includes{}
	raw := q.Get("include")
	if raw == "" {
		return out, nil
	}
	for _, token := range strings.Split(raw, ",") {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		if !slices.Contains(allowed, token) {
			return nil, problem.Param(problem.CodeUnknownInclude, "include", problem.ReasonUnknownValue,
				fmt.Sprintf("unknown include %q; this collection offers %s", token, strings.Join(allowed, ", ")))
		}
		out[token] = true
	}
	return out, nil
}

func parseEnumCSV(q url.Values, name string, allowed []string) ([]string, *problem.Problem) {
	raw := q.Get(name)
	if raw == "" {
		return nil, nil
	}
	out := make([]string, 0, 4)
	for _, token := range strings.Split(raw, ",") {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		if !slices.Contains(allowed, token) {
			return nil, problem.Param(problem.CodeUnknownEnumValue, name, problem.ReasonUnknownValue,
				fmt.Sprintf("unknown %s %q; the vocabulary is %s", name, token, strings.Join(allowed, ", ")))
		}
		if !slices.Contains(out, token) {
			out = append(out, token)
		}
	}
	return out, nil
}

func ParseBool(q url.Values, name string, fallback bool) (bool, *problem.Problem) {
	switch q.Get(name) {
	case "":
		return fallback, nil
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, problem.Param(problem.CodeInvalidParameter, name, problem.ReasonInvalidFormat,
			name+" must be true or false")
	}
}

func parseOptionalBool(q url.Values, name string) (*bool, *problem.Problem) {
	if q.Get(name) == "" {
		return nil, nil
	}
	v, err := ParseBool(q, name, false)
	if err != nil {
		return nil, err
	}
	return &v, nil
}
