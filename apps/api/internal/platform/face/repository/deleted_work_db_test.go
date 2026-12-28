package repository

import (
	"testing"

	"kun-galgame-patch-api/internal/infrastructure/database/testdb"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"
)

// letmoe merges these resources into its packs through this face; a work
// catalog deleted leaves it with every route, and comes back with the work.
func TestTheFaceDropsADeletedWork(t *testing.T) {
	db := feedDB(t)
	repo := New(db, patchRepo.New(db))
	testdb.Exec(t, db, `INSERT INTO patch_resource (id, storage, user_id, galgame_id, updated)
		VALUES ($1, 'user', $2, $3, now()), ($4, 'user', $5, $6, now())`,
		feedRes, feedUser, feedPatch, feedRes2, feedUser, feedOther)
	testdb.Exec(t, db, `UPDATE patch SET catalog_deleted_at = now() WHERE id = $1`, feedPatch)

	if _, err := repo.GetPatch(t.Context(), feedPatch); err == nil {
		t.Error("GetPatch served a deleted work")
	}
	if _, err := repo.GetResource(t.Context(), feedRes); err == nil {
		t.Error("GetResource served a deleted work's resource, and with it the file route")
	}
	rows, err := repo.ResourcesForPatches(t.Context(), []int{feedPatch, feedOther})
	if err != nil || len(rows) != 1 || rows[0].ID != feedRes2 {
		t.Errorf("include=resources = %+v (%v), want only the live work's", rows, err)
	}

	testdb.Exec(t, db, `UPDATE patch SET catalog_deleted_at = NULL WHERE id = $1`, feedPatch)
	if _, err := repo.GetResource(t.Context(), feedRes); err != nil {
		t.Errorf("the restored work's resource is still gone: %v", err)
	}
}
