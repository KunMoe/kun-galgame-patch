package repository

import (
	"kun-galgame-patch-api/internal/platform/patch/model"
	"kun-galgame-patch-api/internal/platform/patch/repository/sqlcgen"
)

func patchFromRow(p sqlcgen.Patch) model.Patch {
	return model.Patch{
		ID: p.ID, VndbID: p.VndbID, BangumiID: p.BangumiID, Status: p.Status, Download: p.Download, View: p.View,
		ResourceUpdateTime: p.ResourceUpdateTime, Type: p.Type, Language: p.Language, Platform: p.Platform,
		FavoriteCount: p.FavoriteCount, ContributeCount: p.ContributeCount, CommentCount: p.CommentCount,
		ResourceCount: p.ResourceCount, ContentLimit: p.ContentLimit, CatalogDeletedAt: p.CatalogDeletedAt,
		CatalogDeletedReason: p.CatalogDeletedReason, IsStub: p.IsStub, Published: p.Published,
		CreatorID: p.CreatorID, ReleaseDate: p.ReleaseDate, UserID: p.UserID, Created: p.Created, Updated: p.Updated,
	}
}

func resourceFromRow(r sqlcgen.PatchResource) model.PatchResource {
	return model.PatchResource{
		ID: r.ID, Storage: r.Storage, Name: r.Name, ModelName: r.ModelName,
		LocalizationGroupName: r.LocalizationGroupName, Size: r.Size, Code: r.Code, Password: r.Password,
		Note: r.Note, ArchiveComment: r.ArchiveComment, Blake3: r.Blake3, S3Key: r.S3Key,
		ArtifactUUID: r.ArtifactUUID, Content: r.Content, Type: r.Type, Language: r.Language, Platform: r.Platform,
		Download: r.Download, Status: r.Status, DisplayOrder: r.DisplayOrder, UpdateTime: r.UpdateTime,
		LikeCount: r.LikeCount, UserID: r.UserID, GalgameID: r.GalgameID, Created: r.Created, Updated: r.Updated,
	}
}

func resourcesFromRows(rows []sqlcgen.PatchResource) []model.PatchResource {
	out := make([]model.PatchResource, len(rows))
	for i, r := range rows {
		out[i] = resourceFromRow(r)
	}
	return out
}
