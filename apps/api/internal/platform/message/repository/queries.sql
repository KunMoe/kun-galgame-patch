-- The notification rows. Community's comment kinds are mirrored into the same
-- table by community/inbox, which owns every community_* column.

-- name: ListMessages :many
SELECT id, type, content, status, link, sender_id, recipient_id, created, updated
FROM user_message
WHERE recipient_id = @recipient_id::int AND (@type::text = '' OR type = @type)
ORDER BY created DESC, id DESC
LIMIT @page_limit::int OFFSET @page_offset::int;

-- name: CountMessages :one
SELECT count(*) FROM user_message
WHERE recipient_id = @recipient_id::int AND (@type::text = '' OR type = @type);

-- name: ListUnreadTypes :many
SELECT DISTINCT type FROM user_message WHERE recipient_id = @recipient_id::int AND status = 0;

-- name: MarkRead :many
UPDATE user_message SET status = 1, updated = now()
WHERE recipient_id = @recipient_id::int AND status = 0 AND (@type::text = 'all' OR type = @type)
RETURNING COALESCE(community_notification_id, 0)::bigint;

-- name: CreateMessage :exec
INSERT INTO user_message (type, content, status, link, sender_id, recipient_id, created, updated)
VALUES (@type, @content, 0, @link, @sender_id, @recipient_id, now(), now());

-- name: CreateMessageOnce :exec
INSERT INTO user_message (type, content, status, link, sender_id, recipient_id, created, updated)
SELECT @type::text, @content::text, 0, @link::text, @sender_id::int, @recipient_id::int, now(), now()
WHERE NOT EXISTS (
	SELECT 1 FROM user_message m
	WHERE m.type = @type::text AND m.sender_id = @sender_id::int AND m.recipient_id = @recipient_id::int
	  AND m.link = @link::text AND (NOT @only_unread::bool OR m.status = 0));
