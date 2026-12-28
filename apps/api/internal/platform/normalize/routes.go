package normalize

import (
	"kun-galgame-patch-api/internal/infrastructure/httpapi"
)

func (h *Handler) Register(r httpapi.Router) {
	httpapi.Post(r, "/bot/normalize-jobs/claim", "Lease files to normalize", h.Claim)
	httpapi.Post(r, "/bot/normalize-jobs/{id}/complete", "Hand in a normalized file", h.Complete)
	httpapi.Post(r, "/bot/normalize-jobs/{id}/fail", "Give a file up", h.Fail)
	httpapi.Get(r, "/bot/normalize-jobs/comments", "List the files whose archive comment is unread", h.CommentSources)
	httpapi.Post(r, "/bot/normalize-jobs/{id}/comment", "Record a file's archive comment", h.RecordComment)
}
