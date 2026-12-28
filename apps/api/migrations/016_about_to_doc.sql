-- +goose Up
-- +goose StatementBegin
-- 016_about_to_doc: unify /about + /blog into one `doc` feature.
--
-- about_post (migration 014) already has the doc structure: category (its
-- `directory`), slug, markdown content, tree-able layout. Promote it to `doc`
-- and add the admin/blog capabilities: publish status, image_service banner
-- hash, view counter, author user_id. The standalone `blog` table (migration
-- 015) is redundant once docs are admin-managed — it was empty, so drop it.
--
-- One-shot (renames aren't idempotent) — tracked by _migrations, runs once.

ALTER TABLE about_post RENAME COLUMN directory TO category;
ALTER TABLE about_post ADD COLUMN IF NOT EXISTS status SMALLINT NOT NULL DEFAULT 1; -- existing about posts = published
ALTER TABLE about_post ADD COLUMN IF NOT EXISTS banner_image_hash CHAR(64) NOT NULL DEFAULT '';
ALTER TABLE about_post ADD COLUMN IF NOT EXISTS view INTEGER NOT NULL DEFAULT 0;
ALTER TABLE about_post ADD COLUMN IF NOT EXISTS user_id INTEGER NOT NULL DEFAULT 0;

-- Seed the author from the legacy frontmatter author_uid.
UPDATE about_post SET user_id = author_uid WHERE user_id = 0 AND author_uid > 0;

ALTER TABLE about_post RENAME TO doc;

DROP INDEX IF EXISTS idx_about_post_directory;
DROP INDEX IF EXISTS idx_about_post_date;
CREATE INDEX IF NOT EXISTS idx_doc_category ON doc(category);
CREATE INDEX IF NOT EXISTS idx_doc_status_date ON doc(status, date DESC);

DROP TABLE IF EXISTS blog;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- Reverse 016: doc → about_post (drop added columns, restore directory name)
-- and recreate the empty blog table (migration 015 shape).
ALTER TABLE doc RENAME TO about_post;
DROP INDEX IF EXISTS idx_doc_category;
DROP INDEX IF EXISTS idx_doc_status_date;
ALTER TABLE about_post DROP COLUMN IF EXISTS status;
ALTER TABLE about_post DROP COLUMN IF EXISTS banner_image_hash;
ALTER TABLE about_post DROP COLUMN IF EXISTS view;
ALTER TABLE about_post DROP COLUMN IF EXISTS user_id;
ALTER TABLE about_post RENAME COLUMN category TO directory;
CREATE INDEX IF NOT EXISTS idx_about_post_directory ON about_post(directory);
CREATE INDEX IF NOT EXISTS idx_about_post_date ON about_post(date DESC);

CREATE TABLE IF NOT EXISTS blog (
    id                BIGSERIAL    PRIMARY KEY,
    title             VARCHAR(255) NOT NULL DEFAULT '',
    summary           TEXT         NOT NULL DEFAULT '',
    content           TEXT         NOT NULL DEFAULT '',
    banner_image_hash CHAR(64)     NOT NULL DEFAULT '',
    status            SMALLINT     NOT NULL DEFAULT 0,
    pin               BOOLEAN      NOT NULL DEFAULT false,
    view              INTEGER      NOT NULL DEFAULT 0,
    user_id           INTEGER      NOT NULL DEFAULT 0,
    created           TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated           TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_blog_status_pin_created ON blog(status, pin DESC, created DESC);
-- +goose StatementEnd
