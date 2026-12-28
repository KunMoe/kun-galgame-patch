package handler

import (
	"kun-galgame-patch-api/internal/infrastructure/httpapi"
)

func (h *EngagementHandler) Register(r httpapi.Router) {
	r = r.Tag("community").User()
	httpapi.Get(r, "/community/unread", "List the followed walls with something unread", h.Unread)
	httpapi.Post(r, "/community/wall/read", "Mark a wall as read", h.ReadWall)
	httpapi.Post(r, "/community/wall/notification", "Follow or unfollow a wall", h.SetWallNotification)
}

func (h *FollowingHandler) Register(r httpapi.Router) {
	r = r.Tag("community").User()
	httpapi.Get(r, "/community/following", "Read the following feed", h.Groups)
	httpapi.Get(r, "/community/following/unseen", "Count unseen feed entries", h.Unseen)
	httpapi.Put(r, "/community/following/seen", "Mark the feed as seen", h.MarkSeen)
	httpapi.Get(r, "/community/following/group/{id}", "List one feed entry's items", h.GroupItems)
	httpapi.Get(r, "/community/activity-settings", "Read whether the reader's activity is shared", h.ActivitySetting)
	httpapi.Put(r, "/community/activity-settings", "Choose whether the reader's activity is shared", h.SetActivitySetting)
}
