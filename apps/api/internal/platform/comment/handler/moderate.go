package handler

import (
	"context"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/comment/service"
	"kun-galgame-patch-api/internal/platform/galgame/filter"
	"kun-galgame-patch-api/pkg/errors"
)

type getCommentInput struct {
	httpapi.PathID64
	filter.Audience
}

func (h *Handler) GetComment(ctx context.Context, in *getCommentInput) (*service.Item, error) {
	item, surface, err := h.service.Post(ctx, in.ID, middleware.GetUserID(ctx))
	if err != nil {
		return nil, fail(ctx, err, onPost)
	}
	if !h.gate(ctx, surface.PatchID, in.Limited()) {
		return nil, errors.ErrNotFound("comment not found")
	}
	return item, nil
}

type getCommentRepliesInput struct {
	httpapi.PathID64
	filter.Audience
	After string `query:"after" maxLength:"10" pattern:"^[0-9]*$"`
	Limit int    `query:"limit" minimum:"1" maximum:"50"`
}

func (h *Handler) GetCommentReplies(ctx context.Context, in *getCommentRepliesInput) (*service.RepliesPage, error) {
	page, surface, err := h.service.Replies(ctx, in.ID, middleware.GetUserID(ctx), in.After, in.Limit)
	if err != nil {
		return nil, fail(ctx, err, onPost)
	}
	if !h.gate(ctx, surface.PatchID, in.Limited()) {
		return nil, errors.ErrNotFound("comment not found")
	}
	return page, nil
}

func (h *Handler) PinComment(ctx context.Context, in *httpapi.PathID64) (*service.Item, error) {
	return h.setPinned(ctx, in.ID, true)
}

func (h *Handler) UnpinComment(ctx context.Context, in *httpapi.PathID64) (*service.Item, error) {
	return h.setPinned(ctx, in.ID, false)
}

func (h *Handler) setPinned(ctx context.Context, postID int64, pinned bool) (*service.Item, error) {
	item, err := h.service.SetPinned(ctx, postID, middleware.MustGetUser(ctx).ID, pinned)
	if err != nil {
		return nil, fail(ctx, err, onPin)
	}
	return item, nil
}

func (h *Handler) RestoreComment(ctx context.Context, in *httpapi.PathID64) (*service.Item, error) {
	item, err := h.service.Restore(ctx, in.ID, middleware.MustGetUser(ctx).ID)
	if err != nil {
		return nil, fail(ctx, err, onRestore)
	}
	return item, nil
}
