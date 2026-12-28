package handler

import (
	"kun-galgame-patch-api/internal/infrastructure/httpapi"
)

func (h *MessageHandler) Register(r httpapi.Router) {
	r = r.Tag("message").User()
	httpapi.Get(r, "/message", "List the reader's notifications", h.GetMessages)
	httpapi.Get(r, "/message/all", "List notifications of every type", h.GetAllMessages)
	httpapi.Get(r, "/message/unread", "Which notification types hold something unread", h.GetUnreadTypes)
	httpapi.Put(r, "/message/read", "Mark one type as read", h.MarkAsRead)
}
