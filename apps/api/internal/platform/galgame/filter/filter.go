// Package filter is what a reader lays over every list of works: the query
// parameters useApi appends to each request, whichever page makes it.
package filter

import (
	"kun-galgame-patch-api/pkg/catalogv2"
	"kun-galgame-patch-api/pkg/errors"
)

const (
	SFW  = "sfw"
	NSFW = "nsfw"
	All  = "all"
)

type Audience struct {
	ContentLimit string `query:"content_limit" enum:"sfw,nsfw,all" doc:"Which works the reader has opened; sfw when absent"`
}

func (a Audience) Limited() string {
	if a.ContentLimit == "" {
		return SFW
	}
	return a.ContentLimit
}

type Empties struct {
	IncludeEmpty bool `query:"include_empty" doc:"Keep works that have no patch resource"`
}

type Tags struct {
	ExcludeTagIDs   string `query:"exclude_tag_ids" doc:"Comma-separated tags to leave out, each on its own"`
	ExcludeTagTrees string `query:"exclude_tag_trees" doc:"Comma-separated tags to leave out with everything below them"`
}

func (t Tags) Exclusion() (catalogv2.TagExclusion, error) {
	e, err := catalogv2.ParseTagExclusion(t.ExcludeTagIDs, t.ExcludeTagTrees)
	if err != nil {
		return catalogv2.TagExclusion{}, errors.ErrBadRequest("最多屏蔽 100 个标签")
	}
	return e, nil
}
