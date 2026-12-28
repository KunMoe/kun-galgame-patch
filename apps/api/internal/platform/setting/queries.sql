-- name: GetSetting :one
SELECT value FROM site_setting WHERE key = $1;

-- name: SetSetting :exec
INSERT INTO site_setting (key, value, updated_by, updated_at) VALUES (@key, @value, @updated_by, now())
ON CONFLICT (key) DO UPDATE
SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at;
