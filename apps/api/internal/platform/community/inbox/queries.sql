-- name: MarkThreadRead :exec
UPDATE user_message SET status = 1, updated = now()
WHERE recipient_id = @recipient_id::int AND community_thread_id = @thread_id::bigint AND status = 0
  AND type IN ('comment', 'mention', 'commentWatch') AND community_post_number <= @up_to::int;

-- name: ListLocalUserIDs :many
SELECT id::bigint FROM "user" WHERE id = ANY(@ids::bigint[]);

-- A fold's version is community's seq: it moves with every fold update under
-- the dispatcher lock, and a local read never touches it. So an equal seq keeps
-- the local read (a page fetched before the reader read the row used to write
-- status 0 back over it), a newer one re-surfaces the row as unread, and an
-- older one, a page another sync already moved past, is skipped. Rows mirrored
-- before migration 044 carry no seq and count as 0.
-- name: UpsertMessage :exec
INSERT INTO user_message (type, content, status, link, sender_id, recipient_id, created, updated,
	community_notification_id, community_seq, community_thread_id, community_post_number)
VALUES (@type, @content, @status, @link, @sender_id, @recipient_id, @created, @updated,
	@notification_id, @seq, @thread_id, @post_number)
ON CONFLICT (community_notification_id) WHERE community_notification_id IS NOT NULL
DO UPDATE SET
	content = EXCLUDED.content,
	status = CASE WHEN EXCLUDED.community_seq > COALESCE(user_message.community_seq, 0) THEN EXCLUDED.status
		ELSE GREATEST(user_message.status, EXCLUDED.status) END,
	link = EXCLUDED.link,
	sender_id = EXCLUDED.sender_id,
	created = EXCLUDED.created,
	updated = EXCLUDED.updated,
	community_seq = EXCLUDED.community_seq,
	community_post_number = EXCLUDED.community_post_number
WHERE EXCLUDED.community_seq >= COALESCE(user_message.community_seq, 0);

-- Unless a newer update of the same row is already here.
-- name: RetractMessage :exec
DELETE FROM user_message
WHERE community_notification_id = @notification_id::bigint AND COALESCE(community_seq, 0) < @seq::bigint;
