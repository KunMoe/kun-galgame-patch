package history

import (
	"kun-galgame-patch-api/internal/infrastructure/httpapi"
)

func (h *Handler) Register(r httpapi.Router) {
	r = r.Tag("history").User()
	httpapi.Get(r, "/history/setting", "Read whether browsing history is kept", h.GetSetting)
	httpapi.Put(r, "/history/setting", "Choose whether browsing history is kept", h.PutSetting)
	httpapi.Get(r, "/history/work", "List the works the reader opened", h.Works)
	httpapi.Get(r, "/history/resource", "List the resources the reader opened", h.Resources)
	httpapi.Put(r, "/history/work/{id}", "Record a visit to a work", h.RecordWork)
	httpapi.Put(r, "/history/resource/{id}", "Record a visit to a resource", h.RecordResource)
	httpapi.Delete(r, "/history", "Clear the history", h.Clear)
}
