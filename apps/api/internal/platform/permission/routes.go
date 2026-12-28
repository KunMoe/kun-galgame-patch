package permission

import (
	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/pkg/perm"
)

func (h *Handler) Register(r httpapi.Router) {
	httpapi.Get(r.Tag("auth").User(), "/auth/me/permissions", "List what the reader may do", h.Mine)
}

func (h *Handler) RegisterAdmin(r httpapi.Router) {
	r = r.Need(perm.PermissionManage)
	httpapi.Get(r, "/admin/permission", "Read every role's permissions", h.GetMatrix)
	httpapi.Put(r, "/admin/permission/role", "Change what roles may do", h.UpdateRoles)
	httpapi.Get(r, "/admin/permission/users", "List users with permissions of their own", h.GetOverridden)
	httpapi.Get(r, "/admin/permission/user/{id}", "Read a user's permissions", h.GetUser)
	httpapi.Put(r, "/admin/permission/user/{id}", "Replace a user's own permissions", h.ReplaceUser)
	httpapi.Get(r, "/admin/permission/change", "List permission changes", h.GetChanges)
}
