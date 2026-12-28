package model

import (
	"time"

	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
)

type AdminLog struct {
	ID      int                   `json:"id"`
	Type    string                `json:"type"`
	Content string                `json:"content"`
	Status  int                   `json:"status"`
	UserID  int                   `json:"user_id"`
	User    *patchModel.PatchUser `json:"user,omitempty"`
	Created time.Time             `json:"created"`
	Updated time.Time             `json:"updated"`
}
