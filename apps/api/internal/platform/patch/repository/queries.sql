-- Pages.

-- name: GetPatch :one
SELECT * FROM patch WHERE id = $1;

-- name: ListPatchesByIDs :many
SELECT * FROM patch WHERE id = ANY(@ids::int[]);

-- name: ListExistingPatchIDs :many
SELECT id FROM patch WHERE id = ANY(@ids::int[]);

-- No catalog gate runs behind this one, so an unmirrored rating is left out here
-- where every other list lets it pass.
-- name: ListSitemapPages :many
SELECT id, resource_update_time AS updated FROM patch
WHERE published AND catalog_deleted_at IS NULL AND content_limit = 'sfw'
ORDER BY id DESC;

-- name: ListSitemapResources :many
SELECT r.id, r.update_time AS updated FROM patch_resource r JOIN patch p ON p.id = r.galgame_id
WHERE r.status = 0 AND p.catalog_deleted_at IS NULL AND p.content_limit = 'sfw'
ORDER BY r.id DESC;

-- name: CreatePatch :exec
INSERT INTO patch (id, vndb_id, user_id, release_date, created, updated, resource_update_time)
VALUES (@id, @vndb_id, @user_id, @release_date, now(), now(), now());

-- name: CreateStubPatch :exec
INSERT INTO patch (id, vndb_id, user_id, is_stub, created, updated, resource_update_time)
VALUES (@id, @vndb_id, @user_id, true, now(), now(), now())
ON CONFLICT DO NOTHING;

-- name: AdoptStubPatch :execrows
UPDATE patch SET user_id = @user_id, is_stub = false, updated = now() WHERE id = @id AND is_stub;

-- name: SetPatchVndbID :exec
UPDATE patch SET vndb_id = @vndb_id, updated = now() WHERE id = @id;

-- name: TouchResourceUpdateTime :exec
UPDATE patch SET resource_update_time = now(), updated = now() WHERE id = $1;

-- name: ClearPatchStub :exec
UPDATE patch SET is_stub = false, updated = now() WHERE id = $1 AND is_stub;

-- A page whose latest claim event hid it stays unpublished: the ban is what
-- unpublished it, and a resource is not an unban.
-- name: PublishPatch :exec
UPDATE patch SET published = true
WHERE id = @id::int AND NOT published AND COALESCE((
	SELECT e.to_state FROM claim_event_processed e
	WHERE e.work_id = @id::int ORDER BY e.event_id DESC LIMIT 1
), '') <> @hidden_state::text;

-- name: UnpublishPatch :exec
UPDATE patch SET published = false, updated = now() WHERE id = $1;

-- user_message.link has no foreign key, so a page's notices go by hand (019).
-- Links to the page start /galgame/<id> and may carry the tab in a query; left
-- behind, a notice outlives the page it points at and 404s.
-- name: DeletePatchMessages :exec
DELETE FROM user_message
WHERE link = '/galgame/' || @id::int
   OR link LIKE '/galgame/' || @id::int || '?%'
   OR link IN (SELECT '/resource/' || r.id FROM patch_resource r WHERE r.galgame_id = @id::int);

-- name: DeletePatch :exec
DELETE FROM patch WHERE id = $1;

-- name: IncrementPatchView :exec
UPDATE patch SET view = view + 1 WHERE id = $1;

-- name: IncrementPatchDownload :exec
UPDATE patch SET download = download + 1 WHERE id = $1;

-- name: ListRandomPatchIDs :many
SELECT id FROM patch WHERE (@include_empty::bool OR resource_count > 0) ORDER BY random() LIMIT @page_limit::int;

-- name: AddResourceCount :exec
UPDATE patch SET resource_count = GREATEST(resource_count + @delta::int, 0) WHERE id = @id;

-- name: AddCommentCount :exec
UPDATE patch SET comment_count = GREATEST(comment_count + @delta::int, 0) WHERE id = @id;

-- name: AddFavoriteCount :exec
UPDATE patch SET favorite_count = GREATEST(favorite_count + @delta::int, 0) WHERE id = @id;

-- The facet arrays the browse filters read, rebuilt from the page's resources.
-- name: RecalculatePatchFacets :exec
UPDATE patch p SET
	type = COALESCE((SELECT jsonb_agg(DISTINCT e.v ORDER BY e.v) FROM patch_resource r
		CROSS JOIN LATERAL jsonb_array_elements_text(r.type) AS e(v) WHERE r.galgame_id = p.id), '[]'::jsonb),
	language = COALESCE((SELECT jsonb_agg(DISTINCT e.v ORDER BY e.v) FROM patch_resource r
		CROSS JOIN LATERAL jsonb_array_elements_text(r.language) AS e(v) WHERE r.galgame_id = p.id), '[]'::jsonb),
	platform = COALESCE((SELECT jsonb_agg(DISTINCT e.v ORDER BY e.v) FROM patch_resource r
		CROSS JOIN LATERAL jsonb_array_elements_text(r.platform) AS e(v) WHERE r.galgame_id = p.id), '[]'::jsonb),
	updated = now()
WHERE p.id = $1;

-- name: GetRedirect :one
SELECT new_id FROM patch_redirect WHERE scope = @scope AND old_id = @old_id;

-- Contributors.

-- name: ListContributorIDs :many
SELECT user_id FROM user_patch_contribute_relation WHERE galgame_id = $1;

-- name: AddContributor :execrows
INSERT INTO user_patch_contribute_relation (user_id, galgame_id, created, updated)
VALUES (@user_id, @galgame_id, now(), now())
ON CONFLICT DO NOTHING;

-- name: IncrementContributeCount :exec
UPDATE patch SET contribute_count = contribute_count + 1 WHERE id = $1;

-- Resources.

-- name: GetResource :one
SELECT * FROM patch_resource WHERE id = $1;

-- name: GetResourcePatchID :one
SELECT galgame_id FROM patch_resource WHERE id = $1;

-- name: ListPatchResources :many
SELECT * FROM patch_resource WHERE galgame_id = $1 AND status <> 2
ORDER BY display_order ASC NULLS LAST, update_time DESC, id DESC;

-- name: ListPatchArtifactUUIDs :many
SELECT artifact_uuid FROM patch_resource WHERE galgame_id = $1 AND artifact_uuid <> '';

-- name: CreateResource :one
INSERT INTO patch_resource (storage, name, model_name, localization_group_name, size, code, password, note,
	archive_comment, blake3, s3_key, artifact_uuid, content, type, language, platform, user_id, galgame_id,
	update_time, created, updated)
VALUES (@storage, @name, @model_name, @localization_group_name, @size, @code, @password, @note,
	@archive_comment, @blake3, @s3_key, @artifact_uuid, @content, @type, @language, @platform, @user_id, @galgame_id,
	now(), now(), now())
RETURNING *;

-- What an edit owns, and nothing else: the row used to be written back whole,
-- which put back the download, like and moderation status it was read with.
-- name: UpdateResource :one
UPDATE patch_resource SET
	storage = @storage, name = @name, model_name = @model_name, size = @size, code = @code, password = @password,
	note = @note, archive_comment = @archive_comment, blake3 = @blake3, s3_key = @s3_key,
	artifact_uuid = @artifact_uuid, content = @content, type = @type, language = @language, platform = @platform,
	update_time = now(), updated = now()
WHERE id = @id
RETURNING *;

-- name: DeleteResourceMessages :exec
DELETE FROM user_message
WHERE link = '/resource/' || @id::int OR link LIKE '/resource/' || @id::int || '#%';

-- name: DeleteResource :execrows
DELETE FROM patch_resource WHERE id = $1;

-- name: IncrementResourceDownload :exec
UPDATE patch_resource SET download = download + 1 WHERE id = $1;

-- name: AddResourceLikeCount :exec
UPDATE patch_resource SET like_count = GREATEST(like_count + @delta::int, 0) WHERE id = @id;

-- name: ToggleResourceStatus :exec
UPDATE patch_resource SET status = CASE status WHEN 0 THEN 1 WHEN 1 THEN 0 ELSE status END WHERE id = $1;

-- name: SetResourceStatus :exec
UPDATE patch_resource SET status = @status, updated = now() WHERE id = @id;

-- name: RestoreHiddenResource :exec
UPDATE patch_resource SET status = 0, updated = now() WHERE id = $1 AND status = 2;

-- name: CountPatchResourcesIn :one
SELECT count(*) FROM patch_resource WHERE galgame_id = @galgame_id AND status <> 2 AND id = ANY(@ids::int[]);

-- name: ClearResourceOrder :exec
UPDATE patch_resource SET display_order = NULL WHERE galgame_id = $1 AND display_order IS NOT NULL;

-- name: SetResourceOrder :exec
UPDATE patch_resource r SET display_order = o.position
FROM unnest(@ids::int[]) WITH ORDINALITY AS o(id, position)
WHERE r.id = o.id;

-- name: ListResourceCoverage :many
SELECT 'type'::text AS facet, e.v::text AS value
FROM patch_resource r CROSS JOIN LATERAL jsonb_array_elements_text(r.type) AS e(v)
WHERE r.galgame_id = @galgame_id::int AND r.status <> 2 AND e.v <> ''
UNION
SELECT 'language', e.v
FROM patch_resource r CROSS JOIN LATERAL jsonb_array_elements_text(r.language) AS e(v)
WHERE r.galgame_id = @galgame_id::int AND r.status <> 2 AND e.v <> ''
ORDER BY 1, 2;

-- name: ListWrongPasswordArtifacts :many
SELECT source_artifact_uuid FROM patch_resource_normalize
WHERE state = 'failed' AND code = 'wrong_password' AND source_artifact_uuid = ANY(@uuids::text[]);

-- name: RequeueWrongPassword :exec
DELETE FROM patch_resource_normalize
WHERE source_artifact_uuid = $1 AND state = 'failed' AND code = 'wrong_password';

-- False for a resource moderation hid and for one whose work catalog deleted;
-- both answer 404 everywhere.
-- name: IsResourcePublic :one
SELECT EXISTS (
	SELECT 1 FROM patch_resource r
	WHERE r.id = $1 AND r.status <> 2 AND NOT EXISTS (
		SELECT 1 FROM patch p WHERE p.id = r.galgame_id AND p.catalog_deleted_at IS NOT NULL));

-- Likes and favourites of resources.

-- name: GetResourceLikeID :one
SELECT id FROM user_patch_resource_like_relation WHERE user_id = @user_id AND resource_id = @resource_id;

-- name: CreateResourceLike :execrows
INSERT INTO user_patch_resource_like_relation (user_id, resource_id, created, updated)
VALUES (@user_id, @resource_id, now(), now())
ON CONFLICT DO NOTHING;

-- name: DeleteResourceLike :execrows
DELETE FROM user_patch_resource_like_relation WHERE id = $1;

-- name: ListLikedResourceIDs :many
SELECT resource_id FROM user_patch_resource_like_relation
WHERE user_id = @user_id AND resource_id = ANY(@resource_ids::int[]);

-- name: GetResourceFavoriteID :one
SELECT id FROM user_patch_resource_favorite_relation WHERE user_id = @user_id AND resource_id = @resource_id;

-- name: CreateResourceFavorite :exec
INSERT INTO user_patch_resource_favorite_relation (user_id, resource_id, created, updated)
VALUES (@user_id, @resource_id, now(), now());

-- name: DeleteResourceFavorite :exec
DELETE FROM user_patch_resource_favorite_relation WHERE id = $1;

-- name: ListFavoritedResourceIDs :many
SELECT resource_id FROM user_patch_resource_favorite_relation
WHERE user_id = @user_id AND resource_id = ANY(@resource_ids::int[]);

-- name: ListResourceFavoriterIDs :many
SELECT user_id FROM user_patch_resource_favorite_relation WHERE resource_id = @resource_id AND user_id <> @except_user;

-- History of a resource.

-- name: CreateFileHistory :exec
INSERT INTO patch_resource_file_history (resource_id, old_storage, old_s3_key, old_artifact_uuid, old_blake3,
	old_size, old_content, reason, actor_id, actor_role, created_at)
VALUES (@resource_id, @old_storage, @old_s3_key, @old_artifact_uuid, @old_blake3,
	@old_size, @old_content, @reason, @actor_id, @actor_role, now());

-- name: CreateRevision :exec
INSERT INTO patch_resource_revision (resource_id, action, changes, reason, actor_id, actor_role, created_at)
VALUES (@resource_id, @action, @changes, @reason, @actor_id, @actor_role, now());

-- name: CountRevisions :one
SELECT count(*) FROM patch_resource_revision WHERE resource_id = $1;

-- name: ListRevisions :many
SELECT * FROM patch_resource_revision WHERE resource_id = @resource_id
ORDER BY created_at DESC, id DESC
LIMIT @page_limit::int OFFSET @page_offset::int;

-- Local accounts.

-- name: EnsureUser :exec
INSERT INTO "user" (id, created, updated) VALUES ($1, now(), now()) ON CONFLICT DO NOTHING;

-- name: ListLocalUserIDs :many
SELECT id FROM "user" WHERE id = ANY(@ids::bigint[]) AND id <> @except_user::int;
