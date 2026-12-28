package handler

import (
	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/pkg/perm"
)

func (h *DocHandler) Register(r httpapi.Router) {
	r = r.Tag("doc")
	httpapi.Get(r, "/doc/posts", "List published documents by category", h.ListPosts)
	httpapi.Get(r, "/doc/pinned", "List pinned documents", h.ListPinnedPosts)
	httpapi.Get(r, "/doc/post", "Read a document by slug", h.GetPost)
	httpapi.Put(r, "/doc/view", "Count a view of a document", h.IncrementView)
}

func (h *DocHandler) RegisterAdmin(r httpapi.Router) {
	r = r.Need(perm.DocManage)
	httpapi.Get(r, "/admin/doc", "List every document, drafts included", h.AdminListPosts)
	httpapi.Get(r, "/admin/doc/{id}", "Read a document's source", h.AdminGetPost)
	httpapi.Post(r, "/admin/doc", "Create a document", h.CreatePost)
	httpapi.Put(r, "/admin/doc/{id}", "Edit a document", h.UpdatePost)
	httpapi.Delete(r, "/admin/doc/{id}", "Delete a document", h.DeletePost)
}
