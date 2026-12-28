package client

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"kun-galgame-patch-api/pkg/catalogv2"
)

// browse opens an entry page the way the site links to it and returns the
// JSON a reader's browser would get for it.
func browse(t *testing.T, c *Client, target string, exclude catalogv2.TagExclusion) (json.RawMessage, error) {
	t.Helper()
	path, rawQuery, _ := strings.Cut(target, "?")
	params, err := url.ParseQuery(rawQuery)
	if err != nil {
		t.Fatal(err)
	}
	number := func(name string, fallback int) int {
		if n, err := strconv.Atoi(params.Get(name)); err == nil {
			return n
		}
		return fallback
	}
	q := MemberQuery{Page: number("page", 1), Limit: number("limit", 24), ContentLimit: params.Get("content_limit"), Exclude: exclude}

	var (
		kind    = strings.Split(path, "/")[1]
		detail  any
		members *Members
	)
	ctx := context.Background()
	switch kind {
	case "tag":
		detail, members, err = c.TagPage(ctx, int64(number("tag_id", 0)), q)
	case "official":
		detail, members, err = c.CompanyPage(ctx, int64(number("official_id", 0)), q)
	case "series":
		detail, members, err = c.SeriesPage(ctx, int64(number("series_id", 0)), q)
	default:
		t.Fatalf("no entry page at %s", target)
	}
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(map[string]any{kind: detail, "galgames": members.Items, "total": members.Total})
	if err != nil {
		t.Fatal(err)
	}
	return raw, nil
}
