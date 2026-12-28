package repository

import (
	"context"
	"slices"

	"kun-galgame-patch-api/internal/platform/patch/model"
	"kun-galgame-patch-api/internal/platform/patch/repository/sqlcgen"

	"github.com/jackc/pgx/v5"
)

// GetResource answers pgx.ErrNoRows for a resource that does not exist.
func (r *PatchRepository) GetResource(ctx context.Context, id int) (*model.PatchResource, error) {
	row, err := r.q.GetResource(ctx, id)
	if err != nil {
		return nil, err
	}
	res := resourceFromRow(row)
	return &res, nil
}

func (r *PatchRepository) GetResourcePatchID(ctx context.Context, resourceID int) (int, error) {
	return r.q.GetResourcePatchID(ctx, resourceID)
}

// ListResources are the page's resources, the ones moderation hid left out.
func (r *PatchRepository) ListResources(ctx context.Context, patchID int) ([]model.PatchResource, error) {
	rows, err := r.q.ListPatchResources(ctx, patchID)
	return resourcesFromRows(rows), err
}

func (r *PatchRepository) ListArtifactUUIDs(ctx context.Context, patchID int) ([]string, error) {
	return r.q.ListPatchArtifactUUIDs(ctx, patchID)
}

// CreateResource writes the row and reads back what the database gave it.
func (r *PatchRepository) CreateResource(ctx context.Context, res *model.PatchResource) error {
	row, err := r.q.CreateResource(ctx, sqlcgen.CreateResourceParams{
		Storage: res.Storage, Name: res.Name, ModelName: res.ModelName,
		LocalizationGroupName: res.LocalizationGroupName, Size: res.Size, Code: res.Code, Password: res.Password,
		Note: res.Note, ArchiveComment: res.ArchiveComment, Blake3: res.Blake3, S3Key: res.S3Key,
		ArtifactUUID: res.ArtifactUUID, Content: res.Content, Type: res.Type, Language: res.Language,
		Platform: res.Platform, UserID: res.UserID, GalgameID: res.GalgameID,
	})
	if err != nil {
		return err
	}
	*res = resourceFromRow(row)
	return nil
}

// ResourceEdit is one author's change to a resource and the trail it leaves.
type ResourceEdit struct {
	Resource *model.PatchResource
	// File is what the edit replaced, when it replaced the file.
	File     *model.PatchResourceFileHistory
	Revision *model.PatchResourceRevision
	// RequeueArtifact names a file whose password changed, for the normalize
	// lane to try again: a wrong_password failure is otherwise terminal.
	RequeueArtifact string
}

func (r *PatchRepository) UpdateResource(ctx context.Context, e ResourceEdit) (*model.PatchResource, error) {
	var updated model.PatchResource
	err := r.inTx(ctx, func(q *sqlcgen.Queries) error {
		if h := e.File; h != nil {
			if err := q.CreateFileHistory(ctx, sqlcgen.CreateFileHistoryParams{
				ResourceID: h.ResourceID, OldStorage: h.OldStorage, OldS3Key: h.OldS3Key,
				OldArtifactUUID: h.OldArtifactUUID, OldBlake3: h.OldBlake3, OldSize: h.OldSize,
				OldContent: h.OldContent, Reason: h.Reason, ActorID: h.ActorID, ActorRole: h.ActorRole,
			}); err != nil {
				return err
			}
		}
		if v := e.Revision; v != nil {
			if err := q.CreateRevision(ctx, sqlcgen.CreateRevisionParams{
				ResourceID: v.ResourceID, Action: v.Action, Changes: v.Changes, Reason: v.Reason,
				ActorID: v.ActorID, ActorRole: v.ActorRole,
			}); err != nil {
				return err
			}
		}
		if e.RequeueArtifact != "" {
			if err := q.RequeueWrongPassword(ctx, e.RequeueArtifact); err != nil {
				return err
			}
		}
		res := e.Resource
		row, err := q.UpdateResource(ctx, sqlcgen.UpdateResourceParams{
			ID: res.ID, Storage: res.Storage, Name: res.Name, ModelName: res.ModelName, Size: res.Size,
			Code: res.Code, Password: res.Password, Note: res.Note, ArchiveComment: res.ArchiveComment,
			Blake3: res.Blake3, S3Key: res.S3Key, ArtifactUUID: res.ArtifactUUID, Content: res.Content,
			Type: res.Type, Language: res.Language, Platform: res.Platform,
		})
		updated = resourceFromRow(row)
		return err
	})
	return &updated, err
}

// DeleteResource answers pgx.ErrNoRows when somebody else deleted it first.
func (r *PatchRepository) DeleteResource(ctx context.Context, id int) error {
	return r.inTx(ctx, func(q *sqlcgen.Queries) error {
		if err := q.DeleteResourceMessages(ctx, id); err != nil {
			return err
		}
		n, err := q.DeleteResource(ctx, id)
		if err == nil && n == 0 {
			return pgx.ErrNoRows
		}
		return err
	})
}

func (r *PatchRepository) IncrementResourceDownload(ctx context.Context, resourceID, patchID int) error {
	return r.inTx(ctx, func(q *sqlcgen.Queries) error {
		if err := q.IncrementResourceDownload(ctx, resourceID); err != nil {
			return err
		}
		return q.IncrementPatchDownload(ctx, patchID)
	})
}

func (r *PatchRepository) AddResourceLikeCount(ctx context.Context, id, delta int) error {
	return r.q.AddResourceLikeCount(ctx, sqlcgen.AddResourceLikeCountParams{ID: id, Delta: delta})
}

func (r *PatchRepository) ToggleResourceStatus(ctx context.Context, id int) error {
	return r.q.ToggleResourceStatus(ctx, id)
}

func (r *PatchRepository) SetResourceStatus(ctx context.Context, id, status int) error {
	return r.q.SetResourceStatus(ctx, sqlcgen.SetResourceStatusParams{ID: id, Status: status})
}

func (r *PatchRepository) RestoreResourceFromModHide(ctx context.Context, id int) error {
	return r.q.RestoreHiddenResource(ctx, id)
}

// SetResourceOrder pins resourceIDs to the top of the page in that order and
// unpins every other. An empty list clears the order.
func (r *PatchRepository) SetResourceOrder(ctx context.Context, patchID int, resourceIDs []int) error {
	return r.inTx(ctx, func(q *sqlcgen.Queries) error {
		if len(resourceIDs) > 0 {
			n, err := q.CountPatchResourcesIn(ctx, sqlcgen.CountPatchResourcesInParams{GalgameID: patchID, Ids: resourceIDs})
			if err != nil {
				return err
			}
			if int(n) != len(resourceIDs) {
				return ErrForeignResource
			}
		}
		if err := q.ClearResourceOrder(ctx, patchID); err != nil {
			return err
		}
		return q.SetResourceOrder(ctx, resourceIDs)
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

func (r *PatchRepository) ResourceCoverage(ctx context.Context, patchID int) (ResourceCoverage, error) {
	cov := ResourceCoverage{Types: []string{}, Languages: []string{}}
	rows, err := r.q.ListResourceCoverage(ctx, patchID)
	for _, row := range rows {
		if row.Facet == "type" {
			cov.Types = append(cov.Types, row.Value)
		} else {
			cov.Languages = append(cov.Languages, row.Value)
		}
	}
	return cov, err
}

// MarkAwaitingPassword flags the hosted files the normalize lane could not
// open with the resource's password.
func (r *PatchRepository) MarkAwaitingPassword(ctx context.Context, rs []model.PatchResource) error {
	uuids := make([]string, 0, len(rs))
	for _, res := range rs {
		if res.Storage == "s3" && res.ArtifactUUID != "" {
			uuids = append(uuids, res.ArtifactUUID)
		}
	}
	if len(uuids) == 0 {
		return nil
	}
	locked, err := r.q.ListWrongPasswordArtifacts(ctx, uuids)
	if err != nil {
		return err
	}
	for i := range rs {
		rs[i].AwaitingPassword = slices.Contains(locked, rs[i].ArtifactUUID)
	}
	return nil
}

func (r *PatchRepository) ResourceIsPublic(ctx context.Context, resourceID int) (bool, error) {
	return r.q.IsResourcePublic(ctx, resourceID)
}

// FindResourceLike and FindResourceFavorite answer pgx.ErrNoRows for a
// resource the reader has not marked.
func (r *PatchRepository) FindResourceLike(ctx context.Context, userID, resourceID int) (int, error) {
	return r.q.GetResourceLikeID(ctx, sqlcgen.GetResourceLikeIDParams{UserID: userID, ResourceID: resourceID})
}

// CreateResourceLike and DeleteResourceLike report whether they changed a row,
// which is how the loser of two racing toggles learns there is nothing to count.
func (r *PatchRepository) CreateResourceLike(ctx context.Context, userID, resourceID int) (bool, error) {
	n, err := r.q.CreateResourceLike(ctx, sqlcgen.CreateResourceLikeParams{UserID: userID, ResourceID: resourceID})
	return n > 0, err
}

func (r *PatchRepository) DeleteResourceLike(ctx context.Context, id int) (bool, error) {
	n, err := r.q.DeleteResourceLike(ctx, id)
	return n > 0, err
}

func (r *PatchRepository) LikedResourceIDs(ctx context.Context, userID int, ids []int) ([]int, error) {
	return r.q.ListLikedResourceIDs(ctx, sqlcgen.ListLikedResourceIDsParams{UserID: userID, ResourceIds: ids})
}

func (r *PatchRepository) FindResourceFavorite(ctx context.Context, userID, resourceID int) (int, error) {
	return r.q.GetResourceFavoriteID(ctx, sqlcgen.GetResourceFavoriteIDParams{UserID: userID, ResourceID: resourceID})
}

func (r *PatchRepository) CreateResourceFavorite(ctx context.Context, userID, resourceID int) error {
	return r.q.CreateResourceFavorite(ctx, sqlcgen.CreateResourceFavoriteParams{UserID: userID, ResourceID: resourceID})
}

func (r *PatchRepository) DeleteResourceFavorite(ctx context.Context, id int) error {
	return r.q.DeleteResourceFavorite(ctx, id)
}

func (r *PatchRepository) FavoritedResourceIDs(ctx context.Context, userID int, ids []int) ([]int, error) {
	return r.q.ListFavoritedResourceIDs(ctx, sqlcgen.ListFavoritedResourceIDsParams{UserID: userID, ResourceIds: ids})
}

func (r *PatchRepository) ResourceFavoriterIDs(ctx context.Context, resourceID, except int) ([]int, error) {
	return r.q.ListResourceFavoriterIDs(ctx, sqlcgen.ListResourceFavoriterIDsParams{ResourceID: resourceID, ExceptUser: except})
}

func (r *PatchRepository) ListRevisions(ctx context.Context, resourceID, offset, limit int) ([]model.PatchResourceRevision, int64, error) {
	total, err := r.q.CountRevisions(ctx, resourceID)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.q.ListRevisions(ctx, sqlcgen.ListRevisionsParams{ResourceID: resourceID, PageOffset: offset, PageLimit: limit})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.PatchResourceRevision, len(rows))
	for i, v := range rows {
		out[i] = model.PatchResourceRevision{
			ID: v.ID, ResourceID: v.ResourceID, Action: v.Action, Changes: v.Changes, Reason: v.Reason,
			ActorID: v.ActorID, ActorRole: v.ActorRole, CreatedAt: v.CreatedAt,
		}
	}
	return out, total, nil
}
