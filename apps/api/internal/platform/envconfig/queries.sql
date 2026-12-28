-- name: ListSecrets :many
SELECT * FROM config_secret ORDER BY key;

-- name: LockSecret :one
SELECT * FROM config_secret WHERE key = $1 FOR UPDATE;

-- name: PutSecret :exec
INSERT INTO config_secret (key, cipher, updated_by, updated) VALUES (@key, @cipher, @updated_by, now())
ON CONFLICT (key) DO UPDATE
SET cipher = EXCLUDED.cipher, updated_by = EXCLUDED.updated_by, updated = EXCLUDED.updated;

-- name: DeleteSecret :exec
DELETE FROM config_secret WHERE key = $1;

-- name: RecordChange :exec
INSERT INTO config_secret_audit (key, action, old_shown, new_shown, note, user_id, created)
VALUES (@key, @action, @old_shown, @new_shown, @note, @user_id, now());

-- name: CountChanges :one
SELECT count(*) FROM config_secret_audit;

-- name: ListChanges :many
SELECT * FROM config_secret_audit ORDER BY created DESC, id DESC LIMIT @page_limit::int OFFSET @page_offset::int;
