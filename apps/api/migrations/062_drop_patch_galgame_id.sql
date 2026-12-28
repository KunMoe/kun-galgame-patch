-- 062: patch.galgame_id leaves the databases that were built from these files.
--
-- 004 adds the column and no later migration drops it, but production has not
-- had it since the id realignment (037) made the page id the catalog id: a
-- schema diff on 2026-12-27 found this column and its index to be the only
-- difference between a freshly migrated database and production's snapshot.
-- sqlc reads the schema from these files and names every column of a table it
-- selects, so with the column here every read of patch would ask production
-- for something it does not have.
--
-- Nothing reads or writes it; no rows are touched. On production this is a
-- no-op.

-- +goose Up
DROP INDEX IF EXISTS idx_patch_galgame_id;
ALTER TABLE patch DROP COLUMN IF EXISTS galgame_id;

-- +goose Down
ALTER TABLE patch ADD COLUMN IF NOT EXISTS galgame_id INT NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS idx_patch_galgame_id ON patch (galgame_id);
