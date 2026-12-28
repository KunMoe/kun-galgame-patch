-- name: GetRoomByLink :one
SELECT * FROM chat_room WHERE link = $1;

-- name: GetRoom :one
SELECT * FROM chat_room WHERE id = $1;

-- name: ListUserRooms :many
SELECT r.* FROM chat_room r JOIN chat_member m ON m.chat_room_id = r.id
WHERE m.user_id = $1 AND EXISTS (
	SELECT 1 FROM chat_message g WHERE g.chat_room_id = r.id AND g.deleted_at IS NULL)
ORDER BY r.last_message_time DESC, r.id DESC;

-- name: CreateRoom :one
INSERT INTO chat_room (name, link, avatar, type, last_message_time, created, updated)
VALUES (@name, @link, @avatar, @type, now(), now(), now())
RETURNING *;

-- name: AddMember :exec
INSERT INTO chat_member (user_id, chat_room_id, role, created, updated)
VALUES (@user_id, @chat_room_id, @role, now(), now())
ON CONFLICT DO NOTHING;

-- name: IsMember :one
SELECT EXISTS (SELECT 1 FROM chat_member WHERE user_id = @user_id AND chat_room_id = @chat_room_id);

-- name: ListMembers :many
SELECT * FROM chat_member WHERE chat_room_id = $1 ORDER BY created ASC, id ASC;

-- name: ListMessagesBefore :many
SELECT * FROM chat_message
WHERE chat_room_id = @chat_room_id AND (@before::int = 0 OR id < @before)
ORDER BY id DESC LIMIT @page_limit::int;

-- name: ListMessagesAfter :many
SELECT * FROM chat_message WHERE chat_room_id = @chat_room_id AND id > @after::int
ORDER BY id ASC LIMIT @page_limit::int;

-- name: ListRoomMessagesByIDs :many
SELECT * FROM chat_message WHERE chat_room_id = @chat_room_id AND id = ANY(@ids::int[]) ORDER BY id ASC;

-- name: ListMessagesByIDs :many
SELECT * FROM chat_message WHERE id = ANY(@ids::int[]);

-- name: ListLatestMessages :many
SELECT * FROM chat_message WHERE id IN (
	SELECT max(m.id) FROM chat_message m WHERE m.chat_room_id = ANY(@room_ids::int[]) GROUP BY m.chat_room_id);

-- name: GetMessage :one
SELECT * FROM chat_message WHERE id = $1;

-- name: CreateMessage :one
INSERT INTO chat_message (chat_room_id, sender_id, content, file_url, reply_to_id, status, created, updated)
VALUES (@chat_room_id, @sender_id, @content, @file_url, @reply_to_id, @status, now(), now())
RETURNING *;

-- name: TouchRoom :exec
UPDATE chat_room SET last_message_time = @at WHERE id = @id;

-- name: CreateEditHistory :exec
INSERT INTO chat_message_edit_history (chat_message_id, previous_content, edited_at)
VALUES (@chat_message_id, @previous_content, now());

-- name: UpdateMessage :exec
UPDATE chat_message SET content = @content, status = 'EDITED', updated = now() WHERE id = @id;

-- name: DeleteMessage :exec
UPDATE chat_message SET status = 'DELETED', deleted_at = @deleted_at, deleted_by_id = @deleted_by_id, updated = now()
WHERE id = @id;

-- name: DeleteReaction :execrows
DELETE FROM chat_message_reaction
WHERE chat_message_id = @chat_message_id AND user_id = @user_id AND emoji = @emoji;

-- name: CreateReaction :exec
INSERT INTO chat_message_reaction (chat_message_id, user_id, emoji, created, updated)
VALUES (@chat_message_id, @user_id, @emoji, now(), now());

-- name: ListReactions :many
SELECT * FROM chat_message_reaction WHERE chat_message_id = ANY(@ids::int[]) ORDER BY id ASC;

-- name: MarkSeen :exec
INSERT INTO chat_message_seen (chat_message_id, user_id, read_at)
SELECT m.id, @user_id::int, now() FROM chat_message m
WHERE m.chat_room_id = @chat_room_id AND m.id = ANY(@ids::int[])
ON CONFLICT DO NOTHING;
