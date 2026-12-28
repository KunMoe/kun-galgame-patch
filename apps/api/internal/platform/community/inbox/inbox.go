package inbox

import (
	"context"
	"log/slog"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/cronstate"
	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/community/anchor"
	"kun-galgame-patch-api/internal/platform/community/inbox/sqlcgen"
	"kun-galgame-patch-api/pkg/communityclient"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	feedCronName = "community_notification_feed"
	feedPageSize = 500
	feedMaxPages = 20
	readChunk    = 100
	mentionBatch = 100
)

type Inbox struct {
	community *communityclient.Client
	anchors   *anchor.Resolver
	pool      *pgxpool.Pool
	q         *sqlcgen.Queries
	localIDs  func([]int64) (map[int64]struct{}, error)
}

func New(community *communityclient.Client, anchors *anchor.Resolver, pool *pgxpool.Pool) *Inbox {
	return &Inbox{community: community, anchors: anchors, pool: pool, q: sqlcgen.New(pool)}
}

func (in *Inbox) Configured() bool {
	return in != nil && in.community != nil && in.community.Configured()
}

func (in *Inbox) Sync(ctx context.Context) (int, error) {
	if in == nil || !in.Configured() {
		return 0, nil
	}
	after, _, err := cronstate.NewWatermark(in.pool, feedCronName).Load(ctx)
	if err != nil {
		return 0, err
	}
	written := 0
	for page := 0; page < feedMaxPages; page++ {
		feed, err := in.community.NotificationFeed(ctx, after, feedPageSize)
		if err != nil {
			return written, err
		}
		if len(feed.Notifications) == 0 {
			break
		}
		n, err := in.applyPage(ctx, feed.Notifications, feed.NextAfter)
		if err != nil {
			return written, err
		}
		written += n
		if feed.NextAfter <= after || len(feed.Notifications) < feedPageSize {
			break
		}
		after = feed.NextAfter
	}
	return written, nil
}

func (in *Inbox) MarkThreadRead(ctx context.Context, userID int, threadID int64, upTo int32) {
	if in == nil || in.pool == nil || threadID <= 0 {
		return
	}
	if err := in.q.MarkThreadRead(ctx, sqlcgen.MarkThreadReadParams{
		RecipientID: userID, ThreadID: threadID, UpTo: int(upTo),
	}); err != nil {
		slog.Warn("community inbox: mark thread read failed",
			"user_id", userID, "thread_id", threadID, "error", err)
	}
}

func (in *Inbox) ForwardRead(ctx context.Context, userID int, ids []int64) {
	if in == nil || !in.Configured() || len(ids) == 0 {
		return
	}
	for start := 0; start < len(ids); start += readChunk {
		end := min(start+readChunk, len(ids))
		if _, err := in.community.MarkNotificationsRead(ctx, int64(userID), ids[start:end]); err != nil {
			communityclient.LogDegraded(ctx, "community inbox: forward read failed", err, "user_id", userID)
		}
	}
}

type messageRow struct {
	Type           string
	Content        string
	Status         int
	Link           string
	SenderID       *int
	RecipientID    int
	Created        time.Time
	Updated        time.Time
	NotificationID int64
	Seq            int64
	ThreadID       *int64
	PostNumber     *int32
	// Retract deletes the local copy: community emptied the fold (kind 10,
	// item_count 0).
	Retract bool
}

func (in *Inbox) applyPage(ctx context.Context, notes []communityclient.NotificationView, nextAfter int64) (int, error) {
	rows, err := in.plan(ctx, notes)
	if err != nil {
		return 0, err
	}
	err = database.InTx(ctx, in.pool, func(tx pgx.Tx) error {
		q := in.q.WithTx(tx)
		for _, row := range rows {
			if err := write(ctx, q, row); err != nil {
				return err
			}
		}
		return cronstate.NewWatermark(tx, feedCronName).Advance(ctx, nextAfter)
	})
	if err != nil {
		return 0, err
	}
	return len(rows), nil
}

func (in *Inbox) plan(ctx context.Context, notes []communityclient.NotificationView) ([]messageRow, error) {
	follows, activities, comments := partition(notes)
	if len(follows) == 0 && len(activities) == 0 && len(comments) == 0 {
		return nil, nil
	}

	var targets map[anchor.Ref]anchor.Target
	excerpts := map[int64]string{}
	if len(comments) > 0 {
		var err error
		targets, err = in.anchors.ResolveNamed(ctx, distinctRefs(comments))
		if err != nil {
			return nil, err
		}
		excerpts = in.mentionExcerpts(ctx, comments)
	}

	all := make([]communityclient.NotificationView, 0, len(follows)+len(activities)+len(comments))
	all = append(all, follows...)
	all = append(all, activities...)
	all = append(all, comments...)
	users, err := in.lookupUsers(ctx, collectUserIDs(all))
	if err != nil {
		return nil, err
	}

	now := time.Now()
	rows := make([]messageRow, 0, len(all))
	for _, n := range follows {
		if row, ok := followRow(n, users, now); ok {
			rows = append(rows, row)
		}
	}
	for _, n := range activities {
		if n.ItemCount == 0 {
			rows = append(rows, messageRow{NotificationID: n.ID, Seq: n.Seq, Retract: true})
			continue
		}
		if _, ok := users[n.UserID]; ok {
			rows = append(rows, fillRow(n, activityMessage(n), users, now, false))
		}
	}
	for _, n := range comments {
		ref := anchor.Ref{Kind: n.AnchorKind, ID: n.AnchorID}
		target, ok := targets[ref]
		if !ok {
			continue
		}
		// A resource wall whose resource is gone resolves to no game.
		if target.PatchID == 0 {
			continue
		}
		// user_message.recipient_id is a foreign key, and a mention can name
		// someone who has never signed in here.
		if _, ok := users[n.UserID]; !ok {
			continue
		}

		excerpt := ""
		if n.PostID != nil {
			excerpt = excerpts[*n.PostID]
		}
		mapped := messageFor(n, target, excerpt)
		rows = append(rows, commentRow(n, mapped, users, now))
	}
	return rows, nil
}

func followRow(n communityclient.NotificationView, users map[int64]struct{}, now time.Time) (messageRow, bool) {
	if _, ok := users[n.UserID]; !ok {
		return messageRow{}, false
	}
	mapped := followMessage(n)
	return fillRow(n, mapped, users, now, false), true
}

func commentRow(n communityclient.NotificationView, mapped mappedRow, users map[int64]struct{}, now time.Time) messageRow {
	return fillRow(n, mapped, users, now, true)
}

func fillRow(n communityclient.NotificationView, mapped mappedRow, users map[int64]struct{}, now time.Time, withThread bool) messageRow {
	row := messageRow{
		Type:           mapped.Type,
		Content:        mapped.Content,
		Status:         mapped.Status,
		Link:           mapped.Link,
		RecipientID:    int(n.UserID),
		Created:        parseTime(n.UpdatedAt, now),
		Updated:        now,
		NotificationID: n.ID,
		Seq:            n.Seq,
		PostNumber:     n.PostNumber,
	}
	if withThread && n.ThreadID > 0 {
		tid := n.ThreadID
		row.ThreadID = &tid
	}
	if n.ActorID != nil && *n.ActorID > 0 {
		if _, ok := users[*n.ActorID]; ok {
			id := int(*n.ActorID)
			row.SenderID = &id
		}
	}
	return row
}

func (in *Inbox) mentionExcerpts(ctx context.Context, notes []communityclient.NotificationView) map[int64]string {
	ids := make([]int64, 0)
	seen := make(map[int64]struct{})
	for _, n := range notes {
		if n.Kind != communityclient.NotificationKindMentioned || n.PostID == nil || *n.PostID <= 0 {
			continue
		}
		id := *n.PostID
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	out := make(map[int64]string, len(ids))
	for start := 0; start < len(ids); start += mentionBatch {
		end := min(start+mentionBatch, len(ids))
		res, err := in.community.ResolvePosts(ctx, ids[start:end], 0)
		if err != nil {
			communityclient.LogDegraded(ctx, "community inbox: mention excerpt lookup failed", err)
			continue
		}
		for i := range res.Posts {
			p := res.Posts[i].Post
			out[p.ID] = p.ContentRaw
		}
	}
	return out
}

func (in *Inbox) lookupUsers(ctx context.Context, ids []int64) (map[int64]struct{}, error) {
	if in.localIDs != nil {
		return in.localIDs(ids)
	}
	return in.localUserIDs(ctx, ids)
}

func (in *Inbox) localUserIDs(ctx context.Context, ids []int64) (map[int64]struct{}, error) {
	found := make(map[int64]struct{}, len(ids))
	if len(ids) == 0 {
		return found, nil
	}
	rows, err := in.q.ListLocalUserIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range rows {
		found[id] = struct{}{}
	}
	return found, nil
}

func distinctRefs(notes []communityclient.NotificationView) []anchor.Ref {
	seen := make(map[anchor.Ref]struct{}, len(notes))
	refs := make([]anchor.Ref, 0, len(notes))
	for _, n := range notes {
		ref := anchor.Ref{Kind: n.AnchorKind, ID: n.AnchorID}
		if _, ok := seen[ref]; ok {
			continue
		}
		seen[ref] = struct{}{}
		refs = append(refs, ref)
	}
	return refs
}

func collectUserIDs(notes []communityclient.NotificationView) []int64 {
	seen := make(map[int64]struct{})
	ids := make([]int64, 0)
	add := func(id int64) {
		if id <= 0 {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for _, n := range notes {
		add(n.UserID)
		if n.ActorID != nil {
			add(*n.ActorID)
		}
	}
	return ids
}

func parseTime(s string, fallback time.Time) time.Time {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	return fallback
}

func write(ctx context.Context, q *sqlcgen.Queries, row messageRow) error {
	if row.Retract {
		return q.RetractMessage(ctx, sqlcgen.RetractMessageParams{NotificationID: row.NotificationID, Seq: row.Seq})
	}
	var postNumber *int
	if row.PostNumber != nil {
		n := int(*row.PostNumber)
		postNumber = &n
	}
	return q.UpsertMessage(ctx, sqlcgen.UpsertMessageParams{
		Type: row.Type, Content: row.Content, Status: row.Status, Link: row.Link, SenderID: row.SenderID,
		RecipientID: &row.RecipientID, Created: row.Created, Updated: row.Updated,
		NotificationID: &row.NotificationID, Seq: &row.Seq, ThreadID: row.ThreadID, PostNumber: postNumber,
	})
}
