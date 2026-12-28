-- What this site publishes into community's following feed (043) and how it
-- presents its comment walls there (045): a queue the triggers fill, and what
-- community last accepted.

-- name: ClaimActivities :many
SELECT key, backfill, enqueued_at FROM activity_push_queue ORDER BY enqueued_at, key LIMIT @page_limit::int;

-- name: ListActivitiesSent :many
SELECT * FROM activity_push_sent WHERE key = ANY(@keys::text[]);

-- The newest accepted revision wins: the reconcile writes the same rows from
-- community's own listing, and neither may move one back.
-- name: RecordActivitySent :batchexec
INSERT INTO activity_push_sent (key, actor_id, revision, removed, sent_at)
VALUES (@key, @actor_id, @revision, @removed, now())
ON CONFLICT (key) DO UPDATE SET actor_id = EXCLUDED.actor_id, revision = EXCLUDED.revision,
	removed = EXCLUDED.removed, sent_at = EXCLUDED.sent_at
WHERE activity_push_sent.revision <= EXCLUDED.revision;

-- Leaves a row that was enqueued again while the tick ran: enqueued_at moved,
-- and that change still has to be pushed.
-- name: AckActivity :batchexec
DELETE FROM activity_push_queue WHERE key = @key AND enqueued_at = @enqueued_at;

-- A row a trigger already queued keeps its backfill = false.
-- name: EnqueueActivityBackfill :exec
INSERT INTO activity_push_queue (key, backfill)
SELECT k, true FROM unnest(@keys::text[]) AS k
ON CONFLICT (key) DO UPDATE SET enqueued_at = clock_timestamp();

-- name: ClaimPresentations :many
SELECT anchor_kind, anchor_id, enqueued_at FROM anchor_presentation_queue
ORDER BY enqueued_at, anchor_kind, anchor_id LIMIT @page_limit::int;

-- name: ListPresentationsSent :many
SELECT s.* FROM anchor_presentation_sent s
JOIN (SELECT unnest(@kinds::int[]) AS kind, unnest(@ids::text[]) AS id) a ON s.anchor_kind = a.kind AND s.anchor_id = a.id;

-- name: RecordPresentationSent :batchexec
INSERT INTO anchor_presentation_sent (anchor_kind, anchor_id, revision, removed, sent_at)
VALUES (@anchor_kind, @anchor_id, @revision, @removed, now())
ON CONFLICT (anchor_kind, anchor_id) DO UPDATE SET revision = EXCLUDED.revision, removed = EXCLUDED.removed,
	sent_at = EXCLUDED.sent_at
WHERE anchor_presentation_sent.revision <= EXCLUDED.revision;

-- name: AckPresentation :batchexec
DELETE FROM anchor_presentation_queue
WHERE anchor_kind = @anchor_kind AND anchor_id = @anchor_id AND enqueued_at = @enqueued_at;

-- name: EnqueuePresentations :exec
INSERT INTO anchor_presentation_queue (anchor_kind, anchor_id)
SELECT unnest(@kinds::int[]), unnest(@ids::text[])
ON CONFLICT (anchor_kind, anchor_id) DO UPDATE SET enqueued_at = clock_timestamp();

-- An anchor already waiting keeps its place.
-- name: EnqueueUnpresented :execrows
INSERT INTO anchor_presentation_queue (anchor_kind, anchor_id)
SELECT unnest(@kinds::int[]), unnest(@ids::text[])
ON CONFLICT DO NOTHING;

-- name: ListPushedResources :many
SELECT id, name, size, type, language, platform, status, user_id, galgame_id, created
FROM patch_resource WHERE id = ANY(@ids::int[]);

-- name: ListEdits :many
SELECT resource_id, actor_id, changes, created_at FROM patch_resource_revision
WHERE resource_id = ANY(@resource_ids::int[]) AND actor_id > 0 AND action = 'updated'
ORDER BY created_at;

-- name: ListAllEdits :many
SELECT resource_id, actor_id, created_at FROM patch_resource_revision WHERE actor_id > 0 AND action = 'updated';

-- name: ListPatchIDs :many
SELECT id FROM patch ORDER BY id;

-- name: ListResourceIDs :many
SELECT id FROM patch_resource ORDER BY id;
