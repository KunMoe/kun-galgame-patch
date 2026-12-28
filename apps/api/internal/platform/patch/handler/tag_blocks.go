package handler

import (
	"context"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/pkg/catalogv2"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/upstream"
)

type tagBlockRequest struct {
	Mode string `json:"mode" required:"false" enum:"tree,exact"`
}

func tagBlockErr(ctx context.Context, err error, notFound string) error {
	if upstream.KindOf(err) == upstream.Rejected && !catalogv2.ReauthRequired(err) {
		return errors.ErrValidation("最多屏蔽 100 个标签")
	}
	return catalogErr(ctx, err, notFound)
}

type tagBlockList struct {
	Blocks []catalogv2.TagBlock `json:"blocks"`
}

func (h *PatchHandler) MyTagBlocks(ctx context.Context, _ *struct{}) (*tagBlockList, error) {
	token, appErr := catalogUserToken(ctx)
	if appErr != nil {
		return nil, appErr
	}
	blocks, err := h.galgame.V2().MyTagBlocks(ctx, token)
	if err != nil {
		return nil, tagBlockErr(ctx, err, "")
	}
	return &tagBlockList{Blocks: blocks}, nil
}

func (h *PatchHandler) MyTagBlock(ctx context.Context, in *httpapi.PathID64) (*catalogv2.TagBlock, error) {
	token, appErr := catalogUserToken(ctx)
	if appErr != nil {
		return nil, appErr
	}
	block, err := h.galgame.V2().MyTagBlock(ctx, token, in.ID)
	if err != nil {
		return nil, tagBlockErr(ctx, err, "未屏蔽该标签")
	}
	return block, nil
}

type putTagBlockInput struct {
	httpapi.PathID64
	Body *tagBlockRequest
}

func (h *PatchHandler) PutTagBlock(ctx context.Context, in *putTagBlockInput) (*catalogv2.TagBlock, error) {
	token, appErr := catalogUserToken(ctx)
	if appErr != nil {
		return nil, appErr
	}
	mode := catalogv2.TagBlockTree
	if in.Body != nil && in.Body.Mode != "" {
		mode = in.Body.Mode
	}
	block, err := h.galgame.V2().PutTagBlock(ctx, token, in.ID, mode)
	if err != nil {
		return nil, tagBlockErr(ctx, err, "标签不存在")
	}
	return block, nil
}

func (h *PatchHandler) DeleteTagBlock(ctx context.Context, in *httpapi.PathID64) (*deleted, error) {
	token, appErr := catalogUserToken(ctx)
	if appErr != nil {
		return nil, appErr
	}
	if err := h.galgame.V2().DeleteTagBlock(ctx, token, in.ID); err != nil {
		return nil, tagBlockErr(ctx, err, "未屏蔽该标签")
	}
	return &deleted{Deleted: true}, nil
}
