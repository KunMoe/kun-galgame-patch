-- Every read here is about a public resource whose file the artifact service
-- holds: storage s3, an artifact, status 0.

-- name: ListUnlistedArtifacts :many
SELECT r.artifact_uuid FROM patch_resource r
LEFT JOIN artifact_listing al ON al.artifact_uuid = r.artifact_uuid
WHERE r.storage = 's3' AND r.artifact_uuid <> '' AND r.status = 0
  AND NOT EXISTS (SELECT 1 FROM patch p WHERE p.id = r.galgame_id AND p.catalog_deleted_at IS NOT NULL)
  AND (al.artifact_uuid IS NULL OR (al.state = 'failed' AND al.updated < now() - interval '1 hour'))
ORDER BY r.id DESC
LIMIT @page_limit::int;

-- name: PutListing :exec
INSERT INTO artifact_listing (artifact_uuid, state, entries, file_count, dir_count, total_bytes, error)
VALUES (@artifact_uuid, @state, @entries, @file_count, @dir_count, @total_bytes, @error)
ON CONFLICT (artifact_uuid) DO UPDATE SET
	state = EXCLUDED.state,
	entries = EXCLUDED.entries,
	file_count = EXCLUDED.file_count,
	dir_count = EXCLUDED.dir_count,
	total_bytes = EXCLUDED.total_bytes,
	error = EXCLUDED.error,
	updated = now();

-- name: DeleteOrphanListings :execrows
DELETE FROM artifact_listing al
WHERE NOT EXISTS (SELECT 1 FROM patch_resource r WHERE r.artifact_uuid = al.artifact_uuid);

-- name: GetListing :one
SELECT r.artifact_uuid, COALESCE(al.state, 'pending')::text AS state, al.file_count, al.dir_count, al.total_bytes, al.entries
FROM patch_resource r
LEFT JOIN artifact_listing al ON al.artifact_uuid = r.artifact_uuid
WHERE r.id = $1 AND r.storage = 's3' AND r.artifact_uuid <> '' AND r.status = 0;

-- Resolves only a path the stored listing holds, so a request can never name an
-- entry the sweeper did not read.
-- name: GetListedFile :one
SELECT r.artifact_uuid, (e.v->>'size')::bigint AS size
FROM patch_resource r
JOIN artifact_listing al ON al.state = 'ready' AND al.artifact_uuid = r.artifact_uuid
CROSS JOIN LATERAL jsonb_array_elements(al.entries) AS e(v)
WHERE r.id = @id AND r.storage = 's3' AND r.artifact_uuid <> '' AND r.status = 0 AND e.v->>'path' = @path::text
LIMIT 1;
