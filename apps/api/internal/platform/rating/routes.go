package rating

import (
	"kun-galgame-patch-api/internal/infrastructure/httpapi"
)

func (h *Handler) Register(r httpapi.Router) {
	r = r.Tag("rating")
	httpapi.Get(r.Viewer(), "/patch/{id}/rating", "List a work's ratings", h.List)
	httpapi.Get(r.User(), "/patch/{id}/record", "Read the reader's play record of a work", h.GetRecord)
	httpapi.Put(r.User(), "/patch/{id}/record", "Write the reader's play record of a work", h.PutRecord)
	httpapi.Delete(r.User(), "/patch/rating/{id}", "Delete a rating", h.Delete)
}

func (h *LibraryHandler) Register(r httpapi.Router) {
	r = r.Tag("rating")
	httpapi.Get(r.User(), "/user/privacy", "Read whether play records are public", h.GetPrivacy)
	httpapi.Patch(r.User(), "/user/privacy", "Choose whether play records are public", h.SetPrivacy)
	httpapi.Get(r.Viewer(), "/user/{id}/library", "List a user's play records", h.Get)
}
