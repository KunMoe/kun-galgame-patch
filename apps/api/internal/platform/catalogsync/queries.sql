-- What follows catalog: works deleted and restored (051), the display verdict
-- (032), merges (037, 052) and the claim feed (029).

-- name: ListLivePages :many
SELECT id::bigint FROM patch WHERE id = ANY(@ids::bigint[]) AND catalog_deleted_at IS NULL;

-- name: StampDeletedPage :execrows
UPDATE patch SET catalog_deleted_at = @deleted_at, catalog_deleted_reason = @reason
WHERE id = @id::bigint AND catalog_deleted_at IS NULL;

-- name: ClearRestoredPages :execrows
UPDATE patch SET catalog_deleted_at = NULL, catalog_deleted_reason = NULL
WHERE id = ANY(@ids::bigint[]) AND catalog_deleted_at IS NOT NULL;

-- name: ListUnmirroredPages :many
SELECT id::bigint FROM patch WHERE content_limit IS NULL AND catalog_deleted_at IS NULL
ORDER BY created DESC LIMIT @page_limit::int;

-- name: SetContentLimit :execrows
UPDATE patch SET content_limit = @content_limit::text
WHERE id = ANY(@ids::int[]) AND content_limit IS DISTINCT FROM @content_limit::text;

-- name: ListPages :many
SELECT id FROM patch WHERE id = ANY(@ids::int[]);

-- name: ListMergeRedirects :many
SELECT old_id, new_id FROM patch_redirect WHERE scope = 'merge' AND old_id = ANY(@ids::int[]);

-- name: DeleteMergeRedirect :exec
DELETE FROM patch_redirect WHERE scope = 'merge' AND old_id = $1;

-- The child rows follow on their own: 037 made every foreign key ON UPDATE
-- CASCADE.
-- name: RenumberPage :exec
UPDATE patch SET id = @new_id::int WHERE id = @old_id::int;

-- Catalog flattens its own chains in place and without touching merged_at, so
-- A -> B never surfaces again after B -> C is merged. A copy that does not
-- flatten at the same moment keeps pointing /galgame/A at a page that stopped
-- existing one merge ago. Both scopes move: a legacy row names the page that
-- took over a pre-037 number, and that page has just moved too.
-- name: FlattenRedirects :exec
UPDATE patch_redirect SET new_id = @new_id::int WHERE new_id = @old_id::int;

-- name: PutMergeRedirect :exec
INSERT INTO patch_redirect (old_id, new_id, scope) VALUES (@old_id, @new_id, 'merge')
ON CONFLICT (scope, old_id) DO UPDATE SET new_id = EXCLUDED.new_id;

-- name: RecordClaimEvent :execrows
INSERT INTO claim_event_processed (event_id, work_id, to_state, actor_uid)
VALUES (@event_id, @work_id, @to_state, @actor_uid)
ON CONFLICT (event_id) DO NOTHING;

-- name: GetSubmitter :one
SELECT actor_uid FROM claim_event_processed WHERE work_id = @work_id AND to_state = @to_state
ORDER BY event_id DESC LIMIT 1;
