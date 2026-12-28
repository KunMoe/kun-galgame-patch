package repack

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"kun-galgame-patch-api/internal/platform/repack/sqlcgen"
	"kun-galgame-patch-api/pkg/artifactclient"
)

const (
	purgeBatch      = 50
	purgeBackoffCap = time.Hour
)

func (s *Service) Configured() bool { return s.art != nil && s.art.Configured() }

// Purge deletes the artifacts 047's triggers queued. infra deletes every letmoe
// composite pinning an artifact when moyu deletes it, so a row left here is a
// merged download still serving a patch moyu no longer has.
func (s *Service) Purge(ctx context.Context) (int, error) {
	q := sqlcgen.New(s.pool)
	if err := q.DropRevivedPurges(ctx); err != nil {
		return 0, err
	}
	due, err := q.ListDuePurges(ctx, purgeBatch)
	if err != nil {
		return 0, err
	}
	purged := 0
	var failed error
	for _, row := range due {
		err := s.art.Delete(ctx, row.ArtifactUUID)
		if err == nil || errors.Is(err, artifactclient.ErrNotFound) {
			if dbErr := q.DeletePurge(ctx, row.ArtifactUUID); dbErr != nil {
				return purged, dbErr
			}
			purged++
			continue
		}
		if ctx.Err() != nil {
			return purged, ctx.Err()
		}
		failed = err
		wait := min(time.Minute<<min(row.Attempts, 10), purgeBackoffCap)
		slog.Warn("repack artifact delete failed; will retry",
			"artifact_uuid", row.ArtifactUUID, "resource_id", row.ResourceID,
			"attempts", row.Attempts+1, "retry_in", wait, "error", err)
		if dbErr := q.RetryPurge(ctx, sqlcgen.RetryPurgeParams{
			ArtifactUUID: row.ArtifactUUID, LastError: err.Error(), WaitSeconds: wait.Seconds(),
		}); dbErr != nil {
			return purged, dbErr
		}
	}
	return purged, failed
}
