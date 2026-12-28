-- name: GetCursor :one
SELECT COALESCE(last_cursor, '')::text FROM cron_state WHERE name = $1;

-- name: SetCursor :exec
INSERT INTO cron_state (name, last_id, last_cursor, updated_at) VALUES (@name, 0, @cursor::text, now())
ON CONFLICT (name) DO UPDATE SET last_cursor = EXCLUDED.last_cursor, updated_at = EXCLUDED.updated_at;

-- name: GetWatermark :one
SELECT last_id FROM cron_state WHERE name = $1;

-- name: SetWatermark :exec
INSERT INTO cron_state (name, last_id, updated_at) VALUES (@name, @last_id, now())
ON CONFLICT (name) DO UPDATE SET last_id = EXCLUDED.last_id, updated_at = EXCLUDED.updated_at;

-- name: AdvanceWatermark :exec
INSERT INTO cron_state (name, last_id, updated_at) VALUES (@name, @last_id, now())
ON CONFLICT (name) DO UPDATE
SET last_id = GREATEST(cron_state.last_id, EXCLUDED.last_id), updated_at = EXCLUDED.updated_at;
