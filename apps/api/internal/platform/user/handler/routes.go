package handler

import (
	"kun-galgame-patch-api/internal/infrastructure/httpapi"
)

func (h *UserHandler) Register(r httpapi.Router) {
	r = r.Tag("user")
	viewer, user := r.Viewer(), r.User()

	httpapi.Post(user, "/user/check-in", "Check in for the day", h.CheckIn)
	httpapi.Get(user, "/user/search", "Search users by name", h.SearchUsers)
	httpapi.Get(user, "/user/moemoepoint/log", "List the reader's moemoepoint changes", h.GetMoemoepointLog)
	httpapi.Get(user, "/user/creator/status", "Whether the reader can apply as a creator", h.CreatorStatus)
	httpapi.Post(user, "/user/creator/apply", "Apply as a creator", h.CreatorApply)

	httpapi.Get(viewer, "/user/{id}", "Read a profile", h.GetUserInfo)
	httpapi.Get(r, "/user/{id}/floating", "Read a profile card", h.GetUserFloating)
	httpapi.Get(r, "/user/{id}/patch", "List the works a user published", h.GetUserPatches)
	httpapi.Get(r, "/user/{id}/resource", "List a user's patch resources", h.GetUserResources)
	// Viewer is load-bearing here. Since the folder cutover this handler asks
	// the catalog with the reader's own token, and a private folder answers
	// only to its owner. Registered bare it read every shelf as a stranger, and
	// 3953 people were shown an empty 收藏 tab over their own favourites.
	httpapi.Get(viewer, "/user/{id}/favorite", "List a user's favourite works", h.GetUserFavorites)
	httpapi.Get(r, "/user/{id}/contribute", "List the works a user contributed to", h.GetUserContributions)
	httpapi.Get(viewer, "/user/{id}/follower", "List a user's followers", h.GetFollowers)
	httpapi.Get(viewer, "/user/{id}/following", "List who a user follows", h.GetFollowing)

	httpapi.Put(user, "/user/{id}/follow", "Follow a user", h.Follow)
	httpapi.Delete(user, "/user/{id}/follow", "Unfollow a user", h.Unfollow)
	httpapi.Patch(user, "/user/{id}/follow", "Choose which of a followee's activity notifies", h.SetFollowNotify)
}
