-- name: GetDailyUpload :one
SELECT daily_upload_size FROM "user" WHERE id = $1;

-- name: ReserveDailyImage :execrows
UPDATE "user" SET daily_image_count = daily_image_count + 1 WHERE id = @id AND daily_image_count < @daily_limit::int;

-- name: ReleaseDailyImage :exec
UPDATE "user" SET daily_image_count = daily_image_count - 1 WHERE id = $1 AND daily_image_count > 0;

-- name: SpendDailyUpload :execrows
UPDATE "user" SET daily_upload_size = daily_upload_size + @size::bigint
WHERE id = @id AND (@unlimited::bool OR daily_upload_size + @size::bigint <= @daily_limit::bigint);

-- name: IsArtifactInUse :one
SELECT EXISTS (SELECT 1 FROM patch_resource WHERE artifact_uuid = $1);
