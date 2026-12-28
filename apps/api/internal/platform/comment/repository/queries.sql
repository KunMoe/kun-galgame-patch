-- The bookkeeping the comment walls still own on moyu's side; the comments
-- themselves live in the community primitive.

-- name: GetLegacyComment :one
SELECT * FROM patch_comment_community_map WHERE old_comment_id = $1;

-- name: ListLegacyComments :many
SELECT * FROM patch_comment_community_map WHERE old_comment_id = ANY(@ids::int[]);

-- name: GetPatchOwner :one
SELECT user_id FROM patch WHERE id = $1;

-- name: GetResourceRef :one
SELECT user_id, galgame_id, status FROM patch_resource WHERE id = $1;

-- name: ListResourcePatches :many
SELECT id, galgame_id FROM patch_resource WHERE id = ANY(@ids::int[]);
