-- name: RecordView :one
INSERT INTO resource_view_history AS v (user_id, resource_id, first_viewed_at, last_viewed_at, view_count)
SELECT @user_id::int, r.id, @viewed_at::timestamptz, @viewed_at::timestamptz, 1 FROM patch_resource r
WHERE r.id = @resource_id::int AND r.status <> 2
  AND NOT EXISTS (SELECT 1 FROM browsing_history_control c WHERE c.user_id = @user_id::int AND c.off)
ON CONFLICT (user_id, resource_id) DO UPDATE
SET last_viewed_at = excluded.last_viewed_at, view_count = v.view_count + 1
WHERE v.last_viewed_at < @revisit_before::timestamptz
RETURNING (xmax = 0)::bool AS inserted;

-- name: TrimViews :exec
DELETE FROM resource_view_history d WHERE d.user_id = @user_id AND d.resource_id IN (
	SELECT v.resource_id FROM resource_view_history v WHERE v.user_id = @user_id
	ORDER BY v.last_viewed_at DESC, v.resource_id DESC OFFSET @keep::int);

-- name: ListViews :many
SELECT resource_id, last_viewed_at FROM resource_view_history
WHERE user_id = @user_id AND last_viewed_at > @since
  AND (sqlc.narg(before_at)::timestamptz IS NULL
    OR (last_viewed_at, resource_id) < (sqlc.narg(before_at)::timestamptz, @before_id::int))
ORDER BY last_viewed_at DESC, resource_id DESC
LIMIT @page_limit::int;

-- name: ClearViews :exec
DELETE FROM resource_view_history WHERE user_id = $1;

-- name: ClearViewsUntil :exec
DELETE FROM resource_view_history WHERE user_id = @user_id AND last_viewed_at <= @cleared_at;

-- name: PruneViews :execrows
DELETE FROM resource_view_history WHERE last_viewed_at <= $1;

-- name: SetSwitch :exec
INSERT INTO browsing_history_control (user_id, off, cleared_at, changed_at)
VALUES (@user_id, @off, @cleared_at, @changed_at)
ON CONFLICT (user_id) DO UPDATE
SET off = EXCLUDED.off, cleared_at = EXCLUDED.cleared_at, changed_at = EXCLUDED.changed_at;
