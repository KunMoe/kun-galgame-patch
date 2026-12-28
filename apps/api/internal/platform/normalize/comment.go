package normalize

import (
	"context"
	"errors"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/normalize/sqlcgen"
	"kun-galgame-patch-api/pkg/artifactclient"

	"github.com/jackc/pgx/v5"
)

type CommentSource struct {
	ResourceID         int    `json:"resource_id"`
	SourceArtifactUUID string `json:"source_artifact_uuid"`
	Filename           string `json:"filename"`
	DownloadURL        string `json:"download_url"`
	Bytes              int64  `json:"bytes"`
}

// CommentSources lists the sources whose comment was never read and that still
// exist: the resource's file, or an original waiting out keepOriginal. next is
// the last uuid scanned, "" once the list is exhausted; a source the artifact
// service no longer holds is skipped, so the page can be shorter than next
// implies.
func (s *Service) CommentSources(ctx context.Context, limit int, after string) ([]CommentSource, string, error) {
	rows, err := s.q.ListUnreadComments(ctx, sqlcgen.ListUnreadCommentsParams{After: after, PageLimit: limit})
	if err != nil {
		return nil, "", err
	}
	out := make([]CommentSource, 0, len(rows))
	for _, row := range rows {
		meta, err := s.art.Get(ctx, row.SourceArtifactUUID)
		if errors.Is(err, artifactclient.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, "", err
		}
		dl, err := s.art.Download(ctx, row.SourceArtifactUUID)
		if errors.Is(err, artifactclient.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, "", err
		}
		out = append(out, CommentSource{
			ResourceID:         row.ResourceID,
			SourceArtifactUUID: row.SourceArtifactUUID,
			Filename:           meta.Name,
			DownloadURL:        dl.Url,
			Bytes:              meta.FileSize,
		})
	}
	next := ""
	if len(rows) == limit {
		next = rows[len(rows)-1].SourceArtifactUUID
	}
	return out, next, nil
}

type CommentRequest struct {
	SourceArtifactUUID string `json:"source_artifact_uuid" minLength:"1" format:"uuid"`
	ArchiveComment     string `json:"archive_comment" required:"false"`
}

// RecordComment stores what the forge read from a job's source, and shows it on
// the resource while the resource's file is still that source or its product.
func (s *Service) RecordComment(ctx context.Context, resourceID int, req CommentRequest) error {
	return database.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		job, err := q.SetSourceComment(ctx, sqlcgen.SetSourceCommentParams{
			SourceArtifactUUID: req.SourceArtifactUUID, ResourceID: resourceID, SourceComment: &req.ArchiveComment,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoJob
		}
		if err != nil {
			return err
		}
		file := req.SourceArtifactUUID
		if job.State == "done" {
			file = job.ArtifactUUID
		}
		return q.SetArchiveComment(ctx, sqlcgen.SetArchiveCommentParams{
			ID: resourceID, ArtifactUUID: file, ArchiveComment: req.ArchiveComment,
		})
	})
}
