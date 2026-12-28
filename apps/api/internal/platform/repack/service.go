// Package repack keeps the derived copy of a hosted resource's file that
// letmoe's forge builds for merged downloads. Its lifecycle lives in migration
// 047's triggers; this package attaches, withdraws and purges.
package repack

import (
	"context"
	"errors"
	"fmt"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/patch/model"
	"kun-galgame-patch-api/internal/platform/repack/sqlcgen"
	"kun-galgame-patch-api/pkg/artifactclient"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrResourceNotFound = errors.New("resource not found, not live, or not a file hosted on moyu")
	ErrSourceChanged    = errors.New("the resource's file is no longer source_artifact_uuid; read /file again and repack the current one")
	ErrArtifactUnusable = errors.New("artifact cannot be attached as a repack")
)

type uploadOwners interface {
	RequireOwner(ctx context.Context, uuid string, userID int) error
}

type Service struct {
	pool   *pgxpool.Pool
	art    *artifactclient.Client
	owners uploadOwners
}

func New(pool *pgxpool.Pool, art *artifactclient.Client, owners uploadOwners) *Service {
	return &Service{pool: pool, art: art, owners: owners}
}

type AttachRequest struct {
	ArtifactUUID       string `json:"artifact_uuid" validate:"required,uuid"`
	SourceArtifactUUID string `json:"source_artifact_uuid" validate:"required,uuid"`
	Blake3             string `json:"blake3" validate:"required,len=64,hexadecimal,lowercase"`
	Bytes              int64  `json:"bytes" validate:"required,min=1"`
	FileCount          int    `json:"file_count" validate:"required,min=1"`
	SourceBlake3       string `json:"source_blake3" validate:"required,len=64,hexadecimal,lowercase"`
}

func unusable(reason string) error { return fmt.Errorf("%w: %s", ErrArtifactUnusable, reason) }

func (s *Service) Attach(ctx context.Context, resourceID, botUserID int, req AttachRequest) (*model.PatchResourceRepack, error) {
	if req.ArtifactUUID == req.SourceArtifactUUID {
		return nil, unusable("it is the resource's own file")
	}
	if err := s.owners.RequireOwner(ctx, req.ArtifactUUID, botUserID); err != nil {
		return nil, err
	}
	meta, err := s.art.Get(ctx, req.ArtifactUUID)
	if errors.Is(err, artifactclient.ErrNotFound) {
		return nil, unusable("no such artifact")
	}
	if err != nil {
		return nil, err
	}
	switch {
	case meta.Status != artifactclient.StatusReady:
		return nil, unusable("upload not completed")
	case !meta.Public:
		return nil, unusable("not public, so no composite can pin it")
	case meta.FileSize != req.Bytes:
		return nil, unusable(fmt.Sprintf("bytes is %d, the stored file is %d", req.Bytes, meta.FileSize))
	}

	var row sqlcgen.PatchResourceRepack
	err = database.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		file, err := q.ShareResourceFile(ctx, resourceID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err != nil || file.Status != 0 || file.ArtifactUUID == "" {
			return ErrResourceNotFound
		}
		if file.ArtifactUUID != req.SourceArtifactUUID {
			return ErrSourceChanged
		}
		if normalized, err := q.IsForgeZip(ctx, file.ArtifactUUID); err != nil {
			return err
		} else if normalized {
			return unusable("the resource's file is already a forge zip; use it as the layer")
		}

		row, err = q.GetRepackByArtifact(ctx, req.ArtifactUUID)
		switch {
		case err == nil && row.ResourceID == resourceID:
			return nil
		case err == nil:
			return unusable(fmt.Sprintf("already the repack of resource %d", row.ResourceID))
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		if taken, err := q.IsArtifactTaken(ctx, req.ArtifactUUID); err != nil {
			return err
		} else if taken {
			return unusable("it is a resource's file, or a repack being deleted")
		}

		row, err = q.PutRepack(ctx, sqlcgen.PutRepackParams{
			ResourceID: resourceID, ArtifactUUID: req.ArtifactUUID, SourceArtifactUUID: req.SourceArtifactUUID,
			Blake3: req.Blake3, Bytes: req.Bytes, FileCount: req.FileCount, SourceBlake3: req.SourceBlake3,
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	return &model.PatchResourceRepack{
		ResourceID: row.ResourceID, ArtifactUUID: row.ArtifactUUID, SourceArtifactUUID: row.SourceArtifactUUID,
		Blake3: row.Blake3, Bytes: row.Bytes, FileCount: row.FileCount, SourceBlake3: row.SourceBlake3,
		CreatedAt: row.CreatedAt,
	}, nil
}

// Withdraw drops the repack; 047's trigger queues its artifact for deletion.
func (s *Service) Withdraw(ctx context.Context, resourceID int) (bool, error) {
	n, err := sqlcgen.New(s.pool).DeleteRepack(ctx, resourceID)
	return n > 0, err
}
