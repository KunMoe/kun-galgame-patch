-- name: LockOverrides :exec
SELECT pg_advisory_xact_lock(hashtext('permission_override'));

-- name: ListRoleOverrides :many
SELECT * FROM role_permission_override ORDER BY role, permission;

-- name: ListUserOverrides :many
SELECT * FROM user_permission_override
WHERE @user_id::int = 0 OR user_id = @user_id
ORDER BY user_id, permission;

-- name: RoleVersion :one
SELECT COALESCE(max(id), 0)::int FROM permission_change WHERE target_role IS NOT NULL;

-- name: UserVersion :one
SELECT COALESCE(max(id), 0)::int FROM permission_change WHERE target_user_id = @user_id::int;

-- name: DeleteRoleOverrides :exec
DELETE FROM role_permission_override WHERE role = $1;

-- name: CreateRoleOverride :exec
INSERT INTO role_permission_override (role, permission, effect, updated_by, updated_at)
VALUES (@role, @permission, @effect, @updated_by, now());

-- name: DeleteUserOverrides :exec
DELETE FROM user_permission_override WHERE user_id = $1;

-- name: CreateUserOverride :exec
INSERT INTO user_permission_override (user_id, permission, effect, updated_by, updated_at)
VALUES (@user_id, @permission, @effect, @updated_by, now());

-- name: RecordChange :exec
INSERT INTO permission_change (actor_id, target_role, target_user_id, before, after, reason, created)
VALUES (@actor_id, @target_role, @target_user_id, @before, @after, @reason, now());

-- name: CountChanges :one
SELECT count(*) FROM permission_change
WHERE (@role::text = '' OR target_role = @role)
  AND (@user_id::int = 0 OR target_user_id = @user_id OR actor_id = @user_id);

-- name: ListChanges :many
SELECT * FROM permission_change
WHERE (@role::text = '' OR target_role = @role)
  AND (@user_id::int = 0 OR target_user_id = @user_id OR actor_id = @user_id)
ORDER BY created DESC, id DESC
LIMIT @page_limit::int OFFSET @page_offset::int;
