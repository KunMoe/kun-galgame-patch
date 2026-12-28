package handler

import (
	"context"
	"regexp"
	"strconv"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/middleware"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/message/dto"
	"kun-galgame-patch-api/internal/platform/message/service"
	patchModel "kun-galgame-patch-api/internal/platform/patch/model"
	userModel "kun-galgame-patch-api/internal/platform/user/model"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
	"kun-galgame-patch-api/pkg/userclient"
)

type MessageHandler struct {
	service *service.MessageService
	users   *userclient.Client
	galgame *galgameClient.Client
}

func New(svc *service.MessageService, users *userclient.Client, galgame *galgameClient.Client) *MessageHandler {
	return &MessageHandler{service: svc, users: users, galgame: galgame}
}

var galgameNameTypes = map[string]bool{
	"favorite":         true,
	"favoriteResource": true,
	"likeResource":     true,
}

// The page moved to /galgame/<id> and every stored link was rewritten with it
// (migration 037), so a regexp still reading /patch/ matched nothing and the
// 84,307 favourite and like notices carrying such a link silently fell back to
// the name frozen into content at write time -- readable, but never translated
// and never refreshed. favoriteResource links are /resource/<id> and have never
// matched here; that type reads as a whole sentence without a name.
var galgameLinkRe = regexp.MustCompile(`^/galgame/(\d+)`)

func (h *MessageHandler) attachGalgameNames(ctx context.Context, msgs []userModel.UserMessage) {
	if h.galgame == nil || len(msgs) == 0 {
		return
	}
	idByIdx := make(map[int]int, len(msgs))
	idSet := make(map[int]struct{})
	for i := range msgs {
		if !galgameNameTypes[msgs[i].Type] {
			continue
		}
		m := galgameLinkRe.FindStringSubmatch(msgs[i].Link)
		if m == nil {
			continue
		}
		id, _ := strconv.Atoi(m[1])
		if id <= 0 {
			continue
		}
		idByIdx[i] = id
		idSet[id] = struct{}{}
	}
	if len(idSet) == 0 {
		return
	}
	ids := make([]int, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}
	briefs, err := h.galgame.GalgameBatch(ctx, ids, "")
	if err != nil {
		return
	}
	nameByID := make(map[int]map[string]string, len(briefs))
	for i := range briefs {
		b := &briefs[i]
		nameByID[b.ID] = map[string]string{
			"en-us":        b.NameEnUs,
			"ja-jp":        b.NameJaJp,
			"zh-cn":        b.NameZhCn,
			"zh-tw":        b.NameZhTw,
			"display_name": b.DisplayName,
			"latin":        b.Latin,
		}
	}
	for idx, id := range idByIdx {
		if n := nameByID[id]; n != nil {
			msgs[idx].GalgameName = n
		}
	}
}

func (h *MessageHandler) attachSenders(ctx context.Context, msgs []userModel.UserMessage) {
	if h.users == nil || len(msgs) == 0 {
		return
	}
	ids := make([]int, 0, len(msgs))
	for i := range msgs {
		if msgs[i].SenderID != nil && *msgs[i].SenderID > 0 {
			ids = append(ids, *msgs[i].SenderID)
		}
	}
	if len(ids) == 0 {
		return
	}
	briefs := userclient.BriefMapByInt(ctx, h.users, ids)
	for i := range msgs {
		if msgs[i].SenderID == nil {
			continue
		}
		if b := briefs[*msgs[i].SenderID]; b != nil {
			msgs[i].Sender = patchModel.NewPatchUser(b)
		}
	}
}

func (h *MessageHandler) GetMessages(ctx context.Context, in *dto.GetMessageRequest) (response.Page[userModel.UserMessage], error) {
	user := middleware.MustGetUser(ctx)
	messages, total, err := h.service.GetMessages(ctx, user.ID, in.Type, in.Page, in.Limit)
	if err != nil {
		return response.Page[userModel.UserMessage]{}, errors.ErrInternal("")
	}

	h.attachSenders(ctx, messages)
	h.attachGalgameNames(ctx, messages)
	return response.PageOf(messages, total), nil
}

func (h *MessageHandler) GetAllMessages(ctx context.Context, in *dto.GetMessageRequest) (response.Page[userModel.UserMessage], error) {
	user := middleware.MustGetUser(ctx)
	messages, total, err := h.service.GetMessages(ctx, user.ID, "", in.Page, in.Limit)
	if err != nil {
		return response.Page[userModel.UserMessage]{}, errors.ErrInternal("")
	}

	h.attachSenders(ctx, messages)
	h.attachGalgameNames(ctx, messages)
	return response.PageOf(messages, total), nil
}

func (h *MessageHandler) GetUnreadTypes(ctx context.Context, _ *struct{}) ([]string, error) {
	user := middleware.MustGetUser(ctx)
	types, err := h.service.GetUnreadTypes(ctx, user.ID)
	if err != nil {
		return nil, errors.ErrInternal("")
	}
	return types, nil
}

type markAsReadInput struct {
	Body dto.ReadMessageRequest
}

func (h *MessageHandler) MarkAsRead(ctx context.Context, in *markAsReadInput) (httpapi.Message, error) {
	user := middleware.MustGetUser(ctx)
	if err := h.service.MarkAsRead(ctx, user.ID, in.Body.Type); err != nil {
		return "", errors.ErrInternal("")
	}

	return "Messages marked as read", nil
}
