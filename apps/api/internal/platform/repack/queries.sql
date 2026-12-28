-- FOR SHARE holds off a concurrent file replace until this commits; that
-- replace then drops the repack through 047's trigger.
-- name: ShareResourceFile :one
SELECT status, artifact_uuid FROM patch_resource WHERE id = $1 FOR SHARE;

-- name: IsForgeZip :one
SELECT EXISTS (SELECT 1 FROM patch_resource_normalize WHERE artifact_uuid = $1);

-- name: GetRepackByArtifact :one
SELECT * FROM patch_resource_repack WHERE artifact_uuid = $1;

-- name: IsArtifactTaken :one
SELECT (EXISTS (SELECT 1 FROM patch_resource r WHERE r.artifact_uuid = @artifact_uuid)
	OR EXISTS (SELECT 1 FROM patch_resource_repack_purge p WHERE p.artifact_uuid = @artifact_uuid))::bool;

-- name: PutRepack :one
INSERT INTO patch_resource_repack (resource_id, artifact_uuid, source_artifact_uuid, blake3, bytes, file_count, source_blake3)
VALUES (@resource_id, @artifact_uuid, @source_artifact_uuid, @blake3, @bytes, @file_count, @source_blake3)
ON CONFLICT (resource_id) DO UPDATE SET
	artifact_uuid = EXCLUDED.artifact_uuid,
	source_artifact_uuid = EXCLUDED.source_artifact_uuid,
	blake3 = EXCLUDED.blake3,
	bytes = EXCLUDED.bytes,
	file_count = EXCLUDED.file_count,
	source_blake3 = EXCLUDED.source_blake3,
	created_at = now()
RETURNING *;

-- name: DeleteRepack :execrows
DELETE FROM patch_resource_repack WHERE resource_id = $1;

-- Reverting a normalized resource makes its original the file again while the
-- original's delete is still queued.
-- name: DropRevivedPurges :exec
DELETE FROM patch_resource_repack_purge q
WHERE EXISTS (SELECT 1 FROM patch_resource r WHERE r.artifact_uuid = q.artifact_uuid);

-- name: ListDuePurges :many
SELECT artifact_uuid, resource_id, attempts FROM patch_resource_repack_purge
WHERE next_attempt_at <= now() ORDER BY next_attempt_at LIMIT @page_limit::int;

-- name: DeletePurge :exec
DELETE FROM patch_resource_repack_purge WHERE artifact_uuid = $1;

-- name: RetryPurge :exec
UPDATE patch_resource_repack_purge
SET attempts = attempts + 1, last_error = @last_error, next_attempt_at = now() + make_interval(secs => @wait_seconds::float8)
WHERE artifact_uuid = @artifact_uuid;
