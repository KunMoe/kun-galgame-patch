package model

import (
	"time"

	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
	"kun-galgame-patch-api/pkg/userclient"
)

type UserMessage struct {
	ID          int       `json:"id"`
	Type        string    `json:"type"`
	Content     string    `json:"content"`
	Status      int       `json:"status"`
	Link        string    `json:"link"`
	SenderID    *int      `json:"sender_id"`
	RecipientID *int      `json:"recipient_id"`
	Created     time.Time `json:"created"`
	Updated     time.Time `json:"updated"`

	Sender *patchModel.PatchUser `json:"sender,omitempty"`

	GalgameName map[string]string `json:"galgame_name,omitempty"`
}

type UserBasic struct {
	ID              int    `json:"id"`
	Name            string `json:"name"`
	Avatar          string `json:"avatar"`
	AvatarImageHash string `json:"avatar_image_hash"`
}

type UserFollowItem struct {
	ID              int                   `json:"id"`
	Name            string                `json:"name"`
	Avatar          string                `json:"avatar"`
	AvatarImageHash string                `json:"avatar_image_hash"`
	Cosmetics       *userclient.Cosmetics `json:"cosmetics,omitempty"`
	IsFollowed      bool                  `json:"is_followed"`
}
