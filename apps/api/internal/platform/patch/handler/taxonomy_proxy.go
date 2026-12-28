package handler

import (
	"context"
	"log/slog"
	"strconv"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/galgame/enricher"
	"kun-galgame-patch-api/internal/platform/galgame/filter"
	"kun-galgame-patch-api/internal/platform/galgame/taxonomyid"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
)

// EntryQuery is the window on an entry's works. The entry's name in the path is
// for the reader's address bar: the id in the query is what finds it.
type EntryQuery struct {
	Name  string `path:"name"`
	Page  int    `query:"page" default:"1" minimum:"1" maximum:"1000000"`
	Limit int    `query:"limit" default:"24" minimum:"1" maximum:"50"`
	filter.Audience
	filter.Tags
}

func (q EntryQuery) members() (galgameClient.MemberQuery, error) {
	exclude, err := q.Exclusion()
	return galgameClient.MemberQuery{Page: q.Page, Limit: q.Limit, ContentLimit: q.ContentLimit, Exclude: exclude}, err
}

type tagInput struct {
	EntryQuery
	TagID string `query:"tag_id" doc:"The tag's catalog id; anything else is a 404"`
}

type tagPage struct {
	Tag      *galgameClient.TagDetail `json:"tag"`
	Galgames []enricher.GalgameCard   `json:"galgames"`
	Total    int64                    `json:"total"`
}

func (h *PatchHandler) TagPage(ctx context.Context, in *tagInput) (httpapi.MovedOr[*tagPage], error) {
	return entryPage(ctx, h, in.EntryQuery, in.TagID, h.galgame.TagPage, func(tag *galgameClient.TagDetail, cards []enricher.GalgameCard, total int64) *tagPage {
		return &tagPage{Tag: tag, Galgames: cards, Total: total}
	})
}

type companyInput struct {
	EntryQuery
	CompanyID string `query:"official_id" doc:"The company's catalog id; anything else is a 404"`
}

type companyPage struct {
	Official *galgameClient.CompanyDetail `json:"official"`
	Galgames []enricher.GalgameCard       `json:"galgames"`
	Total    int64                        `json:"total"`
}

func (h *PatchHandler) CompanyPage(ctx context.Context, in *companyInput) (httpapi.MovedOr[*companyPage], error) {
	return entryPage(ctx, h, in.EntryQuery, in.CompanyID, h.galgame.CompanyPage, func(company *galgameClient.CompanyDetail, cards []enricher.GalgameCard, total int64) *companyPage {
		return &companyPage{Official: company, Galgames: cards, Total: total}
	})
}

type seriesInput struct {
	EntryQuery
	SeriesID string `query:"series_id" doc:"The series' catalog id; anything else is a 404"`
}

type seriesPage struct {
	Series   *galgameClient.SeriesDetail `json:"series"`
	Galgames []enricher.GalgameCard      `json:"galgames"`
	Total    int64                       `json:"total"`
}

func (h *PatchHandler) SeriesPage(ctx context.Context, in *seriesInput) (httpapi.MovedOr[*seriesPage], error) {
	return entryPage(ctx, h, in.EntryQuery, in.SeriesID, h.galgame.SeriesPage, func(series *galgameClient.SeriesDetail, cards []enricher.GalgameCard, total int64) *seriesPage {
		return &seriesPage{Series: series, Galgames: cards, Total: total}
	})
}

func entryPage[D, P any](
	ctx context.Context, h *PatchHandler, q EntryQuery, rawID string,
	read func(context.Context, int64, galgameClient.MemberQuery) (*D, *galgameClient.Members, error),
	page func(*D, []enricher.GalgameCard, int64) *P,
) (httpapi.MovedOr[*P], error) {
	var none httpapi.MovedOr[*P]
	members, err := q.members()
	if err != nil {
		return none, err
	}
	id, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || id <= 0 {
		return none, errors.ErrNotFound("词条不存在")
	}
	detail, found, err := read(ctx, id, members)
	if to, ok := galgameClient.MovedTarget(err); ok {
		return httpapi.MovedOr[*P]{MovedTo: to}, nil
	}
	if err != nil {
		return none, response.Upstream(ctx, err, "词条不存在")
	}
	return httpapi.MovedOr[*P]{Value: page(detail, h.memberCards(ctx, found.Items), found.Total)}, nil
}

// memberCards lays this site's own pages over the works catalog listed.
func (h *PatchHandler) memberCards(ctx context.Context, briefs []galgameClient.GalgameBrief) []enricher.GalgameCard {
	ids := make([]int, 0, len(briefs))
	for i := range briefs {
		if briefs[i].ID > 0 {
			ids = append(ids, briefs[i].ID)
		}
	}
	localPatches, err := h.service.GetPatchesByIDs(ctx, ids)
	if err != nil {
		slog.Warn("拉本地 patch 失败，将走 galgame 仅元信息的降级路径",
			"error", err, "count", len(ids))
	}
	enriched := enricher.EnrichPatches(ctx, h.galgame, h.users, localPatches, "")
	enrichedByID := make(map[int]enricher.GalgameCard, len(enriched))
	for i := range enriched {
		enrichedByID[enriched[i].ID] = enriched[i]
	}

	cards := make([]enricher.GalgameCard, 0, len(briefs))
	for i := range briefs {
		card, ok := enrichedByID[briefs[i].ID]
		if !ok {
			cards = append(cards, enricher.CardFromBrief(&briefs[i]))
			continue
		}
		// The shelf comes from the taxonomy read, not the re-hydrate: this
		// enrichment runs with no content limit (the catalog read above already
		// picked the rows), and a shelf built that way printed 拔作 to a reader
		// browsing 全年龄.
		card.Facet = briefs[i].Facet
		cards = append(cards, card)
	}
	return cards
}

type retiredEntryInput struct {
	httpapi.PathID
	Kind string `path:"kind" enum:"tag,official"`
}

type catalogID struct {
	CatalogID int64 `json:"catalog_id"`
}

func (h *PatchHandler) ResolveTaxonomyID(ctx context.Context, in *retiredEntryInput) (*catalogID, error) {
	if in.Kind == "tag" {
		switch id, verdict := taxonomyid.ResolveTag(in.ID); verdict {
		case taxonomyid.Moved:
			return &catalogID{CatalogID: int64(id)}, nil
		case taxonomyid.Gone:
			return nil, errors.New(410, "该标签已永久退役，没有对应的新词条", 410)
		}
		return nil, errors.ErrNotFound("标签不存在")
	}
	id, found, err := h.galgame.ResolveWikiLabel(ctx, in.ID)
	if err != nil {
		return nil, response.Upstream(ctx, err, "会社不存在")
	}
	if !found {
		return nil, errors.ErrNotFound("会社不存在")
	}
	return &catalogID{CatalogID: id}, nil
}
