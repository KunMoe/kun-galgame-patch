-- 063: indexes for the resource list and for a game's own resources.
--
-- patch_resource had no index on galgame_id and none on created, so the list's
-- every page, its count and every game page read the whole table: 18 million
-- sequential scans in production by 2026-12-28, when the site's own sitemap
-- builder paging through /resource took the median answer from 16 ms to 396 ms.
--
-- Measured on 35,000 rows: page 1 went from 24 ms to 0.15 ms, page 100 from
-- 39 ms to 7 ms, the count from 14 ms to 4 ms, one game's resources from 16 ms
-- to 0.1 ms.
--
-- download and like_count are left without one on purpose. 80% of this table's
-- updates are heap-only, most of them a download being counted; an index on
-- download would end that for every one of them.
--
-- No rows are touched. Building both takes well under a second at this size.

-- +goose Up
CREATE INDEX IF NOT EXISTS idx_patch_resource_galgame_status ON patch_resource (galgame_id, status);
CREATE INDEX IF NOT EXISTS idx_patch_resource_public_created ON patch_resource (created DESC, id DESC) WHERE status = 0;

-- +goose Down
DROP INDEX IF EXISTS idx_patch_resource_public_created;
DROP INDEX IF EXISTS idx_patch_resource_galgame_status;
