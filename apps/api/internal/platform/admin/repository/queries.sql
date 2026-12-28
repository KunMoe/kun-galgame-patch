-- name: SetResourceNote :exec
UPDATE patch_resource SET note = @note, updated = now() WHERE id = @id;

-- name: CountFileHistory :one
SELECT count(*) FROM patch_resource_file_history WHERE resource_id = $1;

-- name: ListFileHistory :many
SELECT * FROM patch_resource_file_history WHERE resource_id = @resource_id
ORDER BY created_at DESC, id DESC LIMIT @page_limit::int OFFSET @page_offset::int;

-- name: CountLogs :one
SELECT count(*) FROM admin_log;

-- name: ListLogs :many
SELECT * FROM admin_log ORDER BY created DESC, id DESC LIMIT @page_limit::int OFFSET @page_offset::int;

-- name: CreateLog :exec
INSERT INTO admin_log (type, content, user_id, created, updated) VALUES (@type, @content, @user_id, now(), now());

-- last_login_time is text, RFC 3339 in the server's zone.
-- name: CountSince :one
SELECT
	(SELECT count(*) FROM "user" u WHERE u.created >= @since::timestamptz) AS new_users,
	(SELECT count(*) FROM "user" u WHERE u.last_login_time >= @since_text::text) AS active_users,
	(SELECT count(*) FROM patch p WHERE p.created >= @since::timestamptz) AS new_patches,
	(SELECT count(*) FROM patch_resource r WHERE r.created >= @since::timestamptz) AS new_resources;

-- name: CountAll :one
SELECT
	(SELECT count(*) FROM "user") AS users,
	(SELECT count(*) FROM patch) AS patches,
	(SELECT count(*) FROM patch_resource) AS resources;

-- A page whose work catalog deleted (051) is missing from catalog's answer too,
-- and listing it here invites the hard delete that makes a restore impossible.
-- name: ListOrphanCandidateIDs :many
SELECT id FROM patch WHERE vndb_id !~ '^v[0-9]+$' AND catalog_deleted_at IS NULL;

-- name: CountOrphans :one
SELECT
	count(*) FILTER (WHERE vndb_id LIKE 'pending-%') AS pending,
	count(*) FILTER (WHERE vndb_id !~ '^v[0-9]+$' AND vndb_id NOT LIKE 'pending-%') AS bad_vndb
FROM patch
WHERE catalog_deleted_at IS NULL AND id NOT IN (SELECT unnest(@exclude_ids::int[]));

-- name: PreviewPurge :one
SELECT
	EXISTS (SELECT 1 FROM "user" u WHERE u.id = @user_id::int) AS user_exists,
	(SELECT count(*) FROM patch_resource r WHERE r.user_id = @user_id::int) AS resources,
	(SELECT count(*) FROM user_patch_resource_like_relation l WHERE l.user_id = @user_id::int) AS resource_likes,
	(SELECT count(*) FROM user_patch_contribute_relation c WHERE c.user_id = @user_id::int) AS contributes,
	(SELECT count(*) FROM chat_member m WHERE m.user_id = @user_id::int) AS chat_memberships,
	(SELECT count(*) FROM chat_message g WHERE g.sender_id = @user_id::int) AS chat_messages,
	(SELECT count(*) FROM user_message n WHERE n.sender_id = @user_id::int OR n.recipient_id = @user_id::int) AS private_messages,
	(SELECT count(*) FROM patch p WHERE p.user_id = @user_id::int) AS owned_patches,
	(SELECT count(*) FROM patch_resource_file_history h WHERE h.actor_id = @user_id::int) AS misc_traces,
	(SELECT count(*) FROM patch_resource r JOIN patch p ON p.id = r.galgame_id WHERE p.user_id = @user_id::int) AS owned_patch_resources;

-- name: ListUserArtifactUUIDs :many
SELECT DISTINCT r.artifact_uuid FROM patch_resource r
WHERE r.artifact_uuid <> '' AND (r.user_id = @user_id::int
	OR (@include_owned_patches::bool AND r.galgame_id IN (SELECT p.id FROM patch p WHERE p.user_id = @user_id::int)));

-- The purge of an account, in the order PurgeUser runs it.

-- name: CountOwnedPatches :one
SELECT count(*) FROM patch WHERE user_id = $1;

-- name: ListTouchedPatchIDs :many
SELECT r.galgame_id FROM patch_resource r WHERE r.user_id = @user_id::int
UNION
SELECT c.galgame_id FROM user_patch_contribute_relation c WHERE c.user_id = @user_id::int;

-- name: ListLikedResourceIDs :many
SELECT DISTINCT resource_id FROM user_patch_resource_like_relation WHERE user_id = $1;

-- Follows live in the community service now, but the frozen table keeps
-- following_id -> user.id ON DELETE RESTRICT, so a followed user's row cannot be
-- deleted while these remain.
-- name: DeleteFrozenFollows :exec
DELETE FROM user_follow_relation WHERE follower_id = @user_id::int OR following_id = @user_id::int;

-- name: DeleteUserFileHistory :exec
DELETE FROM patch_resource_file_history WHERE actor_id = $1;

-- name: DeleteMessagesAboutUserResources :exec
DELETE FROM user_message m USING patch_resource r
WHERE r.user_id = $1 AND (m.link = '/resource/' || r.id OR m.link LIKE '/resource/' || r.id || '#%');

-- PatchRepository.DeletePatch clears the same links.
-- name: DeleteMessagesAboutUserPages :exec
DELETE FROM user_message m USING patch p
WHERE p.user_id = $1 AND (m.link = '/galgame/' || p.id OR m.link LIKE '/galgame/' || p.id || '?%');

-- name: DeleteMessagesAboutPageResources :exec
DELETE FROM user_message m USING patch_resource r JOIN patch p ON p.id = r.galgame_id
WHERE p.user_id = $1 AND (m.link = '/resource/' || r.id OR m.link LIKE '/resource/' || r.id || '#%');

-- name: DeleteUserPages :exec
DELETE FROM patch WHERE user_id = $1;

-- An unclaimable page holds no one else's resource: once the user's own go it is
-- empty, and there is no one to hand it to.
-- name: ListUnclaimablePages :many
SELECT p.id FROM patch p WHERE p.user_id = $1 AND NOT EXISTS (
	SELECT 1 FROM patch_resource o WHERE o.galgame_id = p.id AND o.user_id <> p.user_id);

-- name: DeleteMessagesAboutPages :exec
DELETE FROM user_message m USING patch p
WHERE p.id = ANY(@ids::int[]) AND (m.link = '/galgame/' || p.id OR m.link LIKE '/galgame/' || p.id || '?%');

-- name: DeleteMessagesAboutResourcesOn :exec
DELETE FROM user_message m USING patch_resource r
WHERE r.galgame_id = ANY(@ids::int[]) AND (m.link = '/resource/' || r.id OR m.link LIKE '/resource/' || r.id || '#%');

-- name: DeletePages :exec
DELETE FROM patch WHERE id = ANY(@ids::int[]);

-- A kept page goes to its earliest other publisher, else to the heir.
-- name: HandOverPages :execrows
UPDATE patch p SET user_id = COALESCE((
	SELECT r.user_id FROM patch_resource r
	WHERE r.galgame_id = p.id AND r.user_id <> @user_id::int
	ORDER BY r.created, r.id LIMIT 1), @heir_id::int)
WHERE p.user_id = @user_id::int;

-- The merge records (052) keep a full copy of every row a merge moved.
-- name: DeleteUserMergeSnapshots :exec
DELETE FROM patch_merge_record_row
WHERE table_name IN ('patch_resource', 'patch_comment', 'user_patch_contribute_relation', 'user_patch_favorite_relation')
	AND value->>'user_id' = @user_id::text;

-- name: DeletePageMergeSnapshots :exec
DELETE FROM patch_merge_record_row WHERE table_name = 'patch' AND value->>'user_id' = @user_id::text;

-- name: HandOverMergeSnapshots :exec
UPDATE patch_merge_record_row SET value = jsonb_set(value, '{user_id}', to_jsonb(@heir_id::int))
WHERE table_name = 'patch' AND value->>'user_id' = @user_id::text;

-- name: DeletePermissionOverrides :exec
DELETE FROM user_permission_override WHERE user_id = $1;

-- name: DeleteHistoryControl :exec
DELETE FROM browsing_history_control WHERE user_id = $1;

-- name: DeleteUser :exec
DELETE FROM "user" WHERE id = $1;

-- name: RecountResourceLikes :exec
UPDATE patch_resource r SET like_count =
	(SELECT count(*) FROM user_patch_resource_like_relation l WHERE l.resource_id = r.id)
WHERE r.id = ANY(@ids::int[]);

-- The catalog merges the merge cron applied (052).

-- name: CountMergeRecords :one
SELECT count(*) FROM patch_merge_record m
WHERE NOT @issues_only::bool OR m.undo_report->'error' IS NOT NULL OR m.undo_report->'conflicts' IS NOT NULL
	OR m.undo_report->'moved_elsewhere' IS NOT NULL OR m.undo_report->'notes' IS NOT NULL;

-- name: ListMergeRecords :many
SELECT m.*, (SELECT count(*) FROM patch_merge_record_row x
	WHERE x.record_id = m.id AND x.change IN ('moved', 'repointed')) AS moved_rows
FROM patch_merge_record m
WHERE NOT @issues_only::bool OR m.undo_report->'error' IS NOT NULL OR m.undo_report->'conflicts' IS NOT NULL
	OR m.undo_report->'moved_elsewhere' IS NOT NULL OR m.undo_report->'notes' IS NOT NULL
ORDER BY m.id DESC LIMIT @page_limit::int OFFSET @page_offset::int;
