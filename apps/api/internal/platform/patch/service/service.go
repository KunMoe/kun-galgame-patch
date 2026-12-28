package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand"
	"strings"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/infrastructure/markdown"
	"kun-galgame-patch-api/internal/platform/favorite"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/galgame/filter"
	messageRepo "kun-galgame-patch-api/internal/platform/message/repository"
	"kun-galgame-patch-api/internal/platform/patch/model"
	"kun-galgame-patch-api/internal/platform/patch/repository"
	settingService "kun-galgame-patch-api/internal/platform/setting/service"
	"kun-galgame-patch-api/pkg/artifactclient"
	"kun-galgame-patch-api/pkg/moemoepoint"
	"kun-galgame-patch-api/pkg/userclient"

	"github.com/jackc/pgx/v5"
)

var (
	ErrGalgameMissing       = errors.New("galgame missing for vndb_id")
	ErrArtifactUnconfigured = errors.New("artifact client is not configured")
	ErrArtifactNotReady     = errors.New("artifact is missing or not ready")
)

type AuditLogger interface {
	CreateLog(ctx context.Context, actorID int, action string, data any) error
}

type PatchService struct {
	repo      *repository.PatchRepository
	setting   *settingService.Service
	messages  *messageRepo.MessageRepository
	art       *artifactclient.Client
	galgame   *galgameClient.Client
	favorites *favorite.Service
	users     *userclient.Client
	mp        *moemoepoint.Awarder
	audit     AuditLogger
}

func New(repo *repository.PatchRepository, setting *settingService.Service, messages *messageRepo.MessageRepository, art *artifactclient.Client, galgame *galgameClient.Client, favorites *favorite.Service, users *userclient.Client, mp *moemoepoint.Awarder, audit AuditLogger) *PatchService {
	return &PatchService{repo: repo, setting: setting, messages: messages, art: art, galgame: galgame, favorites: favorites, users: users, mp: mp, audit: audit}
}

func (s *PatchService) CreatePatchByGalgameID(ctx context.Context, userID, galgameID int) (int, error) {
	briefs, err := s.galgame.GalgameBatch(ctx, []int{galgameID}, "")
	if err != nil {
		return 0, fmt.Errorf("调用 galgame 校验失败: %w", err)
	}
	var brief *galgameClient.GalgameBrief
	for i := range briefs {
		if briefs[i].ID == galgameID {
			brief = &briefs[i]
			break
		}
	}
	if brief == nil {
		return 0, ErrGalgameMissing
	}
	vndb := brief.VndbID
	if vndb == "" {
		vndb = fmt.Sprintf("wiki-%d", galgameID)
	}
	return s.createPatchRow(ctx, userID, galgameID, vndb)
}

func (s *PatchService) createPatchRow(ctx context.Context, userID, galgameID int, vndbID string) (int, error) {
	if existing, err := s.repo.GetPatch(ctx, galgameID); err == nil {
		if existing.IsStub {
			return s.adoptStub(ctx, userID, galgameID)
		}
		return existing.ID, nil
	}

	var releaseDate *time.Time
	if env, gErr := s.galgame.GetGalgame(ctx, galgameID, ""); gErr == nil && env != nil && env.Galgame.ReleaseDate != nil {
		releaseDate = filter.ParseGalgameReleaseDate(*env.Galgame.ReleaseDate)
	}

	if err := s.repo.CreatePatch(ctx, &model.Patch{
		ID: galgameID, VndbID: vndbID, UserID: userID, ReleaseDate: releaseDate,
	}); err != nil {
		return 0, fmt.Errorf("创建 patch 失败: %w", err)
	}
	go s.mp.Award(context.Background(), userID, 3, "content_approved",
		fmt.Sprintf("galgame:%d", galgameID), fmt.Sprintf("moyu:patch_create:%d", galgameID))
	return galgameID, nil
}

func (s *PatchService) adoptStub(ctx context.Context, userID, galgameID int) (int, error) {
	adopted, err := s.repo.AdoptStub(ctx, galgameID, userID)
	if err != nil {
		return 0, err
	}
	if adopted {
		go s.mp.Award(context.Background(), userID, 3, "content_approved",
			fmt.Sprintf("galgame:%d", galgameID), fmt.Sprintf("moyu:patch_create:%d", galgameID))
	}
	return galgameID, nil
}

func (s *PatchService) GetPatch(ctx context.Context, id int) (*model.Patch, error) {
	return s.repo.GetPatch(ctx, id)
}

func (s *PatchService) GetPatchesByIDs(ctx context.Context, ids []int) ([]model.Patch, error) {
	return s.repo.ListPatches(ctx, ids)
}

func (s *PatchService) ensureLocalPatch(ctx context.Context, id, actorID int) (*model.Patch, error) {
	patch, err := s.repo.GetPatch(ctx, id)
	if err == nil {
		return patch, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	briefs, bErr := s.galgame.GalgameBatch(ctx, []int{id}, "")
	if bErr != nil {
		return nil, bErr
	}
	var brief *galgameClient.GalgameBrief
	for i := range briefs {
		if briefs[i].ID == id {
			brief = &briefs[i]
			break
		}
	}
	if brief == nil {
		return nil, err
	}

	vndb := brief.VndbID
	if vndb == "" {
		vndb = fmt.Sprintf("wiki-%d", id)
	}

	if err := s.repo.CreateStub(ctx, id, vndb, actorID); err != nil {
		return nil, err
	}
	return s.repo.GetPatch(ctx, id)
}

func (s *PatchService) RegisterClaimedGalgame(ctx context.Context, userID, galgameID int, vndbID string) (int, error) {
	if galgameID <= 0 {
		return 0, fmt.Errorf("invalid galgame id")
	}
	if _, err := s.repo.GetPatch(ctx, galgameID); err == nil {
		s.TouchResourceUpdateTime(ctx, galgameID)
		return galgameID, nil
	}
	if err := s.repo.CreatePatch(ctx, &model.Patch{ID: galgameID, VndbID: vndbID, UserID: userID}); err != nil {
		return 0, fmt.Errorf("创建 patch 失败: %w", err)
	}
	go s.mp.Award(context.Background(), userID, 3, "content_approved",
		fmt.Sprintf("galgame:%d", galgameID), fmt.Sprintf("moyu:claim:%d", galgameID))
	return galgameID, nil
}

func (s *PatchService) TouchResourceUpdateTime(ctx context.Context, gid int) {
	if err := s.repo.TouchResourceUpdateTime(ctx, gid); err != nil {
		slog.Warn("touch resource_update_time failed", "patch_id", gid, "error", err)
	}
}

func (s *PatchService) UpdatePatch(ctx context.Context, id, userID int, isPrivileged bool, vndbID string) error {
	existing, err := s.repo.GetPatch(ctx, id)
	if err != nil {
		return fmt.Errorf("patch not found")
	}
	if existing.UserID != userID && !isPrivileged {
		return fmt.Errorf("no permission to modify this patch")
	}

	exists, galgameID, err := s.galgame.CheckGalgameByVndbID(ctx, vndbID)
	if err != nil {
		return fmt.Errorf("调用 galgame 校验 vndb_id 失败: %w", err)
	}
	if !exists {
		return fmt.Errorf("鲲 Galgame 论坛数据中不存在 vndb_id=%s 的游戏", vndbID)
	}
	if galgameID != existing.ID {
		return fmt.Errorf("不允许把 patch (id=%d) 重绑到不同的 galgame (id=%d)", existing.ID, galgameID)
	}

	return s.repo.SetVndbID(ctx, id, vndbID)
}

func (s *PatchService) DeletePatch(ctx context.Context, id, userID int, isAdmin bool) error {
	patch, err := s.repo.GetPatch(ctx, id)
	if err != nil {
		return fmt.Errorf("patch not found")
	}
	if patch.UserID != userID && !isAdmin {
		return fmt.Errorf("no permission to delete this patch")
	}

	uuids, uErr := s.repo.ListArtifactUUIDs(ctx, id)
	if uErr != nil {
		slog.Warn("DeletePatch: failed to enumerate artifact_uuids for cleanup", "patch_id", id, "error", uErr)
		uuids = nil
	}

	if err := s.repo.DeletePatch(ctx, id); err != nil {
		return err
	}

	if len(uuids) > 0 {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		s.SoftDeleteArtifacts(cleanupCtx, uuids)
	}
	return nil
}

func (s *PatchService) SoftDeleteArtifacts(ctx context.Context, uuids []string) {
	for _, uuid := range uuids {
		if uuid == "" {
			continue
		}
		if err := s.art.Delete(ctx, uuid); err != nil {
			slog.Warn("SoftDeleteArtifacts: 软删 artifact 失败", "artifact_uuid", uuid, "error", err)
		}
	}
}

func (s *PatchService) IncrementView(ctx context.Context, id int) error {
	return s.repo.IncrementView(ctx, id)
}

func (s *PatchService) GetRandomPatchID(ctx context.Context, contentLimit string, includeEmpty bool) (int, error) {
	if contentLimit == "" {
		ids, err := s.repo.RandomPatchIDs(ctx, 1, includeEmpty)
		if err != nil || len(ids) == 0 {
			return 0, err
		}
		return ids[0], nil
	}
	const sampleSize = 60
	ids, err := s.repo.RandomPatchIDs(ctx, sampleSize, includeEmpty)
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	briefs, bErr := s.galgame.GalgameBatch(ctx, ids, contentLimit)
	if bErr != nil {
		return 0, bErr
	}
	if len(briefs) == 0 {
		return 0, pgx.ErrNoRows
	}
	return briefs[rand.Intn(len(briefs))].ID, nil
}

func (s *PatchService) GetResourcePatchID(ctx context.Context, resourceID int) (int, error) {
	return s.repo.GetResourcePatchID(ctx, resourceID)
}

func (s *PatchService) GetResources(ctx context.Context, patchID, currentUID int) ([]model.PatchResource, error) {
	resources, err := s.repo.ListResources(ctx, patchID)
	if err != nil {
		return resources, err
	}
	model.RenderResourceNotes(resources)
	if err := s.repo.MarkAwaitingPassword(ctx, resources); err != nil {
		slog.Warn("GetResources: reading normalize failures failed", "patch_id", patchID, "error", err)
	}
	attachUsersToResources(ctx, s.users, resources)
	s.markResourceLiked(ctx, currentUID, resources)
	s.markResourceFavorited(ctx, currentUID, resources)
	return resources, nil
}

func (s *PatchService) ReorderResources(ctx context.Context, actorID, patchID int, resourceIDs []int) error {
	if err := s.repo.SetResourceOrder(ctx, patchID, resourceIDs); err != nil {
		return err
	}
	if err := s.audit.CreateLog(ctx, actorID, "reorderResources", map[string]any{
		"patch_id":     patchID,
		"resource_ids": resourceIDs,
	}); err != nil {
		slog.Warn("ReorderResources: writing the admin log failed", "patch_id", patchID, "error", err)
	}
	return nil
}

func (s *PatchService) markResourceLiked(ctx context.Context, currentUID int, rs []model.PatchResource) {
	if currentUID == 0 || len(rs) == 0 {
		return
	}
	ids := make([]int, 0, len(rs))
	for _, r := range rs {
		ids = append(ids, r.ID)
	}
	liked, err := s.repo.LikedResourceIDs(ctx, currentUID, ids)
	if err != nil {
		return
	}
	likedSet := make(map[int]bool, len(liked))
	for _, id := range liked {
		likedSet[id] = true
	}
	for i := range rs {
		rs[i].IsLiked = likedSet[rs[i].ID]
	}
}

func (s *PatchService) markResourceFavorited(ctx context.Context, currentUID int, rs []model.PatchResource) {
	if currentUID == 0 || len(rs) == 0 {
		return
	}
	ids := make([]int, 0, len(rs))
	for _, r := range rs {
		ids = append(ids, r.ID)
	}
	favorited, err := s.repo.FavoritedResourceIDs(ctx, currentUID, ids)
	if err != nil {
		return
	}
	favSet := make(map[int]bool, len(favorited))
	for _, id := range favorited {
		favSet[id] = true
	}
	for i := range rs {
		rs[i].IsFavorite = favSet[rs[i].ID]
	}
}

func attachUsersToResources(ctx context.Context, users *userclient.Client, rs []model.PatchResource) {
	if users == nil || len(rs) == 0 {
		return
	}
	uids := make([]int, 0, len(rs))
	for _, r := range rs {
		uids = append(uids, r.UserID)
	}
	briefs := userclient.BriefMapByInt(ctx, users, uids)
	for i := range rs {
		rs[i].User = model.NewPatchUser(briefs[rs[i].UserID])
	}
}

func (s *PatchService) ResourceCoverage(ctx context.Context, galgameID int) (repository.ResourceCoverage, error) {
	return s.repo.ResourceCoverage(ctx, galgameID)
}

// EnsureLocalUser writes the user row the patch/patch_resource foreign keys
// point at. Every human path gets it from OAuthCallback's provisioning, so
// nothing else needs to ask -- but a machine key never runs that callback, and
// without this its first write dies on ERROR: insert or update on table
// "patch" violates foreign key constraint "patch_user_id_fkey".
func (s *PatchService) EnsureLocalUser(ctx context.Context, userID int) error {
	if userID <= 0 {
		return fmt.Errorf("invalid user id %d", userID)
	}
	return s.repo.EnsureUser(ctx, userID)
}

// EnsureArtifactReady rejects a uuid the artifact service does not hold as
// n=ready. The human lane cannot reach this state -- the browser goes through
// /api/v1/upload/complete, which fails loudly -- but a bot hands over a uuid
// nothing else has looked at, and storing an unfinished one gives the resource
// a download that 404s forever.
func (s *PatchService) EnsureArtifactReady(ctx context.Context, uuid string) error {
	if s.art == nil || !s.art.Configured() {
		return ErrArtifactUnconfigured
	}
	art, err := s.art.Get(ctx, uuid)
	if errors.Is(err, artifactclient.ErrNotFound) {
		return fmt.Errorf("%w: %s", ErrArtifactNotReady, uuid)
	}
	if err != nil {
		return fmt.Errorf("check artifact %s: %w", uuid, err)
	}
	if art == nil || art.Status != artifactclient.StatusReady {
		return fmt.Errorf("%w: %s", ErrArtifactNotReady, uuid)
	}
	return nil
}

// ErrWorkDeleted refuses a new resource on a work catalog deleted (051): it
// would go public the day the work is restored, and notify its followers now.
var ErrWorkDeleted = errors.New("这部作品已被删除，暂时不能发布补丁资源")

func (s *PatchService) CreateResource(ctx context.Context, resource *model.PatchResource, userID int) error {
	resource.UserID = userID
	resource.Note = markdown.NormalizeContentImageURLs(resource.Note)

	page, err := s.ensureLocalPatch(ctx, resource.GalgameID, userID)
	if err != nil {
		return fmt.Errorf("patch not found")
	}
	if page.CatalogDeletedAt != nil {
		return ErrWorkDeleted
	}

	if resource.Storage == "s3" {
		if resource.ArtifactUUID == "" {
			return fmt.Errorf("缺少上传文件标识")
		}
		resource.S3Key = ""
		resource.Content = ""
	} else {
		if strings.TrimSpace(resource.Content) == "" {
			return fmt.Errorf("请填写资源链接")
		}
	}

	if err := s.repo.CreateResource(ctx, resource); err != nil {
		if database.IsUniqueViolation(err) {
			return fmt.Errorf("该上传已被其它资源占用，请重新上传一次")
		}
		return err
	}

	s.settle(ctx, "resource_count", resource.GalgameID, s.repo.AddResourceCount(ctx, resource.GalgameID, 1))
	s.settle(ctx, "facets", resource.GalgameID, s.repo.RecalculatePatchAggregates(ctx, resource.GalgameID))
	s.settle(ctx, "published", resource.GalgameID, s.repo.MarkIndexed(ctx, resource.GalgameID))
	s.TouchResourceUpdateTime(ctx, resource.GalgameID)

	go s.mp.Award(context.Background(), userID, 3, "content_approved",
		fmt.Sprintf("resource:%d", resource.ID), fmt.Sprintf("moyu:resource_publish:%d", resource.ID))

	s.settle(ctx, "contributor", resource.GalgameID, s.repo.EnsureContributor(ctx, userID, resource.GalgameID))

	go s.notifyFavoritedUsers(resource.GalgameID, userID)

	resource.NoteHTML = markdown.MustRender(resource.Note)

	if s.users != nil {
		one := []model.PatchResource{*resource}
		attachUsersToResources(ctx, s.users, one)
		resource.User = one[0].User
	}

	return nil
}

func (s *PatchService) UpdateResource(ctx context.Context, resourceID, userID int, update *model.PatchResource, reason string, actorRole int, canEditAny bool) (*model.PatchResource, error) {
	existing, err := s.repo.GetResource(ctx, resourceID)
	if err != nil {
		return nil, fmt.Errorf("resource not found")
	}
	if existing.UserID != userID && !canEditAny {
		return nil, fmt.Errorf("can only edit your own resources")
	}

	if update.Storage == "s3" {
		if update.ArtifactUUID == "" && update.S3Key == "" {
			update.ArtifactUUID = existing.ArtifactUUID
		}
		switch {
		case update.ArtifactUUID != "":
			update.S3Key = ""
			update.Content = ""
		case update.S3Key != "":
			update.Content = update.S3Key
		default:
			return nil, fmt.Errorf("缺少上传文件标识")
		}
	} else {
		if strings.TrimSpace(update.Content) == "" {
			return nil, fmt.Errorf("请填写资源链接")
		}
	}

	fileChanged := update.Storage != existing.Storage ||
		update.S3Key != existing.S3Key ||
		update.Content != existing.Content ||
		update.ArtifactUUID != existing.ArtifactUUID

	var orphanArtifactUUID string
	if existing.ArtifactUUID != "" && update.ArtifactUUID != existing.ArtifactUUID {
		orphanArtifactUUID = existing.ArtifactUUID
	}

	galgameID := existing.GalgameID
	changes := diffResourceFields(existing, update)
	edit := repository.ResourceEdit{Resource: existing}
	if fileChanged {
		edit.File = &model.PatchResourceFileHistory{
			ResourceID:      existing.ID,
			OldStorage:      existing.Storage,
			OldS3Key:        existing.S3Key,
			OldArtifactUUID: existing.ArtifactUUID,
			OldBlake3:       existing.Blake3,
			OldSize:         existing.Size,
			OldContent:      existing.Content,
			Reason:          reason,
			ActorID:         userID,
			ActorRole:       actorRole,
		}
	}
	if len(changes) > 0 {
		edit.Revision = &model.PatchResourceRevision{
			ResourceID: existing.ID,
			Action:     "updated",
			Changes:    changes,
			Reason:     reason,
			ActorID:    userID,
			ActorRole:  actorRole,
		}
	}
	if !fileChanged && update.Password != existing.Password {
		edit.RequeueArtifact = existing.ArtifactUUID
	}

	existing.Storage = update.Storage
	existing.Name = update.Name
	existing.ModelName = update.ModelName
	existing.Size = update.Size
	existing.Code = update.Code
	existing.Password = update.Password
	existing.Note = markdown.NormalizeContentImageURLs(update.Note)
	existing.S3Key = update.S3Key
	existing.ArtifactUUID = update.ArtifactUUID
	existing.Content = update.Content
	if fileChanged {
		// An artifact upload records no BLAKE3; keeping the column named the
		// replaced file's bytes, on 119 live rows by 2026-10-14.
		existing.Blake3 = ""
		existing.ArchiveComment = ""
	}
	existing.Type = update.Type
	existing.Language = update.Language
	existing.Platform = update.Platform

	existing, err = s.repo.UpdateResource(ctx, edit)
	if err != nil {
		return nil, fmt.Errorf("update resource %d: %w", resourceID, err)
	}

	if orphanArtifactUUID != "" {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := s.art.Delete(cleanupCtx, orphanArtifactUUID); err != nil {
			slog.Warn("UpdateResource: 软删旧 artifact 失败", "artifact_uuid", orphanArtifactUUID, "resource_id", resourceID, "error", err)
		}
	}

	s.settle(ctx, "facets", galgameID, s.repo.RecalculatePatchAggregates(ctx, galgameID))
	s.TouchResourceUpdateTime(ctx, galgameID)

	existing.NoteHTML = markdown.MustRender(existing.Note)
	if s.users != nil {
		one := []model.PatchResource{*existing}
		attachUsersToResources(ctx, s.users, one)
		existing.User = one[0].User
	}

	if fileChanged {
		s.notifyResourceFavoritedUsers(ctx, resourceID, userID)
	}
	return existing, nil
}

func (s *PatchService) DeleteResource(ctx context.Context, resourceID, userID int, isPrivileged bool, reason string) error {
	resource, err := s.repo.GetResource(ctx, resourceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrResourceNotFound
	}
	if err != nil {
		return fmt.Errorf("load resource %d: %w", resourceID, err)
	}
	if resource.UserID != userID && !isPrivileged {
		return fmt.Errorf("can only delete your own resources")
	}

	if err := s.repo.DeleteResource(ctx, resourceID); errors.Is(err, pgx.ErrNoRows) {
		return ErrResourceNotFound
	} else if err != nil {
		return err
	}

	if resource.ArtifactUUID != "" {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := s.art.Delete(cleanupCtx, resource.ArtifactUUID); err != nil {
			slog.Warn("DeleteResource: 软删 artifact 失败", "artifact_uuid", resource.ArtifactUUID, "resource_id", resourceID, "error", err)
		}
	}

	s.settle(ctx, "resource_count", resource.GalgameID, s.repo.AddResourceCount(ctx, resource.GalgameID, -1))
	s.settle(ctx, "facets", resource.GalgameID, s.repo.RecalculatePatchAggregates(ctx, resource.GalgameID))
	go s.mp.Award(context.Background(), resource.UserID, -3, "content_removed",
		fmt.Sprintf("resource:%d", resource.ID), fmt.Sprintf("moyu:resource_delete:%d", resource.ID))

	if resource.UserID != userID {
		subject := "一个补丁资源"
		if resource.Name != "" {
			subject = fmt.Sprintf("补丁资源「%s」", resource.Name)
		}
		content := fmt.Sprintf("您发布的%s已被版主删除。", subject)
		if reason != "" {
			content += "原因：" + reason
		} else {
			content += "如有疑问可联系管理员。"
		}
		if err := s.messages.Create(ctx, messageRepo.Notice{
			Type: "system", Content: content, RecipientID: resource.UserID,
			Link: fmt.Sprintf("/galgame/%d?tab=resource", resource.GalgameID),
		}); err != nil {
			slog.Warn("DeleteResource: 写资源删除通知失败",
				"resource_id", resourceID, "owner", resource.UserID, "error", err)
		}

		if s.audit != nil && userID != 0 {
			_ = s.audit.CreateLog(ctx, userID, "deleteResource", map[string]any{
				"resource_id": resource.ID,
				"owner_id":    resource.UserID,
				"galgame_id":  resource.GalgameID,
				"name":        resource.Name,
				"reason":      reason,
			})
		}
	}
	return nil
}

func (s *PatchService) ToggleResourceDisable(ctx context.Context, resourceID, userID int, isPrivileged bool) (int, error) {
	resource, err := s.repo.GetResource(ctx, resourceID)
	if err != nil {
		return 0, fmt.Errorf("resource not found")
	}
	if resource.UserID != userID && !isPrivileged {
		return 0, fmt.Errorf("no permission to operate on this resource")
	}
	if resource.Status == 2 {
		return 0, fmt.Errorf("resource is hidden by moderation and cannot be toggled")
	}
	if err := s.repo.ToggleResourceStatus(ctx, resourceID); err != nil {
		return 0, err
	}
	if resource.Status == 0 {
		return 1, nil
	}
	return 0, nil
}

func (s *PatchService) IncrementResourceDownload(ctx context.Context, resourceID int) error {
	resource, err := s.repo.GetResource(ctx, resourceID)
	if err != nil {
		return fmt.Errorf("resource not found")
	}
	return s.repo.IncrementResourceDownload(ctx, resourceID, resource.GalgameID)
}

func (s *PatchService) GetResourceDownloadInfo(ctx context.Context, resourceID int) (*model.PatchResource, error) {
	r, err := s.repo.GetResource(ctx, resourceID)
	if err != nil {
		return nil, fmt.Errorf("resource not found")
	}
	return r, nil
}

func (s *PatchService) ResolveDownloadURL(ctx context.Context, r *model.PatchResource) error {
	if r == nil || r.ArtifactUUID == "" {
		return nil
	}
	dl, err := s.art.Download(ctx, r.ArtifactUUID)
	if err != nil {
		return fmt.Errorf("resolve download url for resource %d: %w", r.ID, err)
	}
	r.DownloadURL = dl.Url
	return nil
}

var ErrResourceNotFound = errors.New("resource not found")

func (s *PatchService) ToggleResourceLike(ctx context.Context, resourceID, userID int) (bool, error) {
	resource, err := s.repo.GetResource(ctx, resourceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrResourceNotFound
	}
	if err != nil {
		return false, err
	}

	likeID, err := s.repo.FindResourceLike(ctx, userID, resourceID)
	if err == nil {
		removed, err := s.repo.DeleteResourceLike(ctx, likeID)
		if err != nil {
			return false, err
		}
		if removed {
			s.settleResourceLike(ctx, resource, userID, -1)
		}
		return false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}

	added, err := s.repo.CreateResourceLike(ctx, userID, resourceID)
	if err != nil {
		return false, err
	}
	if added {
		s.settleResourceLike(ctx, resource, userID, 1)
		if resource.UserID != userID {
			go s.notifyContentInteraction(userID, resource.UserID, resource.GalgameID,
				"likeResource", fmt.Sprintf("/resource/%d", resourceID))
		}
	}
	return true, nil
}

// The award is keyed on the resource and the liker. It was keyed on the like
// row's id, which is 0 when the insert loses a race: moyu:resource_like:0 was
// then every resource's key, and the ledger refused it (16004) after first use.
// Liking again after an unlike therefore awards nothing, as comment likes do.
func (s *PatchService) settleResourceLike(ctx context.Context, resource *model.PatchResource, userID, delta int) {
	if err := s.repo.AddResourceLikeCount(ctx, resource.ID, delta); err != nil {
		slog.Warn("resource like_count not updated", "resource_id", resource.ID, "error", err)
	}
	if resource.UserID == userID {
		return
	}
	event := "resource_like"
	if delta < 0 {
		event = "resource_unlike"
	}
	go s.mp.Award(context.Background(), resource.UserID, delta, "liked",
		fmt.Sprintf("resource:%d", resource.ID), fmt.Sprintf("moyu:%s:%d:%d", event, resource.ID, userID))
}

func (s *PatchService) ToggleResourceFavorite(ctx context.Context, resourceID, userID int) (bool, error) {
	resource, err := s.repo.GetResource(ctx, resourceID)
	if err != nil {
		return false, fmt.Errorf("resource not found")
	}
	favoriteID, err := s.repo.FindResourceFavorite(ctx, userID, resourceID)
	if err == nil {
		if delErr := s.repo.DeleteResourceFavorite(ctx, favoriteID); delErr != nil {
			return false, delErr
		}
		return false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	if err := s.repo.CreateResourceFavorite(ctx, userID, resourceID); err != nil {
		return false, err
	}
	if resource.UserID != userID {
		go s.notifyContentInteraction(userID, resource.UserID, resource.GalgameID,
			"favoriteResource", fmt.Sprintf("/resource/%d", resourceID))
	}
	return true, nil
}

func (s *PatchService) IsResourceFavorited(ctx context.Context, userID, resourceID int) bool {
	_, err := s.repo.FindResourceFavorite(ctx, userID, resourceID)
	return err == nil
}

// ToggleFavorite and IsFavorited used to read and write
// user_patch_favorite_relation. Favourites are catalog folder memberships
// since the cutover; see service/folders.go. The table is frozen as rollback
// material and read by nothing.

func (s *PatchService) GetContributorIDs(ctx context.Context, patchID int) ([]int, error) {
	return s.repo.GetContributorIDs(ctx, patchID)
}

func (s *PatchService) ExtractMentionUserIDs(content string) []int {
	return markdown.ExtractMentionedUserIDs(content)
}

// The audience is the catalog's, because the folders have been the only record
// of who favourited a game since the 2026-09-07 cutover. Two things about that
// answer cannot be seen from this file.
//
// It needs folder_holders:read on the application key. The scope is granted by
// an operator, never self-service, so a deployment whose key has not been
// granted it gets 403 here and nowhere else.
//
// And it names central sign-in uids, which are not this site's users: the
// folders are shared with the forum, and 5308 of the 11005 accounts holding one
// have no row in "user" here. user_message.recipient_id is a foreign key and
// an unfiltered fan-out would fail for every one of those.
func (s *PatchService) notifyFavoritedUsers(patchID, senderID int) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	if patchID <= 0 || model.IsLocalOnly(patchID) {
		return
	}
	holders, err := favorite.Holders(ctx, s.galgame, int64(patchID))
	if err != nil {
		slog.Warn("notifyFavoritedUsers: 读取 catalog 收藏者失败", "patch_id", patchID, "error", err)
		return
	}
	if len(holders) == 0 {
		return
	}

	userIDs, err := s.repo.LocalUserIDs(ctx, holders, senderID)
	if err != nil {
		slog.Warn("notifyFavoritedUsers: 收藏者与本站用户求交失败", "patch_id", patchID, "error", err)
		return
	}

	for _, userID := range userIDs {
		s.notifyOnce(ctx, senderID, userID, "patchResourceCreate",
			"您收藏的游戏发布了新补丁资源",
			fmt.Sprintf("/galgame/%d?tab=resource", patchID), true)
	}
}

func (s *PatchService) notifyResourceFavoritedUsers(ctx context.Context, resourceID, senderID int) {
	userIDs, err := s.repo.ResourceFavoriterIDs(ctx, resourceID, senderID)
	if err != nil {
		slog.Warn("notifyResourceFavoritedUsers: reading the favouriters failed", "resource_id", resourceID, "error", err)
		return
	}

	for _, userID := range userIDs {
		s.notifyOnce(ctx, senderID, userID, "patchResourceUpdate",
			"您收藏的补丁资源有更新",
			fmt.Sprintf("/resource/%d", resourceID), true)
	}
}

func (s *PatchService) notifyOnce(ctx context.Context, senderID, recipientID int, msgType, content, link string, redeliverAfterRead bool) {
	if err := s.messages.CreateOnce(ctx, messageRepo.Notice{
		Type: msgType, Content: content, Link: link, SenderID: senderID, RecipientID: recipientID,
	}, redeliverAfterRead); err != nil {
		slog.Warn("notice not written", "type", msgType, "recipient", recipientID, "link", link, "error", err)
	}
}

// settle logs a derived column that a write left behind. The write itself has
// happened, so it is not failed for this.
func (s *PatchService) settle(ctx context.Context, what string, patchID int, err error) {
	if err != nil {
		slog.WarnContext(ctx, "page not settled after a resource change", "what", what, "patch_id", patchID, "error", err)
	}
}

func (s *PatchService) resolveGalgameName(ctx context.Context, patchID int) string {
	briefs, err := s.galgame.GalgameBatch(ctx, []int{patchID}, "")
	if err != nil {
		return ""
	}
	for i := range briefs {
		if briefs[i].ID == patchID {
			return briefs[i].PreferredName()
		}
	}
	return ""
}

func (s *PatchService) notifyContentInteraction(actorID, ownerID, patchID int, msgType, link string) {
	if ownerID == 0 || ownerID == actorID {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	name := s.resolveGalgameName(ctx, patchID)
	var content string
	switch msgType {
	case "likeResource":
		content = "点赞了您发布的补丁资源"
		if name != "" {
			content = fmt.Sprintf("点赞了您在 %s 下发布的补丁资源", name)
		}
	case "favoriteResource":
		content = "收藏了您发布的补丁资源"
		if name != "" {
			content = fmt.Sprintf("收藏了您在 %s 下发布的补丁资源", name)
		}
	case "favorite":
		content = "收藏了您发布的补丁"
		if name != "" {
			content = name
		}
	default:
		return
	}
	s.notifyOnce(ctx, actorID, ownerID, msgType, content, link, false)
}

func (s *PatchService) IsCreatorOnlyEnabled(ctx context.Context) bool {
	return s.setting.GetBool(ctx, settingService.KeyCreatorOnly)
}

func diffResourceFields(before, after *model.PatchResource) model.ResourceChangeList {
	var ch model.ResourceChangeList
	addStr := func(field, label, b, a string) {
		if b != a {
			ch = append(ch, model.ResourceFieldChange{Field: field, Label: label, Before: b, After: a})
		}
	}
	addArr := func(field, label string, b, a model.JSONArray) {
		bs, as := strings.Join(b, "、"), strings.Join(a, "、")
		if bs != as {
			ch = append(ch, model.ResourceFieldChange{Field: field, Label: label, Before: bs, After: as})
		}
	}
	addStr("name", "资源名称", before.Name, after.Name)
	addStr("size", "文件大小", before.Size, after.Size)
	addStr("model_name", "AI 模型", before.ModelName, after.ModelName)
	addStr("storage", "存储方式", before.Storage, after.Storage)
	addStr("note", "备注", before.Note, after.Note)
	addArr("language", "语言", before.Language, after.Language)
	addArr("platform", "平台", before.Platform, after.Platform)
	addArr("type", "类型", before.Type, after.Type)
	if before.Code != after.Code ||
		before.Password != after.Password ||
		before.Content != after.Content ||
		before.S3Key != after.S3Key {
		ch = append(ch, model.ResourceFieldChange{
			Field:  "download",
			Label:  "下载文件 / 链接 / 提取码 / 密码",
			Before: "",
			After:  "已更新",
		})
	}
	return ch
}

func (s *PatchService) ResourceIsPublic(ctx context.Context, resourceID int) (bool, error) {
	return s.repo.ResourceIsPublic(ctx, resourceID)
}

func (s *PatchService) GetResourceRevisions(ctx context.Context, resourceID, page, limit int) ([]model.PatchResourceRevision, int64, error) {
	return s.repo.ListRevisions(ctx, resourceID, (page-1)*limit, limit)
}
