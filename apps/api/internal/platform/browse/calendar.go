package browse

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"kun-galgame-patch-api/internal/platform/galgame/filter"

	"kun-galgame-patch-api/internal/middleware"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/galgame/enricher"
	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
	"kun-galgame-patch-api/pkg/catalogv2"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
)

func calendarContentLimits(cl string) []string {
	switch cl {
	case "nsfw":
		return []string{"nsfw"}
	case "all":
		return []string{"sfw", "nsfw"}
	default:
		return []string{"sfw"}
	}
}

func (h *Handler) enrichCalendarItems(ctx context.Context, briefs []galgameClient.GalgameBrief) []enricher.CalendarCard {
	ids := make([]int, 0, len(briefs))
	for i := range briefs {
		if briefs[i].ID > 0 {
			ids = append(ids, briefs[i].ID)
		}
	}
	cards := enricher.EnrichCalendarBriefs(briefs, h.localPatchMap(ctx, ids))

	if uid := middleware.GetUserID(ctx); uid > 0 {
		fav := h.calendarFavoriteSet(ctx, uid, ids)
		for i := range cards {
			if fav[cards[i].ID] {
				cards[i].IsFavorite = true
			}
		}
	}
	return cards
}

// calendarFavoriteSet used to count user_patch_favorite_relation, which the
// 2026-09-07 cutover froze: these hearts went on showing whatever was true
// that day while the game page beside them read the catalog and disagreed.
func (h *Handler) calendarFavoriteSet(ctx context.Context, uid int, ids []int) map[int]bool {
	set := make(map[int]bool, len(ids))
	token := middleware.GetAccessToken(ctx)
	if token == "" || len(ids) == 0 {
		return set
	}
	works := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id > 0 && !patchModel.IsLocalOnly(id) {
			works = append(works, int64(id))
		}
	}
	held, err := h.favorites.HoldsAll(ctx, uid, token, works)
	if err != nil {
		slog.Warn("calendar favorite set failed", "error", err)
		return set
	}
	for _, id := range ids {
		if held[int64(id)] {
			set[id] = true
		}
	}
	return set
}

type calendarMonth struct {
	Month string                            `json:"month"`
	Today string                            `json:"today"`
	Items []enricher.CalendarCard           `json:"items"`
	Meta  galgameClient.GalgameCalendarMeta `json:"meta"`
}

type getGalgameCalendarInput struct {
	filter.Audience
	filter.Tags
	Month string `query:"month" doc:"YYYY-MM; the current month when absent"`
}

func (h *Handler) GetGalgameCalendar(ctx context.Context, in *getGalgameCalendarInput) (*calendarMonth, error) {
	cl := in.Limited()
	month := strings.TrimSpace(in.Month)
	if _, err := time.Parse("2006-01", month); month != "" && err != nil {
		return nil, errors.ErrBadRequest("月份格式应为 YYYY-MM")
	}
	exclude, appErr := in.Exclusion()
	if appErr != nil {
		return nil, appErr
	}

	merged, err := h.fetchCalendarMonth(ctx, month, cl, exclude)
	if err != nil {
		return nil, response.Upstream(ctx, err, "")
	}
	if merged == nil {
		return nil, errors.ErrInternal("调用鲲 Galgame 论坛数据失败")
	}

	return &calendarMonth{Month: merged.Month, Today: merged.Today, Items: h.enrichCalendarItems(ctx, merged.Items), Meta: merged.Meta}, nil
}

func (h *Handler) fetchCalendarMonth(ctx context.Context, month, cl string, exclude catalogv2.TagExclusion) (*galgameClient.GalgameCalendar, error) {
	var merged *galgameClient.GalgameCalendar
	for _, lim := range calendarContentLimits(cl) {
		cal, err := h.galgame.GetGalgameCalendar(ctx, month, lim, exclude)
		if err != nil {
			return nil, err
		}
		if merged == nil {
			merged = cal
			continue
		}
		merged.Items = append(merged.Items, cal.Items...)
		merged.Meta.Count += cal.Meta.Count
		merged.Meta.HasPrev = merged.Meta.HasPrev || cal.Meta.HasPrev
		merged.Meta.HasNext = merged.Meta.HasNext || cal.Meta.HasNext
		merged.Meta.MinMonth = minMonthStr(merged.Meta.MinMonth, cal.Meta.MinMonth)
		merged.Meta.MaxMonth = maxMonthStr(merged.Meta.MaxMonth, cal.Meta.MaxMonth)
	}
	return merged, nil
}

func minMonthStr(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	case b < a:
		return b
	default:
		return a
	}
}

func maxMonthStr(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	case b > a:
		return b
	default:
		return a
	}
}
