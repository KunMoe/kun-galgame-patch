// Package normalize swaps every hosted resource's file for the passwordless
// zip letmoe's forge builds from it (owner's ruling, 2026-10-15). The jobs and
// the two trigger changes the swap depends on are migration 050's.
package normalize

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/normalize/sqlcgen"
	"kun-galgame-patch-api/internal/platform/patch/model"
	"kun-galgame-patch-api/pkg/artifactclient"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	leaseTTL    = 6 * time.Hour
	maxAttempts = 5
	MaxClaim    = 20
	// The original is the author's only copy, and a filename-decoding mistake
	// in a forge zip can surface weeks later: 1,243 of 4,178 forge packages
	// shipped 2026-09-29 were unreadable on some locales.
	keepOriginal = 30 * 24 * time.Hour
	// moyu's artifact quota is 3,000 Inits a UTC day, readers' uploads
	// included, and every claim becomes one Init.
	dailyClaimCap   = 2400
	maxCommentBytes = 16384
	MaxCommentList  = 50
)

var (
	ErrResourceNotFound = errors.New("resource not found, or not a file hosted on moyu")
	ErrSourceChanged    = errors.New("the resource's file is no longer source_artifact_uuid; moyu deletes the upload")
	ErrAlreadyDone      = errors.New("source_artifact_uuid is already normalized")
	ErrNoJob            = errors.New("no open job for source_artifact_uuid on this resource")
	ErrArtifactUnusable = errors.New("artifact cannot become the resource's file")
	ErrBadComment       = errors.New("archive_comment must be valid UTF-8 without NUL, at most 16384 bytes")
)

type uploadOwners interface {
	RequireOwner(ctx context.Context, uuid string, userID int) error
}

type Service struct {
	pool   *pgxpool.Pool
	q      *sqlcgen.Queries
	art    *artifactclient.Client
	owners uploadOwners
}

func New(pool *pgxpool.Pool, art *artifactclient.Client, owners uploadOwners) *Service {
	return &Service{pool: pool, q: sqlcgen.New(pool), art: art, owners: owners}
}

func unusable(reason string) error { return fmt.Errorf("%w: %s", ErrArtifactUnusable, reason) }

type Repack struct {
	ArtifactUUID string `json:"artifact_uuid"`
	Blake3       string `json:"blake3"`
	Bytes        int64  `json:"bytes"`
	FileCount    int    `json:"file_count"`
}

type Job struct {
	ResourceID         int       `json:"resource_id"`
	GalgameID          int       `json:"galgame_id"`
	ArtifactUUID       string    `json:"artifact_uuid"`
	DownloadURL        string    `json:"download_url"`
	Filename           string    `json:"filename"`
	Password           string    `json:"password"`
	PasswordCandidates []string  `json:"password_candidates"`
	Note               string    `json:"note"`
	Bytes              int64     `json:"bytes"`
	Repack             *Repack   `json:"repack"`
	LeaseExpiresAt     time.Time `json:"lease_expires_at"`
}

type claimedRow = sqlcgen.LeaseFilesRow

// Claim leases up to limit pending files, promotions of a resource's repack
// first. ids, when given, narrows the claim to those resources.
func (s *Service) Claim(ctx context.Context, limit int, ids []int) ([]Job, error) {
	var rows []claimedRow
	err := database.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockClaims(ctx); err != nil {
			return err
		}
		if err := q.AbandonExpired(ctx, sqlcgen.AbandonExpiredParams{
			Message: fmt.Sprintf("the lease ran out %d times", maxAttempts), MaxAttempts: maxAttempts,
		}); err != nil {
			return err
		}
		lease := func(promotions bool, n int) ([]claimedRow, error) {
			return q.LeaseFiles(ctx, sqlcgen.LeaseFilesParams{
				Promotions: promotions, ResourceIds: ids, PageLimit: n,
				LeaseSeconds: leaseTTL.Seconds(),
			})
		}
		promotions, err := lease(true, limit)
		if err != nil {
			return err
		}
		rows = promotions
		today, err := q.CountClaimedToday(ctx)
		if err != nil {
			return err
		}
		fresh := min(limit-len(rows), dailyClaimCap-int(today))
		if fresh <= 0 {
			return nil
		}
		uploads, err := lease(false, fresh)
		rows = append(rows, uploads...)
		return err
	})
	if err != nil {
		return nil, err
	}

	candidates, err := s.passwordCandidates(ctx, rows)
	if err != nil {
		s.release(rows)
		return nil, err
	}
	jobs := make([]Job, 0, len(rows))
	for i, row := range rows {
		job, err := s.describe(ctx, row, candidates[row.ResourceID])
		if errors.Is(err, artifactclient.ErrNotFound) {
			if err := s.markFailed(ctx, row.ResourceID, row.ArtifactUUID, "source_missing",
				"the artifact service does not hold this file"); err != nil {
				slog.Warn("normalize: recording a missing source failed", "resource_id", row.ResourceID, "error", err)
			}
			continue
		}
		if err != nil {
			s.release(rows[i:])
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, nil
}

// passwordCandidates offers the passwords of a resource's earlier files: 108
// files failed wrong_password by 2026-10-23 with an empty password field, and
// on resource 2011 the author's replacement was encrypted with the previous
// file's password, which the swap had cleared.
func (s *Service) passwordCandidates(ctx context.Context, rows []claimedRow) (map[int][]string, error) {
	ids := make([]int, len(rows))
	for i, r := range rows {
		ids[i] = r.ResourceID
	}
	found, err := s.q.ListSourcePasswords(ctx, ids)
	if err != nil {
		return nil, err
	}
	own := make(map[int]string, len(rows))
	for _, r := range rows {
		own[r.ResourceID] = r.Password
	}
	out := make(map[int][]string, len(rows))
	for _, f := range found {
		if f.SourcePassword == own[f.ResourceID] || slices.Contains(out[f.ResourceID], f.SourcePassword) {
			continue
		}
		out[f.ResourceID] = append(out[f.ResourceID], f.SourcePassword)
	}
	return out, nil
}

func (s *Service) describe(ctx context.Context, row claimedRow, candidates []string) (Job, error) {
	meta, err := s.art.Get(ctx, row.ArtifactUUID)
	if err != nil {
		return Job{}, err
	}
	dl, err := s.art.Download(ctx, row.ArtifactUUID)
	if err != nil {
		return Job{}, err
	}
	job := Job{
		ResourceID:         row.ResourceID,
		GalgameID:          row.GalgameID,
		ArtifactUUID:       row.ArtifactUUID,
		DownloadURL:        dl.Url,
		Filename:           meta.Name,
		Password:           row.Password,
		PasswordCandidates: candidates,
		Note:               row.Note,
		Bytes:              meta.FileSize,
		LeaseExpiresAt:     *row.LeaseUntil,
	}
	if job.PasswordCandidates == nil {
		job.PasswordCandidates = []string{}
	}
	if row.RepackUUID != nil {
		job.Repack = &Repack{
			ArtifactUUID: *row.RepackUUID,
			Blake3:       *row.RepackBlake3,
			Bytes:        *row.RepackBytes,
			FileCount:    *row.RepackFileCount,
		}
	}
	return job, nil
}

// release hands back leases the forge never received, so an artifact service
// outage does not hold them for leaseTTL or count against the day.
func (s *Service) release(rows []claimedRow) {
	uuids := make([]string, len(rows))
	for i, r := range rows {
		uuids[i] = r.ArtifactUUID
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.q.ReleaseLeases(ctx, uuids); err != nil {
		slog.Warn("normalize: releasing unsent leases failed", "count", len(uuids), "error", err)
	}
}

type CompleteRequest struct {
	ArtifactUUID       string `json:"artifact_uuid" minLength:"1" format:"uuid"`
	SourceArtifactUUID string `json:"source_artifact_uuid" minLength:"1" format:"uuid"`
	Filename           string `json:"filename" minLength:"1" maxLength:"255"`
	Bytes              int64  `json:"bytes" minimum:"1"`
	Blake3             string `json:"blake3" pattern:"^[0-9a-f]{64}$"`
	FileCount          int    `json:"file_count" minimum:"1"`
	HasArchives        bool   `json:"has_archives" required:"false"`
	Password           string `json:"password" required:"false" maxLength:"1007"`
	// Absent means the forge did not read the source; "" means it read no
	// comment. A forge predating 055 sends neither, and reading that as ""
	// would hide its files from the comment backfill.
	ArchiveComment *string `json:"archive_comment" required:"false"`
}

func CheckComment(c string) error {
	if len(c) > maxCommentBytes || !utf8.ValidString(c) || strings.ContainsRune(c, 0) {
		return ErrBadComment
	}
	return nil
}

// displaySize matches what the publish form writes after an upload.
func displaySize(bytes int64) string {
	return fmt.Sprintf("%.3f MB", float64(bytes)/(1024*1024))
}

func (s *Service) Complete(ctx context.Context, resourceID, botUserID int, req CompleteRequest) (*model.PatchResourceNormalize, error) {
	if req.ArtifactUUID == req.SourceArtifactUUID {
		return nil, unusable("it is the source file itself")
	}
	if !strings.HasSuffix(strings.ToLower(req.Filename), ".zip") || strings.ContainsAny(req.Filename, `/\`) {
		return nil, unusable(fmt.Sprintf("filename %q is not a bare name ending in .zip", req.Filename))
	}

	prior, err := s.q.GetDoneJob(ctx, req.SourceArtifactUUID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if err == nil {
		if prior.ResourceID != resourceID || prior.ArtifactUUID != req.ArtifactUUID {
			return nil, ErrAlreadyDone
		}
		meta, err := s.art.Get(ctx, req.ArtifactUUID)
		if err != nil {
			return nil, err
		}
		if err := s.rename(ctx, meta, req.Filename); err != nil {
			return nil, err
		}
		return jobModel(prior), nil
	}

	promoting, err := s.q.IsOwnRepack(ctx, sqlcgen.IsOwnRepackParams{ResourceID: resourceID, ArtifactUUID: req.ArtifactUUID})
	if err != nil {
		return nil, err
	}
	if !promoting {
		if err := s.owners.RequireOwner(ctx, req.ArtifactUUID, botUserID); err != nil {
			return nil, err
		}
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
		return nil, unusable("not public, so readers could not download it")
	case meta.FileSize != req.Bytes:
		return nil, unusable(fmt.Sprintf("bytes is %d, the stored file is %d", req.Bytes, meta.FileSize))
	case !strings.HasSuffix(strings.ToLower(meta.Name), ".zip"):
		return nil, unusable(fmt.Sprintf("its name %q does not end in .zip", meta.Name))
	}

	var out sqlcgen.PatchResourceNormalize
	err = database.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		file, err := q.LockResourceFile(ctx, resourceID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err != nil || file.Storage != "s3" {
			return ErrResourceNotFound
		}
		if file.ArtifactUUID != req.SourceArtifactUUID {
			return ErrSourceChanged
		}
		taken, err := q.IsProductTaken(ctx, sqlcgen.IsProductTakenParams{ArtifactUUID: req.ArtifactUUID, ResourceID: resourceID})
		if err != nil {
			return err
		}
		if taken {
			return unusable("it is a resource's file, another resource's repack, or being deleted")
		}

		opened := req.Password
		if opened == "" {
			opened = file.Password
		}
		// The job is written first: 050's change-feed trigger reads it to log
		// the swap below as `normalized`.
		out, err = q.FinishJob(ctx, sqlcgen.FinishJobParams{
			SourceArtifactUUID: req.SourceArtifactUUID, ResourceID: resourceID, ArtifactUUID: req.ArtifactUUID,
			Blake3: req.Blake3, Bytes: req.Bytes, FileCount: req.FileCount, HasArchives: req.HasArchives,
			SourcePassword: opened, SourceSize: file.Size, SourceComment: req.ArchiveComment,
		})
		if err != nil {
			return err
		}

		swap := sqlcgen.SwapResourceFileParams{
			ID: resourceID, ArtifactUUID: req.ArtifactUUID, Size: displaySize(req.Bytes), Blake3: req.Blake3,
		}
		// Archives nested in the zip keep their own password; the zip has none.
		if req.HasArchives {
			swap.Password = opened
		}
		if req.ArchiveComment != nil {
			swap.ArchiveComment = *req.ArchiveComment
		}
		if err := q.SwapResourceFile(ctx, swap); err != nil {
			return err
		}
		return q.QueueOriginalPurge(ctx, sqlcgen.QueueOriginalPurgeParams{
			ArtifactUUID: req.SourceArtifactUUID, ResourceID: resourceID, KeepSeconds: keepOriginal.Seconds(),
		})
	})
	if errors.Is(err, ErrSourceChanged) || errors.Is(err, ErrResourceNotFound) {
		s.discard(ctx, resourceID, req.ArtifactUUID)
	}
	if err != nil {
		return nil, err
	}
	if err := s.rename(ctx, meta, req.Filename); err != nil {
		return nil, err
	}
	return jobModel(out), nil
}

func jobModel(j sqlcgen.PatchResourceNormalize) *model.PatchResourceNormalize {
	return &model.PatchResourceNormalize{
		SourceArtifactUUID: j.SourceArtifactUUID, ResourceID: j.ResourceID, State: j.State, Attempts: j.Attempts,
		LeaseUntil: j.LeaseUntil, ClaimedAt: j.ClaimedAt, ArtifactUUID: j.ArtifactUUID, Blake3: j.Blake3,
		Bytes: j.Bytes, FileCount: j.FileCount, HasArchives: j.HasArchives, SourcePassword: j.SourcePassword,
		SourceSize: j.SourceSize, SourceComment: j.SourceComment, Code: j.Code, Message: j.Message,
		CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt,
	}
}

// rename runs after the swap, so it can only touch a file the swap verified as
// this resource's product. A failure leaves the swap in place; the forge
// replays complete, which lands here again.
func (s *Service) rename(ctx context.Context, meta *artifactclient.ArtifactResponse, name string) error {
	if meta.Name == name {
		return nil
	}
	if _, err := s.art.Rename(ctx, meta.Uuid, name); err != nil {
		return fmt.Errorf("rename %s to %q after the swap: %w", meta.Uuid, name, err)
	}
	return nil
}

// discard queues a product whose resource was deleted or whose source was
// replaced while the forge built it. Nothing else holds it, and the forge has
// no lane to delete its own uploads.
func (s *Service) discard(ctx context.Context, resourceID int, uuid string) {
	if err := s.q.QueueStaleProduct(context.WithoutCancel(ctx), sqlcgen.QueueStaleProductParams{
		ArtifactUUID: uuid, ResourceID: resourceID,
	}); err != nil {
		slog.Warn("normalize: queueing a stale product for deletion failed",
			"resource_id", resourceID, "artifact_uuid", uuid, "error", err)
	}
}

type FailRequest struct {
	SourceArtifactUUID string `json:"source_artifact_uuid" minLength:"1" format:"uuid"`
	Code               string `json:"code" minLength:"1" maxLength:"64"`
	Message            string `json:"message" required:"false" maxLength:"2000"`
}

// Fail is terminal for the file: it is offered again only once the author
// replaces it or an operator deletes the job.
func (s *Service) Fail(ctx context.Context, resourceID int, req FailRequest) error {
	return s.markFailed(ctx, resourceID, req.SourceArtifactUUID, req.Code, req.Message)
}

func (s *Service) markFailed(ctx context.Context, resourceID int, source, code, message string) error {
	prior, err := s.q.FailJob(ctx, sqlcgen.FailJobParams{
		SourceArtifactUUID: source, ResourceID: resourceID, Code: code, Message: message,
	})
	if err == nil {
		if code == "wrong_password" && prior == "claimed" {
			s.notifyWrongPassword(ctx, resourceID, source)
		}
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	done, err := s.q.IsJobDone(ctx, sqlcgen.IsJobDoneParams{SourceArtifactUUID: source, ResourceID: resourceID})
	if err != nil {
		return err
	}
	if done {
		return ErrAlreadyDone
	}
	return ErrNoJob
}

// notifyWrongPassword tells the author once per file: a failure is terminal,
// and only a claimed job turns into one.
func (s *Service) notifyWrongPassword(ctx context.Context, resourceID int, source string) {
	err := s.q.NotifyWrongPassword(context.WithoutCancel(ctx), sqlcgen.NotifyWrongPasswordParams{
		ID: resourceID, ArtifactUUID: source,
	})
	if err != nil {
		slog.Warn("normalize: notifying the author of a wrong password failed", "resource_id", resourceID, "error", err)
	}
}
