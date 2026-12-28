-- name: ListDocs :many
SELECT * FROM doc WHERE (NOT @only_published::bool OR status = 1) ORDER BY date DESC, slug ASC;

-- name: GetDocBySlug :one
SELECT * FROM doc WHERE slug = $1;

-- name: GetDoc :one
SELECT * FROM doc WHERE id = $1;

-- name: CreateDoc :one
INSERT INTO doc (slug, category, title, banner, banner_image_hash, description, date, author_uid, author_name,
                 author_avatar, author_homepage, pin, content, status, view, user_id, created_at, updated_at)
VALUES (@slug, @category, @title, @banner, @banner_image_hash, @description, @date, @author_uid, @author_name,
        @author_avatar, @author_homepage, @pin, @content, @status, @view, @user_id, now(), now())
RETURNING *;

-- name: DeleteDoc :exec
DELETE FROM doc WHERE id = $1;

-- name: IncrementDocView :exec
UPDATE doc SET view = view + 1 WHERE id = $1;

-- A nil argument leaves its column alone.
-- name: UpdateDoc :exec
UPDATE doc SET
	category = COALESCE(sqlc.narg(category), category),
	slug = COALESCE(sqlc.narg(slug), slug),
	title = COALESCE(sqlc.narg(title), title),
	description = COALESCE(sqlc.narg(description), description),
	content = COALESCE(sqlc.narg(content), content),
	banner_image_hash = COALESCE(sqlc.narg(banner_image_hash), banner_image_hash),
	date = COALESCE(sqlc.narg(date), date),
	status = COALESCE(sqlc.narg(status), status),
	pin = COALESCE(sqlc.narg(pin), pin),
	updated_at = now()
WHERE id = @id;
