package archive

import (
	"net/http"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
)

func (h *Handler) Register(r httpapi.Router) {
	r = r.Tag("resource").Viewer()
	httpapi.Get(r, "/resource/{id}/files", "List the files inside a resource's archive", h.Files)
	httpapi.Handle(r.Limit("archive-file", 120, time.Minute), http.MethodGet, "/resource/{id}/files/content",
		"Read one file out of a resource's archive", h.FileContent)
}
