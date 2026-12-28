package handler

import (
	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/pkg/perm"
)

func (h *Handler) Register(r httpapi.Router) {
	r = r.Tag("comment")
	viewer, user := r.Viewer(), r.User()

	httpapi.Get(viewer, "/patch/{id}/comment", "Read a work's comment wall", h.GetPatchComments)
	httpapi.Post(user, "/patch/{id}/comment", "Comment on a work", h.CreatePatchComment)
	httpapi.Get(viewer, "/patch/resource/{id}/comment", "Read a resource's comment wall", h.GetResourceComments)
	httpapi.Post(user, "/patch/resource/{id}/comment", "Comment on a resource", h.CreateResourceComment)

	httpapi.Get(viewer, "/patch/comment/locate", "Find a comment by its id from before the community cutover", h.LocateComment)
	httpapi.Get(viewer, "/patch/comment/{id}", "Read one comment", h.GetComment)
	httpapi.Put(user, "/patch/comment/{id}", "Edit a comment", h.UpdateComment)
	httpapi.Delete(user, "/patch/comment/{id}", "Delete a comment", h.DeleteComment)
	httpapi.Get(r, "/patch/comment/{id}/markdown", "Read a comment's source", h.GetCommentMarkdown)
	httpapi.Get(viewer, "/patch/comment/{id}/replies", "List a comment's replies", h.GetCommentReplies)
	httpapi.Put(user, "/patch/comment/{id}/like", "Like a comment", h.LikeComment)
	httpapi.Delete(user, "/patch/comment/{id}/like", "Take a like back", h.UnlikeComment)
	httpapi.Post(user, "/patch/comment/{id}/flag", "Report a comment", h.FlagComment)
	httpapi.Put(user.Need(perm.CommentPin), "/patch/comment/{id}/pin", "Pin a comment", h.PinComment)
	httpapi.Delete(user.Need(perm.CommentPin), "/patch/comment/{id}/pin", "Unpin a comment", h.UnpinComment)
	httpapi.Post(user.Need(perm.CommentDeleteAny), "/patch/comment/{id}/restore", "Restore a removed comment", h.RestoreComment)

	httpapi.Get(r, "/comment", "List the site's newest comments", h.GetGlobalComments)
	httpapi.Get(r, "/search/comment", "Search comments", h.SearchComments)
	httpapi.Get(r, "/user/{id}/comment", "List a user's comments", h.GetUserComments)
}

// RegisterAdmin has no approve operation: community has no pre-moderation, and
// site_setting never carried an enabled comment_verify.
func (h *Handler) RegisterAdmin(r httpapi.Router) {
	httpapi.Get(r.Need(perm.AdminAccess), "/admin/comment", "Search comments", h.SearchComments)
	httpapi.Get(r.Need(perm.AdminAccess), "/admin/comment/recent", "List the site's newest comments", h.GetGlobalComments)
	httpapi.Put(r.Need(perm.CommentEditAny), "/admin/comment/{id}", "Edit any comment", h.UpdateComment)
	httpapi.Delete(r.Need(perm.CommentDeleteAny), "/admin/comment/{id}", "Delete any comment", h.DeleteComment)
}
