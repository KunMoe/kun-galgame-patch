-- The jobs that swap a hosted resource's file for the zip letmoe's forge builds
-- from it (050).

-- Claims take turns. A row lock on the resource did not stop forge's parallel
-- claimers on 2026-10-15: the claim writes no resource row, so a claimer that
-- read the queue before another committed found the lock free and leased the
-- same file again (4,902 claims for 2,385 resources). Each statement after this
-- lock reads every earlier claim.
-- name: LockClaims :exec
SELECT pg_advisory_xact_lock(hashtext('moyu:normalize:claim'));

-- name: AbandonExpired :exec
UPDATE patch_resource_normalize
SET state = 'failed', code = 'abandoned', message = @message, lease_until = NULL, updated_at = now()
WHERE state = 'claimed' AND lease_until < now() AND attempts >= @max_attempts::int;

-- name: CountClaimedToday :one
SELECT count(*) FROM patch_resource_normalize WHERE claimed_at >= date_trunc('day', now(), 'UTC');

-- LeaseFiles claims pending files whose resource does or does not carry a
-- repack. A promotion uploads nothing, so it leaves claimed_at empty and costs
-- none of the daily cap.
--
-- No ids means every resource. A nil slice arrives as NULL, and cardinality(NULL)
-- is NULL rather than 0: read bare, it claimed nothing.
--
-- NOT IN keeps each job lookup a single hashed scan. As joins, the planner
-- expected one row out of them and probed the job table with a seq scan per
-- resource: 27.8s per claim in production on 2026-10-23, inside the claim lock,
-- which queued every other claimer behind it.
-- name: LeaseFiles :many
WITH due AS (
	SELECT r.id, r.galgame_id, r.artifact_uuid, r.password, r.note
	FROM patch_resource r
	WHERE r.storage = 's3' AND r.status = 0 AND r.artifact_uuid <> ''
		AND NOT EXISTS (SELECT 1 FROM patch p WHERE p.id = r.galgame_id AND p.catalog_deleted_at IS NOT NULL)
		AND r.artifact_uuid NOT IN (SELECT n.source_artifact_uuid FROM patch_resource_normalize n
			WHERE n.state <> 'claimed' OR n.lease_until IS NULL OR n.lease_until >= now())
		AND r.artifact_uuid NOT IN (SELECT n.artifact_uuid FROM patch_resource_normalize n)
		AND (r.id IN (SELECT k.resource_id FROM patch_resource_repack k)) = @promotions::bool
		AND (COALESCE(cardinality(@resource_ids::int[]), 0) = 0 OR r.id = ANY(@resource_ids::int[]))
	ORDER BY r.update_time DESC, r.id DESC
	LIMIT @page_limit::int
), leased AS (
	INSERT INTO patch_resource_normalize
		(source_artifact_uuid, resource_id, state, attempts, lease_until, claimed_at)
	SELECT d.artifact_uuid, d.id, 'claimed', 1, now() + make_interval(secs => @lease_seconds::float8),
		CASE WHEN @promotions::bool THEN NULL ELSE now() END
	FROM due d
	ON CONFLICT (source_artifact_uuid) DO UPDATE SET
		state = 'claimed',
		attempts = patch_resource_normalize.attempts + 1,
		lease_until = EXCLUDED.lease_until,
		claimed_at = EXCLUDED.claimed_at,
		updated_at = now()
	WHERE patch_resource_normalize.state = 'claimed' AND patch_resource_normalize.lease_until < now()
	RETURNING resource_id, source_artifact_uuid, lease_until
)
SELECT l.resource_id, d.galgame_id, l.source_artifact_uuid AS artifact_uuid, d.password, d.note, l.lease_until,
	rp.artifact_uuid AS repack_uuid, rp.blake3 AS repack_blake3, rp.bytes AS repack_bytes,
	rp.file_count AS repack_file_count
FROM leased l
JOIN due d ON d.id = l.resource_id
LEFT JOIN patch_resource_repack rp ON rp.resource_id = l.resource_id;

-- name: ListSourcePasswords :many
SELECT resource_id, source_password FROM patch_resource_normalize
WHERE resource_id = ANY(@resource_ids::int[]) AND source_password <> ''
ORDER BY created_at DESC, source_artifact_uuid;

-- name: ReleaseLeases :exec
UPDATE patch_resource_normalize
SET lease_until = now(), attempts = attempts - 1, claimed_at = NULL, updated_at = now()
WHERE source_artifact_uuid = ANY(@uuids::text[]) AND state = 'claimed';

-- name: GetDoneJob :one
SELECT * FROM patch_resource_normalize WHERE source_artifact_uuid = $1 AND state = 'done';

-- name: IsOwnRepack :one
SELECT EXISTS (SELECT 1 FROM patch_resource_repack WHERE resource_id = @resource_id AND artifact_uuid = @artifact_uuid);

-- name: LockResourceFile :one
SELECT storage, artifact_uuid, password, size FROM patch_resource WHERE id = $1 FOR UPDATE;

-- name: IsProductTaken :one
SELECT (EXISTS (SELECT 1 FROM patch_resource r WHERE r.artifact_uuid = @artifact_uuid::text)
	OR EXISTS (SELECT 1 FROM patch_resource_repack k WHERE k.artifact_uuid = @artifact_uuid::text AND k.resource_id <> @resource_id::int)
	OR EXISTS (SELECT 1 FROM patch_resource_repack_purge q WHERE q.artifact_uuid = @artifact_uuid::text)
	OR EXISTS (SELECT 1 FROM patch_resource_normalize n WHERE n.artifact_uuid = @artifact_uuid::text))::bool;

-- name: FinishJob :one
INSERT INTO patch_resource_normalize (source_artifact_uuid, resource_id, state, artifact_uuid, blake3, bytes,
	file_count, has_archives, source_password, source_size, source_comment)
VALUES (@source_artifact_uuid, @resource_id, 'done', @artifact_uuid, @blake3, @bytes,
	@file_count, @has_archives, @source_password, @source_size, @source_comment)
ON CONFLICT (source_artifact_uuid) DO UPDATE SET
	state = 'done',
	lease_until = NULL,
	artifact_uuid = EXCLUDED.artifact_uuid,
	blake3 = EXCLUDED.blake3,
	bytes = EXCLUDED.bytes,
	file_count = EXCLUDED.file_count,
	has_archives = EXCLUDED.has_archives,
	source_password = EXCLUDED.source_password,
	source_size = EXCLUDED.source_size,
	source_comment = EXCLUDED.source_comment,
	code = '',
	message = '',
	updated_at = now()
RETURNING *;

-- `updated` stays as it is: the owner ruled that nothing but the file changes.
-- name: SwapResourceFile :exec
UPDATE patch_resource SET artifact_uuid = @artifact_uuid, size = @size, blake3 = @blake3, password = @password,
	archive_comment = @archive_comment
WHERE id = @id;

-- name: QueueOriginalPurge :exec
INSERT INTO patch_resource_repack_purge (artifact_uuid, resource_id, next_attempt_at)
VALUES (@artifact_uuid, @resource_id, now() + make_interval(secs => @keep_seconds::float8))
ON CONFLICT (artifact_uuid) DO NOTHING;

-- name: QueueStaleProduct :exec
INSERT INTO patch_resource_repack_purge (artifact_uuid, resource_id)
SELECT @artifact_uuid::text, @resource_id::int
WHERE NOT EXISTS (SELECT 1 FROM patch_resource r WHERE r.artifact_uuid = @artifact_uuid::text)
	AND NOT EXISTS (SELECT 1 FROM patch_resource_repack k WHERE k.artifact_uuid = @artifact_uuid::text)
ON CONFLICT (artifact_uuid) DO NOTHING;

-- Answers the state the job was in before.
-- name: FailJob :one
UPDATE patch_resource_normalize n
SET state = 'failed', code = @code, message = @message, lease_until = NULL, updated_at = now()
FROM patch_resource_normalize o
WHERE o.source_artifact_uuid = n.source_artifact_uuid AND n.source_artifact_uuid = @source_artifact_uuid
	AND n.resource_id = @resource_id AND n.state <> 'done'
RETURNING o.state;

-- name: IsJobDone :one
SELECT EXISTS (SELECT 1 FROM patch_resource_normalize
	WHERE source_artifact_uuid = @source_artifact_uuid AND resource_id = @resource_id AND state = 'done');

-- name: NotifyWrongPassword :exec
INSERT INTO user_message (type, content, status, link, sender_id, recipient_id, created, updated)
SELECT 'system',
	'您发布的补丁资源' || CASE WHEN r.name = '' THEN '' ELSE '「' || r.name || '」' END ||
	CASE WHEN r.password = '' THEN '是加密压缩包，但没有填写解压密码'
		ELSE '填写的解压密码无法解开压缩包' END ||
	'，下载的用户无法解压。请编辑资源，填写正确的解压密码。',
	0, '/resource/' || r.id, NULL, r.user_id, now(), now()
FROM patch_resource r
WHERE r.id = @id AND r.artifact_uuid = @artifact_uuid;

-- The sources whose comment was never read and that still exist: the resource's
-- file, or an original waiting out its purge.
-- name: ListUnreadComments :many
SELECT n.resource_id, n.source_artifact_uuid FROM patch_resource_normalize n
WHERE n.state IN ('done', 'failed') AND n.source_comment IS NULL AND n.source_artifact_uuid > @after::text
	AND (EXISTS (SELECT 1 FROM patch_resource r WHERE r.artifact_uuid = n.source_artifact_uuid)
		OR EXISTS (SELECT 1 FROM patch_resource_repack_purge q WHERE q.artifact_uuid = n.source_artifact_uuid))
ORDER BY n.source_artifact_uuid
LIMIT @page_limit::int;

-- name: SetSourceComment :one
UPDATE patch_resource_normalize SET source_comment = @source_comment, updated_at = now()
WHERE source_artifact_uuid = @source_artifact_uuid AND resource_id = @resource_id
RETURNING state, artifact_uuid;

-- name: SetArchiveComment :exec
UPDATE patch_resource SET archive_comment = @archive_comment WHERE id = @id AND artifact_uuid = @artifact_uuid;
