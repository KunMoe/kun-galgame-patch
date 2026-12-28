package repository

import (
	"errors"
	"fmt"
	"slices"

	"kun-galgame-patch-api/internal/platform/patch/model"
	"kun-galgame-patch-api/pkg/catalogv2"
	"kun-galgame-patch-api/pkg/utils"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type PatchRepository struct {
	db *gorm.DB
}

var ErrForeignResource = errors.New("resource does not belong to this page")

func New(db *gorm.DB) *PatchRepository {
	return &PatchRepository{db: db}
}

func (r *PatchRepository) CreatePatch(patch *model.Patch) error {
	return r.db.Create(patch).Error
}

func (r *PatchRepository) GetPatchByID(id int) (*model.Patch, error) {
	var patch model.Patch
	err := r.db.First(&patch, id).Error
	return &patch, err
}

// MarkIndexed publishes the page on a resource landing. A page whose latest
// claim event hid it stays unpublished: the ban is what unpublished it, and a
// resource is not an unban.
func (r *PatchRepository) MarkIndexed(gid int) error {
	if err := r.db.Model(&model.Patch{}).Where("id = ? AND is_stub", gid).
		Update("is_stub", false).Error; err != nil {
		return err
	}
	return r.db.Exec(`
		UPDATE patch SET published = true
		WHERE id = ? AND NOT published AND COALESCE((
			SELECT to_state FROM claim_event_processed
			WHERE work_id = ? ORDER BY event_id DESC LIMIT 1
		), '') <> ?`, gid, gid, catalogv2.ClaimStateHidden).Error
}

func (r *PatchRepository) Unpublish(gid int) error {
	return r.db.Model(&model.Patch{}).Where("id = ?", gid).
		Update("published", false).Error
}

func (r *PatchRepository) GetPatchesByIDs(ids []int) ([]model.Patch, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var rows []model.Patch
	if err := r.db.Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	byID := make(map[int]model.Patch, len(rows))
	for _, p := range rows {
		byID[p.ID] = p
	}
	ordered := make([]model.Patch, 0, len(rows))
	for _, id := range ids {
		if p, ok := byID[id]; ok {
			ordered = append(ordered, p)
		}
	}
	return ordered, nil
}

func (r *PatchRepository) GetPatchDetail(id int) (*model.Patch, error) {
	var patch model.Patch
	err := r.db.First(&patch, id).Error
	return &patch, err
}

func (r *PatchRepository) UpdatePatch(patch *model.Patch) error {
	return r.db.Save(patch).Error
}

func (r *PatchRepository) DeletePatch(id int) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		// The page is one route now, so every link to it starts /galgame/<id>
		// and carries the tab in a query -- the LIKE has to admit `?` as well
		// as `/`, or a "您收藏的游戏发布了新补丁资源" notice outlives the page
		// it points at and 404s. user_message.link has no foreign key, which is
		// why this cascade is written by hand (migration 019).
		if err := tx.Exec(
			`DELETE FROM user_message
			 WHERE link = ?
			    OR link LIKE ?
			    OR link IN (SELECT '/resource/' || id FROM patch_resource WHERE galgame_id = ?)`,
			fmt.Sprintf("/galgame/%d", id), fmt.Sprintf("/galgame/%d?%%", id), id,
		).Error; err != nil {
			return err
		}
		return tx.Delete(&model.Patch{}, id).Error
	})
}

func (r *PatchRepository) GetPatchLiveArtifactUUIDs(patchID int) ([]string, error) {
	var uuids []string
	err := r.db.Model(&model.PatchResource{}).
		Where("galgame_id = ? AND artifact_uuid <> ''", patchID).
		Pluck("artifact_uuid", &uuids).Error
	return uuids, err
}

func (r *PatchRepository) IncrementView(id int) error {
	return r.db.Model(&model.Patch{}).Where("id = ?", id).
		UpdateColumn("view", gorm.Expr("view + 1")).Error
}

func (r *PatchRepository) GetRandomPatchID(includeEmpty bool) (int, error) {
	var id int
	q := r.db.Model(&model.Patch{}).Select("id")
	if !includeEmpty {
		q = q.Where("resource_count > 0")
	}
	err := q.Order("RANDOM()").Limit(1).Scan(&id).Error
	return id, err
}

func (r *PatchRepository) GetRandomPatchIDs(n int, includeEmpty bool) ([]int, error) {
	if n <= 0 {
		return nil, nil
	}
	var ids []int
	q := r.db.Model(&model.Patch{}).Select("id")
	if !includeEmpty {
		q = q.Where("resource_count > 0")
	}
	err := q.Order("RANDOM()").Limit(n).Scan(&ids).Error
	return ids, err
}

func (r *PatchRepository) GetResourcePatchID(resourceID int) (int, error) {
	var patchID int
	err := r.db.Model(&model.PatchResource{}).Where("id = ?", resourceID).
		Pluck("galgame_id", &patchID).Error
	if err != nil {
		return 0, err
	}
	if patchID == 0 {
		return 0, gorm.ErrRecordNotFound
	}
	return patchID, nil
}

func (r *PatchRepository) GetResources(patchID int) ([]model.PatchResource, error) {
	var resources []model.PatchResource
	err := r.db.Where("galgame_id = ? AND status <> 2", patchID).
		Order("display_order ASC NULLS LAST, update_time DESC, id DESC").
		Find(&resources).Error
	return resources, err
}

func (r *PatchRepository) SetResourceOrder(patchID int, resourceIDs []int) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if len(resourceIDs) > 0 {
			var n int64
			if err := tx.Model(&model.PatchResource{}).
				Where("galgame_id = ? AND status <> 2 AND id IN ?", patchID, resourceIDs).
				Count(&n).Error; err != nil {
				return err
			}
			if int(n) != len(resourceIDs) {
				return ErrForeignResource
			}
		}
		if err := tx.Exec(`UPDATE patch_resource SET display_order = NULL
			WHERE galgame_id = ? AND display_order IS NOT NULL`, patchID).Error; err != nil {
			return err
		}
		for i, id := range resourceIDs {
			if err := tx.Exec(`UPDATE patch_resource SET display_order = ? WHERE id = ?`, i+1, id).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// ResourceCoverage answers "what does this page already have", which is a
// question about type AND language: a bot deciding whether a 汉化 already
// exists cannot read that off type alone -- "manual" is equally a hand-made
// Japanese fix -- so both axes ship together.
type ResourceCoverage struct {
	Types     []string `json:"types"`
	Languages []string `json:"languages"`
}

func (r *PatchRepository) ResourceCoverage(galgameID int) (ResourceCoverage, error) {
	var rows []struct {
		Facet string
		Value string
	}
	cov := ResourceCoverage{Types: []string{}, Languages: []string{}}
	err := r.db.Raw(`
		select 'type' as facet, v as value
		from patch_resource, jsonb_array_elements_text(type) as v
		where galgame_id = ? and status <> 2 and v <> ''
		union
		select 'language', v
		from patch_resource, jsonb_array_elements_text(language) as v
		where galgame_id = ? and status <> 2 and v <> ''
		order by 1, 2
	`, galgameID, galgameID).Scan(&rows).Error
	for _, row := range rows {
		if row.Facet == "type" {
			cov.Types = append(cov.Types, row.Value)
		} else {
			cov.Languages = append(cov.Languages, row.Value)
		}
	}
	return cov, err
}

func (r *PatchRepository) CreateResource(resource *model.PatchResource) error {
	return r.db.Create(resource).Error
}

// MarkAwaitingPassword flags the hosted files the normalize lane could not
// open with the resource's password.
func (r *PatchRepository) MarkAwaitingPassword(rs []model.PatchResource) error {
	uuids := make([]string, 0, len(rs))
	for _, res := range rs {
		if res.Storage == "s3" && res.ArtifactUUID != "" {
			uuids = append(uuids, res.ArtifactUUID)
		}
	}
	if len(uuids) == 0 {
		return nil
	}
	var locked []string
	if err := r.db.Raw(`SELECT source_artifact_uuid FROM patch_resource_normalize
		WHERE state = 'failed' AND code = 'wrong_password' AND source_artifact_uuid IN ?`, uuids).
		Scan(&locked).Error; err != nil {
		return err
	}
	for i := range rs {
		rs[i].AwaitingPassword = slices.Contains(locked, rs[i].ArtifactUUID)
	}
	return nil
}

func (r *PatchRepository) GetResourceByID(id int) (*model.PatchResource, error) {
	var resource model.PatchResource
	err := r.db.First(&resource, id).Error
	return &resource, err
}

func (r *PatchRepository) DeleteResource(id int) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(
			"DELETE FROM user_message WHERE link = ? OR link LIKE ?",
			fmt.Sprintf("/resource/%d", id),
			fmt.Sprintf("/resource/%d#%%", id),
		).Error; err != nil {
			return err
		}
		res := tx.Delete(&model.PatchResource{}, id)
		if res.Error == nil && res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return res.Error
	})
}

func (r *PatchRepository) IncrementResourceDownload(resourceID, patchID int) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.PatchResource{}).Where("id = ?", resourceID).
			UpdateColumn("download", gorm.Expr("download + 1")).Error; err != nil {
			return err
		}
		return tx.Model(&model.Patch{}).Where("id = ?", patchID).
			UpdateColumn("download", gorm.Expr("download + 1")).Error
	})
}

func (r *PatchRepository) ToggleResourceStatus(resourceID int) error {
	return r.db.Model(&model.PatchResource{}).Where("id = ?", resourceID).
		UpdateColumn("status", gorm.Expr("CASE WHEN status = 0 THEN 1 WHEN status = 1 THEN 0 ELSE status END")).Error
}

func (r *PatchRepository) SetResourceStatus(id, status int) error {
	return r.db.Model(&model.PatchResource{}).Where("id = ?", id).
		Update("status", status).Error
}

func (r *PatchRepository) RestoreResourceFromModHide(id int) error {
	return r.db.Model(&model.PatchResource{}).Where("id = ? AND status = 2", id).
		Update("status", 0).Error
}

func (r *PatchRepository) FindResourceLike(userID, resourceID int) (*model.UserPatchResourceLikeRelation, error) {
	var rel model.UserPatchResourceLikeRelation
	err := r.db.Where("user_id = ? AND resource_id = ?", userID, resourceID).First(&rel).Error
	return &rel, err
}

// CreateResourceLike and DeleteResourceLike report whether they changed a row,
// which is how the loser of two racing toggles learns there is nothing to count.
func (r *PatchRepository) CreateResourceLike(rel *model.UserPatchResourceLikeRelation) (bool, error) {
	res := r.db.Clauses(clause.OnConflict{DoNothing: true}).Create(rel)
	return res.RowsAffected > 0, res.Error
}

func (r *PatchRepository) DeleteResourceLike(id int) (bool, error) {
	res := r.db.Delete(&model.UserPatchResourceLikeRelation{}, id)
	return res.RowsAffected > 0, res.Error
}

func (r *PatchRepository) FindResourceFavorite(userID, resourceID int) (*model.UserPatchResourceFavoriteRelation, error) {
	var rel model.UserPatchResourceFavoriteRelation
	err := r.db.Where("user_id = ? AND resource_id = ?", userID, resourceID).First(&rel).Error
	return &rel, err
}

func (r *PatchRepository) CreateResourceFavorite(rel *model.UserPatchResourceFavoriteRelation) error {
	return r.db.Create(rel).Error
}

func (r *PatchRepository) DeleteResourceFavorite(id int) error {
	return r.db.Delete(&model.UserPatchResourceFavoriteRelation{}, id).Error
}

func (r *PatchRepository) GetContributorIDs(patchID int) ([]int, error) {
	var ids []int
	err := r.db.Table("user_patch_contribute_relation").
		Where("galgame_id = ?", patchID).
		Pluck("user_id", &ids).Error
	return ids, err
}

func (r *PatchRepository) EnsureContributor(userID, patchID int) error {
	rel := model.UserPatchContributeRelation{UserID: userID, GalgameID: patchID}
	result := r.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&rel)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected > 0 {
		return r.db.Model(&model.Patch{}).Where("id = ?", patchID).
			UpdateColumn("contribute_count", gorm.Expr("contribute_count + 1")).Error
	}
	return nil
}

func (r *PatchRepository) RecalculatePatchAggregates(patchID int) error {
	var resources []model.PatchResource
	r.db.Where("galgame_id = ?", patchID).Select("type", "language", "platform").Find(&resources)

	typeSet := make(map[string]bool)
	langSet := make(map[string]bool)
	platSet := make(map[string]bool)
	for _, res := range resources {
		for _, t := range res.Type {
			typeSet[t] = true
		}
		for _, l := range res.Language {
			langSet[l] = true
		}
		for _, p := range res.Platform {
			platSet[p] = true
		}
	}

	return r.db.Model(&model.Patch{}).Where("id = ?", patchID).Updates(map[string]any{
		"type":     model.JSONArray(setToSlice(typeSet)),
		"language": model.JSONArray(setToSlice(langSet)),
		"platform": model.JSONArray(setToSlice(platSet)),
	}).Error
}

func (r *PatchRepository) UpdateCount(patchID int, field string, delta int) error {
	expr := fmt.Sprintf("%s + %d", field, delta)
	if delta < 0 {
		expr = fmt.Sprintf("GREATEST(%s + %d, 0)", field, delta)
	}
	return r.db.Model(&model.Patch{}).Where("id = ?", patchID).
		UpdateColumn(field, gorm.Expr(expr)).Error
}

func (r *PatchRepository) GetLikedResourceIDs(userID int, resourceIDs []int) ([]int, error) {
	var ids []int
	err := r.db.Model(&model.UserPatchResourceLikeRelation{}).
		Where("user_id = ? AND resource_id IN ?", userID, resourceIDs).
		Pluck("resource_id", &ids).Error
	return ids, err
}

func (r *PatchRepository) GetFavoritedResourceIDs(userID int, resourceIDs []int) ([]int, error) {
	var ids []int
	err := r.db.Model(&model.UserPatchResourceFavoriteRelation{}).
		Where("user_id = ? AND resource_id IN ?", userID, resourceIDs).
		Pluck("resource_id", &ids).Error
	return ids, err
}

func setToSlice(s map[string]bool) []string {
	result := make([]string, 0, len(s))
	for k := range s {
		result = append(result, k)
	}
	return result
}

// ResourceIsPublic is false for a resource moderation hid and for one whose
// work catalog deleted; both answer 404 everywhere.
func (r *PatchRepository) ResourceIsPublic(resourceID int) (bool, error) {
	var ok bool
	err := r.db.Raw(`SELECT EXISTS (SELECT 1 FROM patch_resource WHERE id = ? AND status <> 2 AND `+
		utils.LiveWorkResource("patch_resource")+`)`, resourceID).Scan(&ok).Error
	return ok, err
}

func (r *PatchRepository) GetResourceRevisions(resourceID, offset, limit int) ([]model.PatchResourceRevision, int64, error) {
	var rows []model.PatchResourceRevision
	var total int64
	base := r.db.Model(&model.PatchResourceRevision{}).Where("resource_id = ?", resourceID)
	if err := base.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := base.Session(&gorm.Session{}).
		Order("created_at DESC, id DESC").
		Offset(offset).Limit(limit).
		Find(&rows).Error
	return rows, total, err
}
