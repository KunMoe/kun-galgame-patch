package handler

import (
	"context"

	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/pkg/response"
)

type tagTree struct {
	Items []galgameClient.TagNode `json:"items"`
}

func (h *PatchHandler) TagDescendants(ctx context.Context, in *httpapi.PathID64) (*tagTree, error) {
	items, err := h.galgame.TagDescendants(ctx, in.ID)
	if err != nil {
		return nil, response.Upstream(ctx, err, "标签不存在")
	}
	return &tagTree{Items: items}, nil
}
