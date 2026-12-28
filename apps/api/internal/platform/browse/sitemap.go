package browse

import (
	"context"

	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
	"kun-galgame-patch-api/pkg/errors"
)

type sitemap struct {
	Galgames  []patchModel.SitemapEntry `json:"galgames"`
	Resources []patchModel.SitemapEntry `json:"resources"`
}

// GetSitemap answers in one request what the web app used to page out of
// /galgame and /resource: about 700 requests in two minutes on every restart,
// while a stop at page 400 still left 7,183 resources out.
func (h *Handler) GetSitemap(ctx context.Context, _ *struct{}) (*sitemap, error) {
	pages, resources, err := h.patches.Sitemap(ctx)
	if err != nil {
		return nil, errors.ErrInternal("")
	}
	return &sitemap{Galgames: pages, Resources: resources}, nil
}
