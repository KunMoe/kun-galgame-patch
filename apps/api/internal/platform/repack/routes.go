package repack

import (
	"kun-galgame-patch-api/internal/infrastructure/httpapi"
)

func (h *Handler) Register(r httpapi.Router) {
	httpapi.Put(r, "/bot/resources/{id}/repack", "Attach a repacked file to a resource", h.Attach)
	httpapi.Delete(r, "/bot/resources/{id}/repack", "Withdraw a resource's repacked file", h.Withdraw)
}
