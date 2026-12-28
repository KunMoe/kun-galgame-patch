-- +goose Up
-- +goose StatementBegin
-- 061: browsing history for this site's own objects (2026-11-27, infra spec
-- 2.93.0). /v2/me/history holds catalog works only, so a resource a reader
-- opened is kept here, one row per (user, resource), on the central rules:
-- revisits under a minute apart count once, 90 days, 500 per user.
--
-- browsing_history_control mirrors GET /v2/browsing-history/changes: whether
-- the account switched browsing history off, and the latest cleared_at at or
-- before which every app must drop its history. It has no foreign key to
-- "user" because the feed names every NextMoe account that ever switched off
-- or cleared, including ones that have never signed in here and so have no
-- local row; without its row such an account would be recorded on its first
-- visit despite being off.
--
-- The feed's cursor lives in cron_state under 'browsing_history_changes'.
--
-- New tables only; no existing rows are touched.

CREATE TABLE IF NOT EXISTS resource_view_history (
    user_id         integer     NOT NULL REFERENCES "user"(id) ON DELETE CASCADE,
    resource_id     integer     NOT NULL REFERENCES patch_resource(id) ON DELETE CASCADE,
    first_viewed_at timestamptz NOT NULL,
    last_viewed_at  timestamptz NOT NULL,
    view_count      integer     NOT NULL DEFAULT 1,
    PRIMARY KEY (user_id, resource_id)
);

CREATE INDEX IF NOT EXISTS resource_view_history_recent_idx
    ON resource_view_history (user_id, last_viewed_at DESC, resource_id DESC);
CREATE INDEX IF NOT EXISTS resource_view_history_expiry_idx
    ON resource_view_history (last_viewed_at);
CREATE INDEX IF NOT EXISTS resource_view_history_resource_idx
    ON resource_view_history (resource_id);

CREATE TABLE IF NOT EXISTS browsing_history_control (
    user_id    integer     PRIMARY KEY,
    off        boolean     NOT NULL,
    cleared_at timestamptz,
    changed_at timestamptz NOT NULL
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- Dropping these loses every reader's resource history and the mirrored
-- switches. The feed cursor goes with them, so a re-applied 061 drains the
-- feed again from an empty cursor and rebuilds browsing_history_control.
DROP TABLE IF EXISTS browsing_history_control;
DROP TABLE IF EXISTS resource_view_history;
DELETE FROM cron_state WHERE name = 'browsing_history_changes';
-- +goose StatementEnd
