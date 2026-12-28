-- name: DeleteReplacedRating :exec
DELETE FROM galgame_rating WHERE user_id = @user_id AND work_id = @work_id AND id <> @id;

-- name: MirrorRating :execrows
INSERT INTO galgame_rating (
        id, work_id, user_id, overall, art, story, music, "character", route, "system", voice, replay_value,
        recommend, spoiler_level, short_summary, short_summary_html, short_summary_text,
        short_summary_has_spoiler, author_state, author_completion, client_id, site, created_at, updated_at)
VALUES (
        @id, @work_id, @user_id, @overall, @art, @story, @music, @character, @route, @system, @voice,
        @replay_value, @recommend, @spoiler_level, @short_summary, @short_summary_html, @short_summary_text,
        @short_summary_has_spoiler, @author_state, @author_completion, @client_id, @site, @created_at,
        @updated_at)
ON CONFLICT (id) DO UPDATE SET
        work_id = EXCLUDED.work_id, user_id = EXCLUDED.user_id, overall = EXCLUDED.overall, art = EXCLUDED.art,
        story = EXCLUDED.story, music = EXCLUDED.music, "character" = EXCLUDED."character",
        route = EXCLUDED.route, "system" = EXCLUDED."system", voice = EXCLUDED.voice,
        replay_value = EXCLUDED.replay_value, recommend = EXCLUDED.recommend,
        spoiler_level = EXCLUDED.spoiler_level, short_summary = EXCLUDED.short_summary,
        short_summary_html = EXCLUDED.short_summary_html, short_summary_text = EXCLUDED.short_summary_text,
        short_summary_has_spoiler = EXCLUDED.short_summary_has_spoiler, author_state = EXCLUDED.author_state,
        author_completion = EXCLUDED.author_completion, client_id = EXCLUDED.client_id, site = EXCLUDED.site,
        created_at = EXCLUDED.created_at, updated_at = EXCLUDED.updated_at
WHERE (
        galgame_rating.work_id, galgame_rating.user_id, galgame_rating.overall, galgame_rating.art,
        galgame_rating.story, galgame_rating.music, galgame_rating."character", galgame_rating.route,
        galgame_rating."system", galgame_rating.voice, galgame_rating.replay_value, galgame_rating.recommend,
        galgame_rating.spoiler_level, galgame_rating.short_summary, galgame_rating.short_summary_html,
        galgame_rating.short_summary_text, galgame_rating.short_summary_has_spoiler,
        galgame_rating.author_state, galgame_rating.author_completion, galgame_rating.client_id,
        galgame_rating.site, galgame_rating.created_at, galgame_rating.updated_at)
IS DISTINCT FROM (
        EXCLUDED.work_id, EXCLUDED.user_id, EXCLUDED.overall, EXCLUDED.art, EXCLUDED.story, EXCLUDED.music,
        EXCLUDED."character", EXCLUDED.route, EXCLUDED."system", EXCLUDED.voice, EXCLUDED.replay_value,
        EXCLUDED.recommend, EXCLUDED.spoiler_level, EXCLUDED.short_summary, EXCLUDED.short_summary_html,
        EXCLUDED.short_summary_text, EXCLUDED.short_summary_has_spoiler, EXCLUDED.author_state,
        EXCLUDED.author_completion, EXCLUDED.client_id, EXCLUDED.site, EXCLUDED.created_at, EXCLUDED.updated_at);

-- name: DeleteRating :execrows
DELETE FROM galgame_rating WHERE id = $1;

-- name: DeleteUserWorkRating :exec
DELETE FROM galgame_rating WHERE user_id = @user_id AND work_id = @work_id;

-- name: GetRating :one
SELECT * FROM galgame_rating WHERE id = $1;

-- name: CountWorkRatings :one
SELECT count(*) FROM galgame_rating WHERE work_id = $1;

-- name: ListWorkRatings :many
SELECT * FROM galgame_rating WHERE work_id = @work_id
ORDER BY created_at DESC, id DESC
LIMIT @page_limit::int OFFSET @page_offset::int;
