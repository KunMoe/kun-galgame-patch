package repository

import (
	"context"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/message/repository/sqlcgen"
	"kun-galgame-patch-api/internal/platform/user/model"
)

type MessageRepository struct {
	q *sqlcgen.Queries
}

func New(db database.Conn) *MessageRepository {
	return &MessageRepository{q: sqlcgen.New(db)}
}

func (r *MessageRepository) GetMessages(ctx context.Context, recipientID int, msgType string, offset, limit int) ([]model.UserMessage, int64, error) {
	total, err := r.q.CountMessages(ctx, sqlcgen.CountMessagesParams{RecipientID: recipientID, Type: msgType})
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.q.ListMessages(ctx, sqlcgen.ListMessagesParams{
		RecipientID: recipientID, Type: msgType, PageOffset: offset, PageLimit: limit,
	})
	if err != nil {
		return nil, 0, err
	}
	messages := make([]model.UserMessage, 0, len(rows))
	for _, m := range rows {
		messages = append(messages, model.UserMessage{
			ID: m.ID, Type: m.Type, Content: m.Content, Status: m.Status, Link: m.Link,
			SenderID: m.SenderID, RecipientID: m.RecipientID, Created: m.Created, Updated: m.Updated,
		})
	}
	return messages, total, nil
}

func (r *MessageRepository) GetUnreadTypes(ctx context.Context, recipientID int) ([]string, error) {
	return r.q.ListUnreadTypes(ctx, recipientID)
}

// MarkAsRead answers the community notifications among the rows it marked, for
// the caller to pass the read on.
func (r *MessageRepository) MarkAsRead(ctx context.Context, recipientID int, msgType string) ([]int64, error) {
	ids, err := r.q.MarkRead(ctx, sqlcgen.MarkReadParams{RecipientID: recipientID, Type: msgType})
	if err != nil {
		return nil, err
	}
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id != 0 {
			out = append(out, id)
		}
	}
	return out, nil
}

// Notice is a message the site writes to one reader. A zero SenderID is the
// system.
type Notice struct {
	Type        string
	Content     string
	Link        string
	SenderID    int
	RecipientID int
}

func (r *MessageRepository) Create(ctx context.Context, n Notice) error {
	var sender *int
	if n.SenderID != 0 {
		sender = &n.SenderID
	}
	return r.q.CreateMessage(ctx, sqlcgen.CreateMessageParams{
		Type: n.Type, Content: n.Content, Link: n.Link, SenderID: sender, RecipientID: &n.RecipientID,
	})
}

// CreateOnce skips a notice the reader already has from the same sender about
// the same link. onlyUnread lets one they have read come again.
func (r *MessageRepository) CreateOnce(ctx context.Context, n Notice, onlyUnread bool) error {
	return r.q.CreateMessageOnce(ctx, sqlcgen.CreateMessageOnceParams{
		Type: n.Type, Content: n.Content, Link: n.Link, SenderID: n.SenderID, RecipientID: n.RecipientID,
		OnlyUnread: onlyUnread,
	})
}
