package envconfig

import (
	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/pkg/perm"
)

func (h *Handler) RegisterAdmin(r httpapi.Router) {
	r = r.Need(perm.SettingManage)
	httpapi.Get(r, "/admin/setting/env", "Read the variables this process was configured with", h.Get)
	httpapi.Get(r, "/admin/setting/env/changes", "List changes to stored variables", h.Changes)
	httpapi.Put(r, "/admin/setting/env/{variable}", "Store a variable for the next restart", h.Put)
	httpapi.Delete(r, "/admin/setting/env/{variable}", "Drop a stored variable", h.Delete)
}
