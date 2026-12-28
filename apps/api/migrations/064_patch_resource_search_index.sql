-- 064: a trigram index for the keyword search over resources.
--
-- The site search looks a keyword up in four columns of patch_resource with
-- ILIKE and had no index for it, so every search read the whole table, twice:
-- once for the count and once for the page. That was 180 ms each on production's
-- 35,000 rows, up to 600 ms with a few searches at a time, and the command
-- palette runs one per pause in typing.
--
-- One index over the four columns joined, rather than four: the query then has a
-- single condition to look up beside galgame_id, which 063 indexed. A keyword
-- holds no whitespace, so a newline between the columns keeps one from matching
-- across two of them. repository.ResourceText must stay this same expression.
--
-- A keyword shorter than three characters has no trigram and still reads the
-- table, once.
--
-- Counting a download or a like touches none of these columns, so those updates
-- stay heap-only. pg_trgm is a trusted extension: the database's owner may
-- create it. No rows are touched.

-- +goose Up
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE INDEX IF NOT EXISTS idx_patch_resource_search ON patch_resource USING gin (
	(name || E'\n' || note || E'\n' || model_name || E'\n' || localization_group_name) gin_trgm_ops
) WHERE status = 0;

-- +goose Down
DROP INDEX IF EXISTS idx_patch_resource_search;
