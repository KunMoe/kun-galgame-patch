package browse

import (
	"context"
	"slices"

	"kun-galgame-patch-api/internal/platform/galgame/filter"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/galgame/enricher"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/userclient"
)

type rankingUser struct {
	ID              int                   `json:"id"`
	Name            string                `json:"name"`
	Avatar          string                `json:"avatar"`
	AvatarImageHash string                `json:"avatar_image_hash"`
	Cosmetics       *userclient.Cosmetics `json:"cosmetics,omitempty"`
	Moemoepoint     int                   `json:"moemoepoint"`
	PatchCount      int64                 `json:"patch_count"`
	ResourceCount   int64                 `json:"resource_count"`
	CommentCount    int64                 `json:"comment_count"`
}

type userRank struct {
	ID            int
	Moemoepoint   int
	PatchCount    int64
	ResourceCount int64
}

// rankUsers takes orderBy as written. With ids it fills in those rows instead,
// for an order SQL cannot see.
//
// The counts are grouped once. As a subquery beside each user they were counted
// for every account before the first sixty could be picked: 2.6 seconds, the
// median in production on 2026-12-29.
func rankUsers(ctx context.Context, db database.Conn, orderBy string, ids []int, limit int) ([]userRank, error) {
	var w database.Where
	only := func(column string) string {
		if ids == nil {
			return ""
		}
		return w.Bind(` AND `+column+` = ANY(?::int[])`, ids)
	}
	sql := `SELECT u.id, u.moemoepoint, coalesce(p.n, 0) AS patch_count, coalesce(r.n, 0) AS resource_count
		FROM "user" u
		LEFT JOIN (SELECT user_id, count(*) AS n FROM patch
			WHERE catalog_deleted_at IS NULL` + only(`user_id`) + ` GROUP BY user_id) p ON p.user_id = u.id
		LEFT JOIN (SELECT user_id, count(*) AS n FROM patch_resource
			WHERE NOT EXISTS (SELECT 1 FROM patch d WHERE d.id = galgame_id AND d.catalog_deleted_at IS NOT NULL)` + only(`user_id`) + `
			GROUP BY user_id) r ON r.user_id = u.id
		WHERE true` + only(`u.id`) + ` ORDER BY ` + orderBy + w.Bind(` LIMIT ?`, limit)
	return database.Rows[userRank](ctx, db, sql, w.Args()...)
}

type getUserRankingInput struct {
	SortBy string `query:"sort_by" default:"moemoepoint"`
}

func (h *Handler) GetUserRanking(ctx context.Context, in *getUserRankingInput) ([]rankingUser, error) {
	const limit = 60
	orderBy := "u.moemoepoint DESC, u.id DESC"
	switch in.SortBy {
	case "patch", "patch_count":
		orderBy = "patch_count DESC, u.moemoepoint DESC, u.id DESC"
	case "resource", "resource_count":
		orderBy = "resource_count DESC, u.moemoepoint DESC, u.id DESC"
	}

	// Comments cannot be ordered in SQL — they live in the community primitive —
	// so that one sort asks the primitive who the top authors are and this query
	// only fills in the rest of their row.
	var board []int
	if in.SortBy == "comment" || in.SortBy == "comment_count" {
		if board = h.comments.AuthorBoard(ctx, limit); len(board) == 0 {
			return []rankingUser{}, nil
		}
	}

	rows, err := rankUsers(ctx, h.db, orderBy, board, limit)
	if err != nil {
		return nil, errors.ErrInternal("")
	}
	if board != nil {
		rank := make(map[int]int, len(board))
		for i, id := range board {
			rank[id] = i
		}
		slices.SortFunc(rows, func(a, b userRank) int { return rank[a.ID] - rank[b.ID] })
	}

	uids := make([]int, 0, len(rows))
	for _, r := range rows {
		uids = append(uids, r.ID)
	}
	briefs := userclient.BriefMapByInt(ctx, h.users, uids)
	commentCounts := h.comments.AuthorCounts(ctx, uids)

	out := make([]rankingUser, 0, len(rows))
	for _, r := range rows {
		ru := rankingUser{
			ID:            r.ID,
			Moemoepoint:   r.Moemoepoint,
			PatchCount:    r.PatchCount,
			ResourceCount: r.ResourceCount,
			CommentCount:  commentCounts[r.ID],
		}
		if b := briefs[r.ID]; b != nil {
			if b.Status != 0 {
				continue
			}
			ru.Name = b.Name
			ru.Avatar = b.Avatar
			ru.AvatarImageHash = b.AvatarImageHash
			ru.Cosmetics = b.Cosmetics
		}
		out = append(out, ru)
	}
	return out, nil
}

type getPatchRankingInput struct {
	filter.Audience
	filter.Empties
	filter.Tags
	SortBy string `query:"sort_by" default:"view"`
}

func (h *Handler) GetPatchRanking(ctx context.Context, in *getPatchRankingInput) ([]enricher.GalgameCard, error) {
	cl := in.Limited()
	exclude, appErr := in.Exclusion()
	if appErr != nil {
		return nil, appErr
	}
	excluded, xerr := h.excludedWorkIDs(ctx, exclude)
	if xerr != nil {
		return nil, response.Upstream(ctx, xerr, "")
	}

	// The sort select offers comment and resource too. Without a case here they
	// fell through to the default and the page served the view ranking under the
	// other label, which reads as "the rankings are all the same".
	column := "view"
	switch in.SortBy {
	case "download":
		column = "download"
	case "favorite", "favorite_by", "favorite_count":
		column = "favorite_count"
	case "comment", "comment_count":
		column = "comment_count"
	case "resource", "resource_count":
		column = "resource_count"
	}

	var w database.Where
	w.And(`patch.status = 0`)
	if !in.IncludeEmpty {
		w.And(`patch.resource_count > 0`)
	}
	patchRepo.WhereListable(&w, cl)
	patchRepo.WhereNotIn(&w, "patch.id", excluded)
	patches, err := h.patches.QueryPatches(ctx, w, patchRepo.Order("patch."+column+" DESC, patch.id DESC"), 0, 60)
	if err != nil {
		return nil, errors.ErrInternal("")
	}
	return enricher.EnrichPatches(ctx, h.galgame, h.users, patches, cl), nil
}
