package model

import (
	"time"

	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
)

type ChatRoom struct {
	ID              int       `json:"id"`
	Name            string    `json:"name"`
	Link            string    `json:"link"`
	Avatar          string    `json:"avatar"`
	Type            string    `json:"type"`
	LastMessageTime time.Time `json:"last_message_time"`
	Created         time.Time `json:"created"`
	Updated         time.Time `json:"updated"`
}

type RoomSummaryView struct {
	ID              int       `json:"id"`
	Link            string    `json:"link"`
	Type            string    `json:"type"`
	Name            string    `json:"name"`
	Avatar          string    `json:"avatar"`
	AvatarImageHash string    `json:"avatar_image_hash,omitempty"`
	LastMessage     string    `json:"last_message"`
	LastMessageTime time.Time `json:"last_message_time"`
	Created         time.Time `json:"created"`
	Updated         time.Time `json:"updated"`
}

type ChatMember struct {
	ID         int       `json:"id"`
	Role       string    `json:"role"`
	UserID     int       `json:"user_id"`
	ChatRoomID int       `json:"chat_room_id"`
	Created    time.Time `json:"created"`
	Updated    time.Time `json:"updated"`

	User *patchModel.PatchUser `json:"user,omitempty"`
}

type ChatMessage struct {
	ID          int        `json:"id"`
	Content     string     `json:"content"`
	FileURL     string     `json:"file_url"`
	Status      string     `json:"status"`
	DeletedAt   *time.Time `json:"deleted_at"`
	DeletedByID *int       `json:"deleted_by_id"`
	ChatRoomID  int        `json:"chat_room_id"`
	SenderID    int        `json:"sender_id"`
	ReplyToID   *int       `json:"reply_to_id"`
	Created     time.Time  `json:"created"`
	Updated     time.Time  `json:"updated"`

	Sender *patchModel.PatchUser `json:"sender,omitempty"`

	ContentHTML  string             `json:"content_html"`
	Reaction     []ChatReactionView `json:"reaction"`
	QuoteMessage *ChatQuoteView     `json:"quote_message,omitempty"`
}

type ChatReactionView struct {
	ID    int                   `json:"id"`
	Emoji string                `json:"emoji"`
	User  *patchModel.PatchUser `json:"user"`
}

type ChatQuoteView struct {
	ID         int    `json:"id"`
	SenderName string `json:"sender_name"`
	Content    string `json:"content"`
}

type ChatMessageSeen struct {
	ID            int       `json:"id"`
	ChatMessageID int       `json:"chat_message_id"`
	UserID        int       `json:"user_id"`
	ReadAt        time.Time `json:"read_at"`
}

type ChatMessageReaction struct {
	ID            int       `json:"id"`
	Emoji         string    `json:"emoji"`
	ChatMessageID int       `json:"chat_message_id"`
	UserID        int       `json:"user_id"`
	Created       time.Time `json:"created"`
	Updated       time.Time `json:"updated"`
}

type ChatMessageEditHistory struct {
	ID              int       `json:"id"`
	PreviousContent string    `json:"previous_content"`
	ChatMessageID   int       `json:"chat_message_id"`
	EditedAt        time.Time `json:"edited_at"`
}
