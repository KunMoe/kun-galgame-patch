package handler

import (
	"context"
	stderrors "errors"
	"strings"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/platform/patch/model"
	"kun-galgame-patch-api/internal/platform/patch/repository"
	patchsvc "kun-galgame-patch-api/internal/platform/patch/service"
	"kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/response"
)

// The lane is 汉化 / 修正 / 存档 / 破解. decensor / r18 / mod stay human-only.
var botSubmittableTypes = []string{"manual", "ai", "machine_polishing", "machine", "fix", "save", "crack"}

// Bot is the submission lane the forge publishes through.
type Bot struct {
	service *patchsvc.PatchService
	userID  int
}

func NewBot(svc *patchsvc.PatchService, userID int) *Bot { return &Bot{service: svc, userID: userID} }

type botResourceRequest struct {
	Name         string   `json:"name" minLength:"1" maxLength:"300"`
	Size         string   `json:"size" minLength:"1" maxLength:"107"`
	ArtifactUUID string   `json:"artifact_uuid" minLength:"1" maxLength:"36"`
	Note         string   `json:"note" required:"false" maxLength:"10007"`
	Type         []string `json:"type" minItems:"1" maxItems:"10"`
	Language     []string `json:"language" minItems:"1" maxItems:"10"`
	Platform     []string `json:"platform" minItems:"1" maxItems:"10"`
}

func (b *Bot) Coverage(ctx context.Context, in *httpapi.PathID) (repository.ResourceCoverage, error) {
	coverage, err := b.service.ResourceCoverage(ctx, in.ID)
	if err != nil {
		return repository.ResourceCoverage{}, errors.ErrInternal("")
	}
	return coverage, nil
}

type botResource struct {
	ID        int `json:"id"`
	GalgameID int `json:"galgame_id"`
}

type createBotResourceInput struct {
	httpapi.PathID
	Body botResourceRequest
}

func (b *Bot) CreateResource(ctx context.Context, in *createBotResourceInput) (*botResource, error) {
	if msg := validateBotResource(in.Body.Type, in.Body.Language, in.Body.Platform); msg != "" {
		return nil, errors.ErrValidation(msg)
	}
	artifactUUID := strings.TrimSpace(in.Body.ArtifactUUID)

	// Before CreatePatchByGalgameID, not after: a rejected artifact used to
	// leave behind the page it had already minted, plus its moemoepoint award
	// and contributor row, for a submission that never landed a resource.
	if err := b.service.EnsureArtifactReady(ctx, artifactUUID); err != nil {
		if stderrors.Is(err, patchsvc.ErrArtifactNotReady) {
			return nil, errors.ErrValidation(err.Error())
		}
		return nil, response.Upstream(ctx, err, "")
	}
	if _, err := b.service.CreatePatchByGalgameID(ctx, b.userID, in.ID); err != nil {
		if stderrors.Is(err, patchsvc.ErrGalgameMissing) {
			return nil, errors.ErrGalgameNotFound("")
		}
		return nil, catalogErr(ctx, err, "无法创建补丁页")
	}

	// No adoptUnlessLive here. Adopting the catalog work needs the publisher's
	// own OAuth token (POST /v2/me/claims) and a bot key is not one, so a
	// bot-published page stays unclaimed in catalog until a person uploads to
	// it. Closing that needs a bot user token from infra, not a code fix.
	resource := &model.PatchResource{
		GalgameID:    in.ID,
		Storage:      "s3",
		Name:         in.Body.Name,
		ArtifactUUID: artifactUUID,
		Size:         in.Body.Size,
		Note:         in.Body.Note,
		Type:         model.JSONArray(in.Body.Type),
		Language:     model.JSONArray(in.Body.Language),
		Platform:     model.JSONArray(in.Body.Platform),
	}
	if err := b.service.CreateResource(ctx, resource, b.userID); err != nil {
		return nil, httpapi.Refused(err, errors.ErrValidation)
	}
	return &botResource{ID: resource.ID, GalgameID: in.ID}, nil
}

func validateBotResource(types, langs, plats []string) string {
	return validateVocab(types, langs, plats, botSubmittableTypes)
}
