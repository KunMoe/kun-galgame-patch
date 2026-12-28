-- name: GetUser :one
SELECT id, ip, moemoepoint, daily_image_count, daily_check_in, daily_upload_size, last_login_time, created, updated
FROM "user" WHERE id = $1;

-- name: UserExists :one
SELECT EXISTS (SELECT 1 FROM "user" WHERE id = $1);

-- name: GetMoemoepoint :one
SELECT moemoepoint FROM "user" WHERE id = $1;

-- name: CheckIn :execrows
UPDATE "user" SET daily_check_in = 1, updated = now() WHERE id = $1 AND daily_check_in = 0;
