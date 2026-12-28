package handler

import (
	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/pkg/perm"
)

func (h *TrustHandler) Register(r httpapi.Router) {
	r = r.Tag("report")
	httpapi.Get(r.User(), "/report/reasons", "List the reasons a report can give", h.GetReasons)
	httpapi.Post(r.User(), "/report/submit", "Report something", h.SubmitReport)
	httpapi.Post(r.MaxBody(16*1024), "/trust/callback", "Apply a disposition decided in the trust service", h.Callback)
}

func (h *TrustHandler) RegisterAdmin(r httpapi.Router) {
	r = r.Need(perm.TrustReview)
	httpapi.Get(r, "/admin/trust/review-items", "List the review queue", h.ListReviewItems)
	httpapi.Get(r, "/admin/trust/review-items/{id}", "Read a queued item", h.GetReviewItem)
	httpapi.Post(r, "/admin/trust/review-items/{id}/claim", "Claim a queued item", h.ClaimReviewItem)
	httpapi.Post(r, "/admin/trust/review-items/{id}/decide", "Decide a queued item", h.DecideReviewItem)
}
