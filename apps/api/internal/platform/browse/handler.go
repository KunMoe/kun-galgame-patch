package browse

import (
	"context"

	"kun-galgame-patch-api/internal/infrastructure/database"
	commentService "kun-galgame-patch-api/internal/platform/comment/service"
	"kun-galgame-patch-api/internal/platform/favorite"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"
	"kun-galgame-patch-api/pkg/artifactclient"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/userclient"
)

type Handler struct {
	db        database.Conn
	patches   *patchRepo.PatchRepository
	galgame   *galgameClient.Client
	favorites *favorite.Service
	users     *userclient.Client
	art       *artifactclient.Client
	// comments answers the two things this file still needs from the comment
	// walls now that they live in the community primitive: the home page's
	// newest rows, and how many comments a listed user has written.
	comments CommentSource
}

// CommentSource is the community-backed comment service, narrowed to what the
// mixed lists here ask of it.
type CommentSource interface {
	SiteFeed(ctx context.Context, cursor string, limit int, cl string, db commentService.PatchSummaryDB) (*commentService.FeedPage, error)
	AuthorBoard(ctx context.Context, limit int) []int
	AuthorCounts(ctx context.Context, userIDs []int) map[int]int64
}

func NewHandler(db database.Conn, patches *patchRepo.PatchRepository, galgame *galgameClient.Client, favorites *favorite.Service, users *userclient.Client, art *artifactclient.Client, comments CommentSource) *Handler {
	return &Handler{db: db, patches: patches, galgame: galgame, favorites: favorites, users: users, art: art, comments: comments}
}

func (h *Handler) GetMoyuHasPatch(ctx context.Context, _ *struct{}) ([]string, error) {
	vndbIDs, err := database.Column[string](ctx, h.db, `SELECT DISTINCT p.vndb_id FROM patch p
		JOIN patch_resource r ON r.galgame_id = p.id WHERE p.catalog_deleted_at IS NULL`)
	if err != nil {
		return nil, errors.ErrInternal("")
	}
	return vndbIDs, nil
}
