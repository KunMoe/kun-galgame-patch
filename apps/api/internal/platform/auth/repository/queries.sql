-- name: GetUser :one
SELECT id, ip, moemoepoint, daily_image_count, daily_check_in, daily_upload_size, last_login_time, created, updated
FROM "user" WHERE id = $1;

-- name: CreateUser :exec
INSERT INTO "user" (id, ip, moemoepoint, last_login_time, created, updated)
VALUES (@id, @ip, @moemoepoint, @last_login_time, now(), now())
ON CONFLICT DO NOTHING;

-- OAuth owns the balance; this column mirrors what it last answered.
-- name: SetMoemoepoint :exec
UPDATE "user" SET moemoepoint = @balance WHERE id = @id AND moemoepoint <> @balance;

-- name: RecordLogin :exec
UPDATE "user" SET last_login_time = @last_login_time, ip = @ip WHERE id = @id;

-- name: ResetDaily :execrows
UPDATE "user" SET daily_image_count = 0, daily_check_in = 0, daily_upload_size = 0
WHERE daily_image_count <> 0 OR daily_check_in <> 0 OR daily_upload_size <> 0;
