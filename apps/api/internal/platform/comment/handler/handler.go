package handler

import (
	"context"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/comment/service"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/galgame/filter"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/perm"
)

type Handler struct {
	service *service.Service
	galgame *galgameClient.Client
	patches *patchRepo.PatchRepository
}

func New(svc *service.Service, galgame *galgameClient.Client, patches *patchRepo.PatchRepository) *Handler {
	return &Handler{service: svc, galgame: galgame, patches: patches}
}

type WallRequest struct {
	Sort string `query:"sort" enum:"oldest,newest,top"`
	// Cursor is bound to the sort that minted it.
	Cursor string `query:"cursor" maxLength:"256"`
	Limit  int    `query:"limit" minimum:"1" maximum:"50"`
}

func (r WallRequest) query() service.WallQuery {
	return service.WallQuery{Sort: r.Sort, Cursor: r.Cursor, Limit: r.Limit}
}

type createRequest struct {
	Content       string `json:"content" minLength:"1" maxLength:"10007"`
	ReplyToPostID *int64 `json:"reply_to_post_id" required:"false"`
	SubmitKey     string `json:"submit_key" required:"false" maxLength:"64"`
}

type updateRequest struct {
	Content string `json:"content" minLength:"1" maxLength:"10007"`
	Reason  string `json:"reason" required:"false"`
}

type flagRequest struct {
	Reason int32  `json:"reason" required:"false" minimum:"0" maximum:"4"`
	Note   string `json:"note" required:"false" maxLength:"500"`
}

type getPatchCommentsInput struct {
	httpapi.PathID
	WallRequest
	filter.Audience
}

func (h *Handler) GetPatchComments(ctx context.Context, in *getPatchCommentsInput) (*service.Page, error) {
	if !h.gate(ctx, in.ID, in.Limited()) {
		return nil, errors.ErrNotFound("patch not found")
	}

	page, err := h.service.Wall(ctx, service.PatchSurface(in.ID),
		middleware.GetUserID(ctx), in.query())
	if err != nil {
		return nil, fail(ctx, err, onRead)
	}
	return page, nil
}

type getResourceCommentsInput struct {
	WallRequest
	filter.Audience
	httpapi.PathID
}

func (h *Handler) GetResourceComments(ctx context.Context, in *getResourceCommentsInput) (*service.Page, error) {
	surface, err := h.resourceSurface(ctx, in.ID, in.Limited())
	if err != nil {
		return nil, err
	}

	page, err := h.service.Wall(ctx, surface, middleware.GetUserID(ctx), in.query())
	if err != nil {
		return nil, fail(ctx, err, onRead)
	}
	return page, nil
}

type createPatchCommentInput struct {
	httpapi.PathID
	filter.Audience
	Body createRequest
}

func (h *Handler) CreatePatchComment(ctx context.Context, in *createPatchCommentInput) (*service.Item, error) {
	if !h.gate(ctx, in.ID, in.Limited()) {
		return nil, errors.ErrNotFound("patch not found")
	}

	user := middleware.MustGetUser(ctx)
	item, err := h.service.Create(ctx, service.PatchSurface(in.ID), user.ID, in.Body.Content, in.Body.ReplyToPostID, in.Body.SubmitKey)
	if err != nil {
		return nil, fail(ctx, err, onCreate)
	}
	return item, nil
}

type createResourceCommentInput struct {
	filter.Audience
	Body createRequest
	httpapi.PathID
}

func (h *Handler) CreateResourceComment(ctx context.Context, in *createResourceCommentInput) (*service.Item, error) {
	surface, err := h.resourceSurface(ctx, in.ID, in.Limited())
	if err != nil {
		return nil, err
	}

	user := middleware.MustGetUser(ctx)
	item, err := h.service.Create(ctx, surface, user.ID, in.Body.Content, in.Body.ReplyToPostID, in.Body.SubmitKey)
	if err != nil {
		return nil, fail(ctx, err, onCreate)
	}
	return item, nil
}

type updateCommentInput struct {
	httpapi.PathID64
	Body updateRequest
}

func (h *Handler) UpdateComment(ctx context.Context, in *updateCommentInput) (*service.Item, error) {
	user := middleware.MustGetUser(ctx)
	item, err := h.service.Update(ctx, in.ID, user.ID, middleware.Can(ctx, perm.CommentEditAny), in.Body.Content, httpapi.ClampReason(in.Body.Reason))
	if err != nil {
		return nil, fail(ctx, err, onEdit)
	}
	return item, nil
}

type deleteCommentInput struct {
	httpapi.PathID64
	Body *httpapi.Reason
}

func (h *Handler) DeleteComment(ctx context.Context, in *deleteCommentInput) (httpapi.Message, error) {
	user := middleware.MustGetUser(ctx)
	if err := h.service.Delete(ctx, in.ID, user.ID, middleware.Can(ctx, perm.CommentDeleteAny), in.Body.Text()); err != nil {
		return "", fail(ctx, err, onPost)
	}
	return "Comment deleted", nil
}

func (h *Handler) LikeComment(ctx context.Context, in *httpapi.PathID64) (*service.LikeResult, error) {
	return h.setLike(ctx, in.ID, true)
}

func (h *Handler) UnlikeComment(ctx context.Context, in *httpapi.PathID64) (*service.LikeResult, error) {
	return h.setLike(ctx, in.ID, false)
}

func (h *Handler) setLike(ctx context.Context, postID int64, liked bool) (*service.LikeResult, error) {
	res, err := h.service.SetLike(ctx, postID, middleware.MustGetUser(ctx).ID, liked)
	if err != nil {
		return nil, fail(ctx, err, onPost)
	}
	return res, nil
}

type flagCommentInput struct {
	httpapi.PathID64
	Body flagRequest
}

func (h *Handler) FlagComment(ctx context.Context, in *flagCommentInput) (httpapi.Message, error) {
	user := middleware.MustGetUser(ctx)
	if err := h.service.Flag(ctx, in.ID, user.ID, in.Body.Reason, in.Body.Note); err != nil {
		return "", fail(ctx, err, onPost)
	}
	return "举报已提交", nil
}

type commentSource struct {
	Markdown string `json:"markdown"`
}

func (h *Handler) GetCommentMarkdown(ctx context.Context, in *httpapi.PathID64) (*commentSource, error) {
	md, err := h.service.Markdown(ctx, in.ID)
	if err != nil {
		return nil, fail(ctx, err, onPost)
	}
	return &commentSource{Markdown: md}, nil
}

type locateCommentInput struct {
	filter.Audience
	LegacyID int `query:"legacy_id" required:"true" minimum:"1"`
}

// Locate resolves a PRE-CUTOVER comment id. It is addressed by query rather
// than by path so it can never be read as a post id: the two id spaces overlap.
func (h *Handler) LocateComment(ctx context.Context, in *locateCommentInput) (*service.LocateResult, error) {
	res, appErr := h.service.Locate(ctx, in.LegacyID)
	if appErr != nil {
		return nil, appErr
	}
	if !h.gate(ctx, res.GalgameID, in.Limited()) {
		return nil, errors.ErrNotFound("comment not found")
	}
	return res, nil
}

type getGlobalCommentsInput struct {
	filter.Audience
	Cursor string `query:"cursor" maxLength:"256"`
	Limit  int    `query:"limit" minimum:"1" maximum:"50"`
}

// GetGlobalComments is the site-wide newest-comments feed.
func (h *Handler) GetGlobalComments(ctx context.Context, in *getGlobalCommentsInput) (*service.FeedPage, error) {
	page, err := h.service.SiteFeed(ctx, in.Cursor, in.Limit,
		in.Limited(), h.summaryDB())
	if err != nil {
		return nil, fail(ctx, err, onRead)
	}
	return page, nil
}

type searchCommentsInput struct {
	filter.Audience
	Q      string `query:"q" required:"true" minLength:"1" maxLength:"100"`
	Cursor string `query:"cursor" maxLength:"256"`
	Limit  int    `query:"limit" minimum:"1" maximum:"50"`
}

func (h *Handler) SearchComments(ctx context.Context, in *searchCommentsInput) (*service.FeedPage, error) {
	page, err := h.service.Search(ctx, in.Q, in.Cursor, in.Limit,
		in.Limited(), h.summaryDB())
	if err != nil {
		return nil, fail(ctx, err, onRead)
	}
	return page, nil
}

type getUserCommentsInput struct {
	httpapi.PathID
	filter.Audience
	Cursor string `query:"cursor" maxLength:"32"`
	Limit  int    `query:"limit" minimum:"1" maximum:"50"`
}

func (h *Handler) GetUserComments(ctx context.Context, in *getUserCommentsInput) (*service.FeedPage, error) {
	// `cursor`, like every other mixed feed: useCommentFeed sends nothing else,
	// and reading `after` here served page one on every 加载更多.

	page, err := h.service.AuthorFeed(ctx, in.ID, in.Cursor, in.Limit,
		in.Limited(), h.summaryDB())
	if err != nil {
		return nil, fail(ctx, err, onRead)
	}
	return page, nil
}

func (h *Handler) summaryDB() service.PatchSummaryDB { return h.patches }

// gate keeps a wall behind the same content limit the page it belongs to is
// behind: a comment read must not be the way an NSFW game leaks.
func (h *Handler) gate(ctx context.Context, patchID int, contentLimit string) bool {
	if h.galgame == nil {
		return true
	}
	briefs, err := h.galgame.GalgameBatch(ctx, []int{patchID}, contentLimit)
	if err != nil {
		return false
	}
	return len(briefs) > 0
}

func (h *Handler) resourceSurface(ctx context.Context, resourceID int, contentLimit string) (service.Surface, error) {
	ref, err := h.service.ResourceRef(ctx, resourceID)
	if err != nil || ref.Status == 2 {
		return service.Surface{}, errors.ErrNotFound("resource not found")
	}
	if !h.gate(ctx, ref.GalgameID, contentLimit) {
		return service.Surface{}, errors.ErrNotFound("resource not found")
	}
	return service.ResourceSurface(resourceID, ref.GalgameID), nil
}
