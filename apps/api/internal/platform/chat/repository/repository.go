package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/chat/model"
	"kun-galgame-patch-api/internal/platform/chat/repository/sqlcgen"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	roomGroup   = "GROUP"
	roomPrivate = "PRIVATE"
	roleOwner   = "OWNER"
	roleMember  = "MEMBER"
)

// ChatRepository answers pgx.ErrNoRows for a room or message that is not there.
type ChatRepository struct {
	pool *pgxpool.Pool
	q    *sqlcgen.Queries
}

func New(pool *pgxpool.Pool) *ChatRepository {
	return &ChatRepository{pool: pool, q: sqlcgen.New(pool)}
}

func (r *ChatRepository) inTx(ctx context.Context, fn func(*sqlcgen.Queries) error) error {
	return database.InTx(ctx, r.pool, func(tx pgx.Tx) error { return fn(r.q.WithTx(tx)) })
}

func (r *ChatRepository) FindRoomByLink(ctx context.Context, link string) (*model.ChatRoom, error) {
	return found(r.q.GetRoomByLink(ctx, link))
}

func (r *ChatRepository) FindRoomByID(ctx context.Context, id int) (*model.ChatRoom, error) {
	return found(r.q.GetRoom(ctx, id))
}

func found(row sqlcgen.ChatRoom, err error) (*model.ChatRoom, error) {
	if err != nil {
		return nil, err
	}
	room := roomFromRow(row)
	return &room, nil
}

func (r *ChatRepository) ListRoomsByUser(ctx context.Context, userID int) ([]model.ChatRoom, error) {
	rows, err := r.q.ListUserRooms(ctx, userID)
	return convert(rows, roomFromRow), err
}

func (r *ChatRepository) CreateRoom(ctx context.Context, ownerUID int, name, link, avatar string) (*model.ChatRoom, error) {
	return r.createRoom(ctx, sqlcgen.CreateRoomParams{Name: name, Link: link, Avatar: avatar, Type: roomGroup},
		map[int]string{ownerUID: roleOwner})
}

func (r *ChatRepository) createRoom(ctx context.Context, room sqlcgen.CreateRoomParams, members map[int]string) (*model.ChatRoom, error) {
	var created sqlcgen.ChatRoom
	err := r.inTx(ctx, func(q *sqlcgen.Queries) error {
		var err error
		if created, err = q.CreateRoom(ctx, room); err != nil {
			return err
		}
		for userID, role := range members {
			if err := q.AddMember(ctx, sqlcgen.AddMemberParams{UserID: userID, ChatRoomID: created.ID, Role: role}); err != nil {
				return err
			}
		}
		return nil
	})
	return found(created, err)
}

func (r *ChatRepository) IsMember(ctx context.Context, userID, roomID int) (bool, error) {
	return r.q.IsMember(ctx, sqlcgen.IsMemberParams{UserID: userID, ChatRoomID: roomID})
}

func (r *ChatRepository) AddMember(ctx context.Context, userID, roomID int) error {
	return r.q.AddMember(ctx, sqlcgen.AddMemberParams{UserID: userID, ChatRoomID: roomID, Role: roleMember})
}

func (r *ChatRepository) FindOrCreatePrivateRoom(ctx context.Context, userID, peerUID int) (*model.ChatRoom, error) {
	if userID == peerUID {
		return nil, fmt.Errorf("cannot start a private chat with yourself")
	}
	link := fmt.Sprintf("%d-%d", min(userID, peerUID), max(userID, peerUID))

	room, err := r.FindRoomByLink(ctx, link)
	if err == nil {
		return room, errors.Join(r.AddMember(ctx, userID, room.ID), r.AddMember(ctx, peerUID, room.ID))
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	room, err = r.createRoom(ctx, sqlcgen.CreateRoomParams{Link: link, Type: roomPrivate},
		map[int]string{userID: roleMember, peerUID: roleMember})
	if database.IsUniqueViolation(err) {
		// The peer opened the same room a moment earlier.
		return r.FindRoomByLink(ctx, link)
	}
	return room, err
}

// ListMessages pages a room oldest first: the ones before an id, after one, or
// the newest.
func (r *ChatRepository) ListMessages(ctx context.Context, roomID, after, before, limit int) ([]model.ChatMessage, error) {
	if before <= 0 && after > 0 {
		rows, err := r.q.ListMessagesAfter(ctx, sqlcgen.ListMessagesAfterParams{ChatRoomID: roomID, After: after, PageLimit: limit})
		return convert(rows, messageFromRow), err
	}
	rows, err := r.q.ListMessagesBefore(ctx, sqlcgen.ListMessagesBeforeParams{
		ChatRoomID: roomID, Before: max(before, 0), PageLimit: limit,
	})
	slices.Reverse(rows)
	return convert(rows, messageFromRow), err
}

func (r *ChatRepository) ListMessagesByIDsInRoom(ctx context.Context, roomID int, ids []int) ([]model.ChatMessage, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := r.q.ListRoomMessagesByIDs(ctx, sqlcgen.ListRoomMessagesByIDsParams{ChatRoomID: roomID, Ids: ids})
	return convert(rows, messageFromRow), err
}

func (r *ChatRepository) LatestMessagePerRoom(ctx context.Context, roomIDs []int) (map[int]model.ChatMessage, error) {
	out := map[int]model.ChatMessage{}
	if len(roomIDs) == 0 {
		return out, nil
	}
	rows, err := r.q.ListLatestMessages(ctx, roomIDs)
	for _, row := range rows {
		out[row.ChatRoomID] = messageFromRow(row)
	}
	return out, err
}

func (r *ChatRepository) ListMembers(ctx context.Context, roomID int) ([]model.ChatMember, error) {
	rows, err := r.q.ListMembers(ctx, roomID)
	return convert(rows, func(m sqlcgen.ChatMember) model.ChatMember {
		return model.ChatMember{
			ID: m.ID, Role: m.Role, UserID: m.UserID, ChatRoomID: m.ChatRoomID, Created: m.Created, Updated: m.Updated,
		}
	}), err
}

// CreateMessage writes the row and reads back what the database gave it.
func (r *ChatRepository) CreateMessage(ctx context.Context, m *model.ChatMessage) error {
	return r.inTx(ctx, func(q *sqlcgen.Queries) error {
		row, err := q.CreateMessage(ctx, sqlcgen.CreateMessageParams{
			ChatRoomID: m.ChatRoomID, SenderID: m.SenderID, Content: m.Content, FileURL: m.FileURL,
			ReplyToID: m.ReplyToID, Status: "SENT",
		})
		if err != nil {
			return err
		}
		m.ID, m.Status, m.Created, m.Updated = row.ID, row.Status, row.Created, row.Updated
		return q.TouchRoom(ctx, sqlcgen.TouchRoomParams{ID: m.ChatRoomID, At: m.Created})
	})
}

func (r *ChatRepository) GetMessage(ctx context.Context, id int) (*model.ChatMessage, error) {
	row, err := r.q.GetMessage(ctx, id)
	if err != nil {
		return nil, err
	}
	m := messageFromRow(row)
	return &m, nil
}

func (r *ChatRepository) UpdateMessageContent(ctx context.Context, id int, oldContent, newContent string) error {
	return r.inTx(ctx, func(q *sqlcgen.Queries) error {
		if err := q.CreateEditHistory(ctx, sqlcgen.CreateEditHistoryParams{ChatMessageID: id, PreviousContent: oldContent}); err != nil {
			return err
		}
		return q.UpdateMessage(ctx, sqlcgen.UpdateMessageParams{ID: id, Content: newContent})
	})
}

func (r *ChatRepository) SoftDeleteMessage(ctx context.Context, id, deletedByUID int, at time.Time) error {
	return r.q.DeleteMessage(ctx, sqlcgen.DeleteMessageParams{ID: id, DeletedByID: &deletedByUID, DeletedAt: &at})
}

func (r *ChatRepository) ToggleReaction(ctx context.Context, messageID, userID int, emoji string) (added bool, err error) {
	n, err := r.q.DeleteReaction(ctx, sqlcgen.DeleteReactionParams{ChatMessageID: messageID, UserID: userID, Emoji: emoji})
	if err != nil || n > 0 {
		return false, err
	}
	return true, r.q.CreateReaction(ctx, sqlcgen.CreateReactionParams{ChatMessageID: messageID, UserID: userID, Emoji: emoji})
}

func (r *ChatRepository) ListReactionsByMessageIDs(ctx context.Context, ids []int) ([]model.ChatMessageReaction, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := r.q.ListReactions(ctx, ids)
	return convert(rows, func(x sqlcgen.ChatMessageReaction) model.ChatMessageReaction {
		return model.ChatMessageReaction{
			ID: x.ID, Emoji: x.Emoji, ChatMessageID: x.ChatMessageID, UserID: x.UserID, Created: x.Created, Updated: x.Updated,
		}
	}), err
}

func (r *ChatRepository) GetMessagesByIDs(ctx context.Context, ids []int) ([]model.ChatMessage, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := r.q.ListMessagesByIDs(ctx, ids)
	return convert(rows, messageFromRow), err
}

// MarkSeen skips the ids that are not messages of this room.
func (r *ChatRepository) MarkSeen(ctx context.Context, roomID, userID int, messageIDs []int) error {
	if len(messageIDs) == 0 {
		return nil
	}
	return r.q.MarkSeen(ctx, sqlcgen.MarkSeenParams{ChatRoomID: roomID, UserID: userID, Ids: messageIDs})
}

func convert[A, B any](in []A, fn func(A) B) []B {
	out := make([]B, len(in))
	for i, a := range in {
		out[i] = fn(a)
	}
	return out
}

func roomFromRow(r sqlcgen.ChatRoom) model.ChatRoom {
	return model.ChatRoom{
		ID: r.ID, Name: r.Name, Link: r.Link, Avatar: r.Avatar, Type: r.Type,
		LastMessageTime: r.LastMessageTime, Created: r.Created, Updated: r.Updated,
	}
}

func messageFromRow(m sqlcgen.ChatMessage) model.ChatMessage {
	return model.ChatMessage{
		ID: m.ID, Content: m.Content, FileURL: m.FileURL, Status: m.Status, DeletedAt: m.DeletedAt,
		DeletedByID: m.DeletedByID, ChatRoomID: m.ChatRoomID, SenderID: m.SenderID, ReplyToID: m.ReplyToID,
		Created: m.Created, Updated: m.Updated,
	}
}
