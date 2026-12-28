package enricher

import (
	"context"
	stderrors "errors"

	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/upstream"
)

var errNoCatalog = &upstream.Error{Service: "catalog", Kind: upstream.Unavailable, Detail: "the client is not configured"}

// Refusal answers for a work that could not be shown. Every reason used to be a
// 404, so a catalog outage told readers and search engines that all of the
// site's pages were gone.
func Refusal(ctx context.Context, id int, err error) *errors.AppError {
	if stderrors.Is(err, galgameClient.ErrHidden) {
		return errors.ErrWorkHidden(id)
	}
	return response.Upstream(ctx, err, "")
}

// Gate refuses a work the reader's content limit hides: what hangs off a page
// must not be the way an NSFW game leaks.
func Gate(ctx context.Context, galgame *galgameClient.Client, id int, contentLimit string) error {
	if galgame == nil {
		return nil
	}
	if _, err := galgame.GetGalgameBrief(ctx, id, contentLimit); err != nil {
		return Refusal(ctx, id, err)
	}
	return nil
}
