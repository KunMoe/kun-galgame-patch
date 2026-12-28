-- +goose Up
-- +goose StatementBegin
-- 031: `patch.published` is the sticky SEO/index flag.
--
-- 方案③: catalog is the existence layer, so a moyu patch page is reachable
-- for every work. `published` is true once a resource has been accepted on
-- this site, and it stays true if those rows are later deleted. Hidden/ban
-- still unpublishes in application code. The claim-event cron must not flip
-- this on live/draft.
--
-- Backfill is "has a resource today". Deleted history is gone, so ever-had
-- cannot be reconstructed.

ALTER TABLE patch ADD COLUMN IF NOT EXISTS published BOOLEAN NOT NULL DEFAULT FALSE;

UPDATE patch p
SET published = EXISTS (
  SELECT 1 FROM patch_resource r WHERE r.galgame_id = p.id
);

COMMENT ON COLUMN patch.published IS
  'Sticky SEO/index flag (031). True after the first patch_resource on this row; not cleared when resources are deleted. Independent of catalog claim_state.';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- Restores the column comment only if it existed; the backfill cannot
-- reconstruct pre-031 values. Rolling forward again is 031 up.

ALTER TABLE patch DROP COLUMN IF EXISTS published;
-- +goose StatementEnd
