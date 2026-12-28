package handler

import (
	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/pkg/perm"
)

func (h *ChatHandler) Register(r httpapi.Router) {
	r = r.Tag("chat").User()
	httpapi.Get(r, "/chat/room", "List the reader's rooms", h.ListRooms)
	httpapi.Post(r.Need(perm.ChatRoomCreate), "/chat/room", "Create a group room", h.CreateRoom)
	httpapi.Post(r, "/chat/room/join", "Join a room by its link", h.JoinRoom)
	httpapi.Post(r, "/chat/room/private", "Open a private room with another user", h.StartPrivate)
	httpapi.Get(r, "/chat/room/{link}", "Read a room and its members", h.GetRoomDetail)
	httpapi.Get(r, "/chat/room/{link}/message", "List a room's messages", h.ListMessages)
	httpapi.Post(r, "/chat/room/{link}/message", "Send a message", h.CreateMessage)
	httpapi.Put(r, "/chat/room/{link}/seen", "Mark messages as seen", h.MarkSeen)
	httpapi.Put(r, "/chat/message/{id}", "Edit a message", h.UpdateMessage)
	httpapi.Delete(r, "/chat/message/{id}", "Withdraw a message", h.DeleteMessage)
	httpapi.Post(r, "/chat/message/{id}/reaction", "Add or remove a reaction", h.ToggleReaction)
}
