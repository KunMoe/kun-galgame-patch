package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/markdown"
	"kun-galgame-patch-api/internal/platform/chat/model"
	"kun-galgame-patch-api/internal/platform/chat/repository"
)

var ErrPrivateMoved = errors.New("private chat moved to NextMoe chat")

type ChatService struct {
	repo         *repository.ChatRepository
	privateMoved bool
}

func New(repo *repository.ChatRepository, privateMoved bool) *ChatService {
	return &ChatService{repo: repo, privateMoved: privateMoved}
}

func (s *ChatService) ListRooms(ctx context.Context, userID int) ([]model.ChatRoom, error) {
	return s.repo.ListRoomsByUser(ctx, userID)
}

// newRoomLink fits chat_room.link, a varchar(17). The 20-character ids used
// before did not, and every group room failed to be created.
func newRoomLink() string { return strings.ToLower(rand.Text()[:16]) }

func (s *ChatService) CreateGroupRoom(ctx context.Context, ownerUID int, name, avatar string) (*model.ChatRoom, error) {
	return s.repo.CreateRoom(ctx, ownerUID, name, newRoomLink(), markdown.NormalizeContentImageURLs(avatar))
}

func (s *ChatService) JoinRoomByLink(ctx context.Context, userID int, link string) (*model.ChatRoom, error) {
	room, err := s.repo.FindRoomByLink(ctx, link)
	if err != nil {
		return nil, err
	}
	return room, s.repo.AddMember(ctx, userID, room.ID)
}

func (s *ChatService) StartPrivateChat(ctx context.Context, userID, peerUID int) (*model.ChatRoom, error) {
	if s.privateMoved {
		return nil, ErrPrivateMoved
	}
	return s.repo.FindOrCreatePrivateRoom(ctx, userID, peerUID)
}

type RoomDetail struct {
	model.ChatRoom
	Member []model.ChatMember `json:"member"`
}

func (s *ChatService) GetRoomDetail(ctx context.Context, userID int, link string) (*RoomDetail, error) {
	room, err := s.resolveRoomForMember(ctx, userID, link)
	if err != nil {
		return nil, err
	}
	members, err := s.repo.ListMembers(ctx, room.ID)
	if err != nil {
		return nil, err
	}
	return &RoomDetail{ChatRoom: *room, Member: members}, nil
}

func (s *ChatService) GetMessages(ctx context.Context, userID int, link string, after, before, limit int) ([]model.ChatMessage, error) {
	room, err := s.resolveRoomForMember(ctx, userID, link)
	if err != nil {
		return nil, err
	}
	return s.repo.ListMessages(ctx, room.ID, after, before, limit)
}

func (s *ChatService) LatestMessagePerRoom(ctx context.Context, roomIDs []int) (map[int]model.ChatMessage, error) {
	return s.repo.LatestMessagePerRoom(ctx, roomIDs)
}

func (s *ChatService) GetMessagesByIDsInRoom(ctx context.Context, userID int, link string, ids []int) ([]model.ChatMessage, error) {
	room, err := s.resolveRoomForMember(ctx, userID, link)
	if err != nil {
		return nil, err
	}
	return s.repo.ListMessagesByIDsInRoom(ctx, room.ID, ids)
}

func (s *ChatService) CreateMessage(ctx context.Context, userID int, link string, content, fileURL string, replyToID *int) (*model.ChatMessage, error) {
	room, err := s.resolveRoomForMember(ctx, userID, link)
	if err != nil {
		return nil, err
	}
	if s.privateMoved && room.Type == "PRIVATE" {
		return nil, ErrPrivateMoved
	}
	if content == "" && fileURL == "" {
		return nil, fmt.Errorf("消息内容不能为空")
	}
	if replyToID != nil {
		target, terr := s.repo.GetMessage(ctx, *replyToID)
		if terr != nil || target.ChatRoomID != room.ID {
			return nil, fmt.Errorf("无效的引用消息")
		}
	}
	msg := &model.ChatMessage{
		ChatRoomID: room.ID,
		SenderID:   userID,
		Content:    markdown.NormalizeContentImageURLs(content),
		FileURL:    fileURL,
		ReplyToID:  replyToID,
		Status:     "SENT",
	}
	if err := s.repo.CreateMessage(ctx, msg); err != nil {
		return nil, err
	}
	return msg, nil
}

func (s *ChatService) UpdateMessage(ctx context.Context, userID, messageID int, newContent string) error {
	m, err := s.repo.GetMessage(ctx, messageID)
	if err != nil {
		return err
	}
	if m.SenderID != userID {
		return fmt.Errorf("仅发送者可以编辑消息")
	}
	if err := s.refuseMovedRoom(ctx, m.ChatRoomID); err != nil {
		return err
	}
	if m.Status == "DELETED" {
		return fmt.Errorf("已删除的消息无法编辑")
	}
	return s.repo.UpdateMessageContent(ctx, m.ID, m.Content, markdown.NormalizeContentImageURLs(newContent))
}

func (s *ChatService) DeleteMessage(ctx context.Context, userID int, isPrivileged bool, messageID int) error {
	m, err := s.repo.GetMessage(ctx, messageID)
	if err != nil {
		return err
	}
	if m.SenderID != userID && !isPrivileged {
		return fmt.Errorf("仅发送者或版主可删除消息")
	}
	if err := s.refuseMovedRoom(ctx, m.ChatRoomID); err != nil {
		return err
	}
	now := time.Now()
	return s.repo.SoftDeleteMessage(ctx, messageID, userID, now)
}

func (s *ChatService) ToggleReaction(ctx context.Context, userID, messageID int, emoji string) (bool, error) {
	m, err := s.repo.GetMessage(ctx, messageID)
	if err != nil {
		return false, err
	}
	ok, err := s.repo.IsMember(ctx, userID, m.ChatRoomID)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, fmt.Errorf("您不是该房间的成员")
	}
	if err := s.refuseMovedRoom(ctx, m.ChatRoomID); err != nil {
		return false, err
	}
	return s.repo.ToggleReaction(ctx, messageID, userID, emoji)
}

func (s *ChatService) MarkSeen(ctx context.Context, userID int, link string, messageIDs []int) error {
	room, err := s.resolveRoomForMember(ctx, userID, link)
	if err != nil {
		return err
	}
	return s.repo.MarkSeen(ctx, room.ID, userID, messageIDs)
}

func (s *ChatService) refuseMovedRoom(ctx context.Context, roomID int) error {
	if !s.privateMoved {
		return nil
	}
	room, err := s.repo.FindRoomByID(ctx, roomID)
	if err != nil {
		return err
	}
	if room.Type == "PRIVATE" {
		return ErrPrivateMoved
	}
	return nil
}

func (s *ChatService) resolveRoomForMember(ctx context.Context, userID int, link string) (*model.ChatRoom, error) {
	room, err := s.repo.FindRoomByLink(ctx, link)
	if err != nil {
		return nil, err
	}
	ok, err := s.repo.IsMember(ctx, userID, room.ID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("您不是该房间的成员")
	}
	return room, nil
}

func (s *ChatService) ReactionsByMessageIDs(ctx context.Context, ids []int) ([]model.ChatMessageReaction, error) {
	return s.repo.ListReactionsByMessageIDs(ctx, ids)
}

func (s *ChatService) MessagesByIDs(ctx context.Context, ids []int) ([]model.ChatMessage, error) {
	return s.repo.GetMessagesByIDs(ctx, ids)
}
