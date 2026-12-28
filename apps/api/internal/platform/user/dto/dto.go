package dto

import (
	"kun-galgame-patch-api/internal/platform/user/model"
	"kun-galgame-patch-api/pkg/userclient"
)

// The profile tabs page at 24, the same as every other galgame card grid; a 20
// ceiling answered "Limit length must not be greater than 20" instead.
type GetUserProfileRequest struct {
	Page  int `query:"page" default:"1" minimum:"1" maximum:"1000000"`
	Limit int `query:"limit" minimum:"1" maximum:"24"`
}

type GetFollowListRequest struct {
	Cursor string `query:"cursor"`
	Limit  int    `query:"limit" default:"20" minimum:"1" maximum:"24"`
}

type FollowListResponse struct {
	Items      []model.UserFollowItem `json:"items"`
	NextCursor string                 `json:"next_cursor,omitempty"`
	Total      int64                  `json:"total"`
}

type SearchUserRequest struct {
	Query string `query:"query" required:"true" minLength:"1" maxLength:"20"`
}

type UserInfoResponse struct {
	ID              int                   `json:"id"`
	Name            string                `json:"name"`
	Avatar          string                `json:"avatar"`
	AvatarImageHash string                `json:"avatar_image_hash"`
	Cosmetics       *userclient.Cosmetics `json:"cosmetics,omitempty"`
	Bio             string                `json:"bio"`
	AboutHTML       string                `json:"about_html,omitempty"`
	Roles           []string              `json:"roles"`
	SiteRoles       []string              `json:"site_roles"`
	Moemoepoint     int                   `json:"moemoepoint"`
	FollowerCount   *int                  `json:"follower_count,omitempty"`
	FollowingCount  *int                  `json:"following_count,omitempty"`
	RegisterTime    string                `json:"register_time"`
	PatchCount      int64                 `json:"patch_count"`
	ResourceCount   int64                 `json:"resource_count"`
	CommentCount    int64                 `json:"comment_count"`
	FavoriteCount   int64                 `json:"favorite_count"`
	IsFollowed      bool                  `json:"is_followed"`
	// FollowNotify is the viewer's level toward this user (all | feed), null
	// when the viewer does not follow them.
	FollowNotify *string `json:"follow_notify"`
}

type FollowNotifyRequest struct {
	Notify string `json:"notify" enum:"all,feed"`
}

type FollowNotifyResponse struct {
	Notify string `json:"notify"`
}
