package handler

import (
	"context"
	stderrors "errors"
	"log/slog"
	"strconv"
	"strings"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/infrastructure/markdown"
	"kun-galgame-patch-api/internal/middleware"
	"kun-galgame-patch-api/internal/platform/chat/dto"
	chatModel "kun-galgame-patch-api/internal/platform/chat/model"
	"kun-galgame-patch-api/internal/platform/chat/service"
	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/perm"
	"kun-galgame-patch-api/pkg/userclient"
)

type ChatHandler struct {
	svc   *service.ChatService
	users *userclient.Client
}

func New(svc *service.ChatService, users *userclient.Client) *ChatHandler {
	return &ChatHandler{svc: svc, users: users}
}

func writeError(err error) error {
	if stderrors.Is(err, service.ErrPrivateMoved) {
		return errors.ErrPrivateChatMoved()
	}
	return httpapi.Refused(err, errors.ErrBadRequest)
}

func (h *ChatHandler) attachMessageSenders(ctx context.Context, msgs []chatModel.ChatMessage) {
	uids := make([]int, 0, len(msgs))
	for _, m := range msgs {
		uids = append(uids, m.SenderID)
	}
	briefs := userclient.BriefMapByInt(ctx, h.users, uids)
	for i := range msgs {
		if b := briefs[msgs[i].SenderID]; b != nil {
			msgs[i].Sender = patchModel.NewPatchUser(b)
		}
	}
}

func (h *ChatHandler) attachMemberUsers(ctx context.Context, ms []chatModel.ChatMember) {
	uids := make([]int, 0, len(ms))
	for _, m := range ms {
		uids = append(uids, m.UserID)
	}
	briefs := userclient.BriefMapByInt(ctx, h.users, uids)
	for i := range ms {
		if b := briefs[ms[i].UserID]; b != nil {
			ms[i].User = patchModel.NewPatchUser(b)
		}
	}
}

func (h *ChatHandler) attachOneSender(ctx context.Context, msg *chatModel.ChatMessage) {
	if msg == nil || msg.SenderID == 0 {
		return
	}
	if b := userclient.BriefMapByInt(ctx, h.users, []int{msg.SenderID})[msg.SenderID]; b != nil {
		msg.Sender = patchModel.NewPatchUser(b)
	}
}

func (h *ChatHandler) enrichMessages(ctx context.Context, msgs []chatModel.ChatMessage) {
	if len(msgs) == 0 {
		return
	}

	for i := range msgs {
		if msgs[i].Status == "DELETED" {
			continue
		}
		msgs[i].ContentHTML = markdown.MustRender(msgs[i].Content)
	}

	ids := make([]int, 0, len(msgs))
	replyIDs := make([]int, 0)
	for i := range msgs {
		ids = append(ids, msgs[i].ID)
		if msgs[i].ReplyToID != nil && *msgs[i].ReplyToID > 0 {
			replyIDs = append(replyIDs, *msgs[i].ReplyToID)
		}
	}

	if reactions, err := h.svc.ReactionsByMessageIDs(ctx, ids); err == nil && len(reactions) > 0 {
		ruids := make([]int, 0, len(reactions))
		for _, r := range reactions {
			ruids = append(ruids, r.UserID)
		}
		briefs := userclient.BriefMapByInt(ctx, h.users, ruids)
		byMsg := make(map[int][]chatModel.ChatReactionView, len(msgs))
		for _, r := range reactions {
			byMsg[r.ChatMessageID] = append(byMsg[r.ChatMessageID], chatModel.ChatReactionView{
				ID: r.ID, Emoji: r.Emoji, User: patchModel.NewPatchUser(briefs[r.UserID]),
			})
		}
		for i := range msgs {
			msgs[i].Reaction = byMsg[msgs[i].ID]
		}
	}

	if len(replyIDs) > 0 {
		quoted, err := h.svc.MessagesByIDs(ctx, replyIDs)
		if err == nil && len(quoted) > 0 {
			roomID := msgs[0].ChatRoomID
			qSenderIDs := make([]int, 0, len(quoted))
			for _, q := range quoted {
				if q.ChatRoomID != roomID {
					continue
				}
				qSenderIDs = append(qSenderIDs, q.SenderID)
			}
			qBriefs := userclient.BriefMapByInt(ctx, h.users, qSenderIDs)
			byID := make(map[int]chatModel.ChatQuoteView, len(quoted))
			for _, q := range quoted {
				if q.ChatRoomID != roomID {
					continue
				}
				name := "未知用户"
				if b := qBriefs[q.SenderID]; b != nil {
					name = b.Name
				}
				content := markdown.MustRender(q.Content)
				if q.Status == "DELETED" {
					content = "该消息已删除"
				}
				byID[q.ID] = chatModel.ChatQuoteView{ID: q.ID, SenderName: name, Content: content}
			}
			for i := range msgs {
				if msgs[i].ReplyToID != nil {
					if qv, ok := byID[*msgs[i].ReplyToID]; ok {
						v := qv
						msgs[i].QuoteMessage = &v
					}
				}
			}
		}
	}
}

func (h *ChatHandler) ListRooms(ctx context.Context, _ *struct{}) ([]chatModel.RoomSummaryView, error) {
	user := middleware.MustGetUser(ctx)
	rooms, err := h.svc.ListRooms(ctx, user.ID)
	if err != nil {
		return nil, errors.ErrInternal("")
	}

	roomIDs := make([]int, 0, len(rooms))
	peerUIDs := make([]int, 0)
	peerByRoom := make(map[int]int, len(rooms))
	for i := range rooms {
		roomIDs = append(roomIDs, rooms[i].ID)
		if rooms[i].Type == "PRIVATE" {
			if a, b, ok := parsePrivateLink(rooms[i].Link); ok {
				peer := a
				if peer == user.ID {
					peer = b
				}
				peerByRoom[rooms[i].ID] = peer
				peerUIDs = append(peerUIDs, peer)
			}
		}
	}

	lastMsgs, lmErr := h.svc.LatestMessagePerRoom(ctx, roomIDs)
	if lmErr != nil {
		slog.Warn("LatestMessagePerRoom failed; room list will omit previews", "error", lmErr)
	}
	peerBriefs := userclient.BriefMapByInt(ctx, h.users, peerUIDs)

	out := make([]chatModel.RoomSummaryView, 0, len(rooms))
	for i := range rooms {
		r := &rooms[i]
		v := chatModel.RoomSummaryView{
			ID:              r.ID,
			Link:            r.Link,
			Type:            r.Type,
			Name:            r.Name,
			Avatar:          r.Avatar,
			LastMessageTime: r.LastMessageTime,
			Created:         r.Created,
			Updated:         r.Updated,
		}
		if r.Type == "PRIVATE" {
			if b := peerBriefs[peerByRoom[r.ID]]; b != nil {
				v.Name = b.Name
				v.Avatar = b.Avatar
				v.AvatarImageHash = b.AvatarImageHash
			} else {
				v.Name = "未知用户"
			}
		}
		if lm, ok := lastMsgs[r.ID]; ok {
			v.LastMessage = previewMessage(&lm)
		}
		out = append(out, v)
	}
	return out, nil
}

func parsePrivateLink(link string) (a, b int, ok bool) {
	parts := strings.SplitN(link, "-", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	x, e1 := strconv.Atoi(parts[0])
	y, e2 := strconv.Atoi(parts[1])
	if e1 != nil || e2 != nil {
		return 0, 0, false
	}
	return x, y, true
}

func previewMessage(m *chatModel.ChatMessage) string {
	if m.Status == "DELETED" {
		return "[消息已撤回]"
	}
	s := m.Content
	if s == "" && m.FileURL != "" {
		return "[图片]"
	}
	if strings.HasPrefix(s, "![sticker](") {
		return "[贴纸]"
	}
	runes := []rune(s)
	if len(runes) > 30 {
		return string(runes[:30]) + "…"
	}
	return s
}

type createRoomInput struct {
	Body dto.CreateRoomRequest
}

func (h *ChatHandler) CreateRoom(ctx context.Context, in *createRoomInput) (*chatModel.ChatRoom, error) {
	user := middleware.MustGetUser(ctx)
	room, err := h.svc.CreateGroupRoom(ctx, user.ID, in.Body.Name, in.Body.Avatar)
	if err != nil {
		return nil, httpapi.Refused(err, errors.ErrBadRequest)
	}
	return room, nil
}

type getRoomDetailInput struct {
	Link string `path:"link"`
}

func (h *ChatHandler) GetRoomDetail(ctx context.Context, in *getRoomDetailInput) (*service.RoomDetail, error) {
	user := middleware.MustGetUser(ctx)
	detail, err := h.svc.GetRoomDetail(ctx, user.ID, in.Link)
	if err != nil {
		return nil, httpapi.Refused(err, errors.ErrBadRequest)
	}
	h.attachMemberUsers(ctx, detail.Member)
	return detail, nil
}

type joinRoomInput struct {
	Body dto.JoinRoomRequest
}

func (h *ChatHandler) JoinRoom(ctx context.Context, in *joinRoomInput) (*chatModel.ChatRoom, error) {
	user := middleware.MustGetUser(ctx)
	room, err := h.svc.JoinRoomByLink(ctx, user.ID, in.Body.Link)
	if err != nil {
		return nil, httpapi.Refused(err, errors.ErrBadRequest)
	}
	return room, nil
}

type startPrivateInput struct {
	Body dto.StartPrivateChatRequest
}

func (h *ChatHandler) StartPrivate(ctx context.Context, in *startPrivateInput) (*chatModel.ChatRoom, error) {
	user := middleware.MustGetUser(ctx)
	if in.Body.PeerUID == user.ID {
		return nil, errors.ErrBadRequest("不能给自己发消息")
	}
	room, err := h.svc.StartPrivateChat(ctx, user.ID, in.Body.PeerUID)
	if err != nil {
		return nil, writeError(err)
	}
	return room, nil
}

type listMessagesInput struct {
	dto.ListMessagesQuery
	Link string `path:"link"`
}

func (h *ChatHandler) ListMessages(ctx context.Context, in *listMessagesInput) ([]chatModel.ChatMessage, error) {
	user := middleware.MustGetUser(ctx)
	if in.Limit == 0 {
		in.Limit = 30
	}

	var msgs []chatModel.ChatMessage
	var err error
	if ids := parseCSVInts(in.IDs); len(ids) > 0 {
		msgs, err = h.svc.GetMessagesByIDsInRoom(ctx, user.ID, in.Link, ids)
	} else {
		msgs, err = h.svc.GetMessages(ctx, user.ID, in.Link, in.After, in.Before, in.Limit)
	}
	if err != nil {
		return nil, httpapi.Refused(err, errors.ErrBadRequest)
	}
	h.attachMessageSenders(ctx, msgs)
	h.enrichMessages(ctx, msgs)
	return msgs, nil
}

func parseCSVInts(s string) []int {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		if n, e := strconv.Atoi(strings.TrimSpace(p)); e == nil && n > 0 {
			out = append(out, n)
			if len(out) >= 200 {
				break
			}
		}
	}
	return out
}

type createMessageInput struct {
	Body dto.CreateMessageRequest
	Link string `path:"link"`
}

func (h *ChatHandler) CreateMessage(ctx context.Context, in *createMessageInput) (*chatModel.ChatMessage, error) {
	user := middleware.MustGetUser(ctx)

	msg, err := h.svc.CreateMessage(ctx, user.ID, in.Link, in.Body.Content, in.Body.FileURL, in.Body.ReplyToID)
	if err != nil {
		return nil, writeError(err)
	}
	h.attachOneSender(ctx, msg)
	one := []chatModel.ChatMessage{*msg}
	h.enrichMessages(ctx, one)
	return &one[0], nil
}

type updateMessageInput struct {
	httpapi.PathID
	Body dto.UpdateMessageRequest
}

func (h *ChatHandler) UpdateMessage(ctx context.Context, in *updateMessageInput) (httpapi.Message, error) {
	user := middleware.MustGetUser(ctx)

	if err := h.svc.UpdateMessage(ctx, user.ID, in.ID, in.Body.Content); err != nil {
		return "", writeError(err)
	}
	return "消息已编辑", nil
}

func (h *ChatHandler) DeleteMessage(ctx context.Context, in *httpapi.PathID) (httpapi.Message, error) {
	user := middleware.MustGetUser(ctx)
	if err := h.svc.DeleteMessage(ctx, user.ID, middleware.Can(ctx, perm.ChatMessageDeleteAny), in.ID); err != nil {
		return "", writeError(err)
	}
	return "消息已删除", nil
}

type reactionToggled struct {
	Added bool `json:"added"`
}

type toggleReactionInput struct {
	httpapi.PathID
	Body dto.ReactionRequest
}

func (h *ChatHandler) ToggleReaction(ctx context.Context, in *toggleReactionInput) (*reactionToggled, error) {
	user := middleware.MustGetUser(ctx)

	added, err := h.svc.ToggleReaction(ctx, user.ID, in.ID, in.Body.Emoji)
	if err != nil {
		return nil, writeError(err)
	}
	return &reactionToggled{Added: added}, nil
}

type markSeenInput struct {
	Body dto.SeenRequest
	Link string `path:"link"`
}

func (h *ChatHandler) MarkSeen(ctx context.Context, in *markSeenInput) (httpapi.Message, error) {
	user := middleware.MustGetUser(ctx)
	if err := h.svc.MarkSeen(ctx, user.ID, in.Link, in.Body.MessageIDs); err != nil {
		return "", httpapi.Refused(err, errors.ErrBadRequest)
	}
	return "已标记", nil
}
