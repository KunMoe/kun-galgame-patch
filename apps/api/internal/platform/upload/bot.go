package upload

import (
	"context"

	"kun-galgame-patch-api/internal/infrastructure/httpapi"
)

// Bot is the upload lane the submission key opens. A bot key cannot open
// /api/v1/upload, which is session-gated, so without this the submit lane asks
// for an artifact_uuid the caller has no way to mint -- the only alternative
// being to hand moyu's artifact client secret to the forge, which would let it
// write under this site's key unsupervised.
type Bot struct {
	svc    *Service
	userID int
}

func NewBot(svc *Service, userID int) *Bot { return &Bot{svc: svc, userID: userID} }

func (b *Bot) Register(r httpapi.Router) {
	httpapi.Post(r, "/bot/upload/init", "Start an upload as the bot", b.Init)
	httpapi.Post(r, "/bot/upload/complete", "Finish an upload as the bot", b.Complete)
	httpapi.Post(r, "/bot/upload/resume", "Resume an upload as the bot", b.Resume)
}

func (b *Bot) Init(ctx context.Context, in *initInput) (*InitResponse, error) {
	resp, err := b.svc.Init(ctx, b.userID, botUploadTier, in.Body)
	if err != nil {
		return nil, uploadError(ctx, err)
	}
	return resp, nil
}

func (b *Bot) Complete(ctx context.Context, in *completeInput) (*CompleteResponse, error) {
	resp, err := b.svc.Complete(ctx, b.userID, botUploadTier, in.Body)
	if err != nil {
		return nil, uploadError(ctx, err)
	}
	return resp, nil
}

func (b *Bot) Resume(ctx context.Context, in *resumeInput) (*ResumeResponse, error) {
	resp, err := b.svc.Resume(ctx, b.userID, in.Body)
	if err != nil {
		return nil, uploadError(ctx, err)
	}
	return resp, nil
}
