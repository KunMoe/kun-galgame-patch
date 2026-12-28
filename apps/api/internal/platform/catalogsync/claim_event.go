package catalogsync

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"kun-galgame-patch-api/internal/infrastructure/cronstate"
	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/catalogsync/sqlcgen"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	messageRepo "kun-galgame-patch-api/internal/platform/message/repository"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"
	"kun-galgame-patch-api/pkg/catalogv2"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// Catalog and retired wiki feeds have unrelated ID spaces; reusing
	// wiki_msg_sync skips or replays events silently.
	claimSyncCronName = "catalog_claim_sync"
	ClaimSchedule     = "*/10 * * * *"
	claimSyncBatch    = 100
	claimSyncMaxPages = 50
	// Read without site= the feed answers every tenant, whose product_work_id
	// names another site's rows, which is why the request pins it and
	// applyClaimEvent refuses anything from another one.
	claimSyncSite = catalogv2.SiteKungal
)

func RunClaimEventSync(
	ctx context.Context,
	pool *pgxpool.Pool,
	catalog *catalogv2.Client,
	galgame *galgameClient.Client,
) (int, int64, error) {
	if pool == nil || catalog == nil || !catalog.Configured() {
		return 0, 0, fmt.Errorf("claim event sync: missing db or catalog client")
	}

	state := cronstate.NewWatermark(pool, claimSyncCronName)
	cursor, seeded, err := state.Load(ctx)
	if err != nil {
		return 0, 0, err
	}
	if !seeded {
		head, herr := catalog.ClaimEventHead(ctx, claimSyncSite)
		if herr != nil {
			return 0, 0, fmt.Errorf("seek claim feed head: %w", herr)
		}
		if werr := state.Save(ctx, head); werr != nil {
			return 0, 0, werr
		}
		slog.Info("catalog claim 同步已初始化游标 (不回填历史)", "head", head)
		return 0, head, nil
	}

	applied := 0
	for page := 1; page <= claimSyncMaxPages; page++ {
		feed, ferr := catalog.ClaimEvents(ctx, cursor, claimSyncBatch, claimSyncSite)
		if ferr == nil && len(feed) == 0 {
			break
		}
		for i := range feed {
			ev := &feed[i]
			next := ev.ID
			txErr := database.InTx(ctx, pool, func(tx pgx.Tx) error {
				if err := applyClaimEvent(ctx, tx, galgame, ev); err != nil {
					return err
				}
				return cronstate.NewWatermark(tx, claimSyncCronName).Save(ctx, next)
			})
			if txErr != nil {
				return applied, cursor, txErr
			}
			cursor = next
			applied++
		}
		if ferr != nil {
			return applied, cursor, fmt.Errorf("fetch claim feed: %w", ferr)
		}
		if len(feed) < claimSyncBatch {
			break
		}
	}
	return applied, cursor, nil
}

type claimEffect int

const (
	claimEffectNone claimEffect = iota
	claimEffectApproved
	claimEffectDeclined
	claimEffectBanned
	claimEffectUnbanned
	claimEffectRememberSubmitter
	claimEffectUnknownState
	claimEffectUnanchored
)

func effectOf(ev *catalogv2.ClaimEvent) claimEffect {
	effect := transitionEffect(ev)
	if effect == claimEffectNone || effect == claimEffectUnknownState {
		return effect
	}
	if ev.ProductWorkID == nil || *ev.ProductWorkID <= 0 {
		return claimEffectUnanchored
	}
	return effect
}

func transitionEffect(ev *catalogv2.ClaimEvent) claimEffect {
	switch ev.ToState {
	case catalogv2.ClaimStateLive:
		switch {
		case ev.FromState == nil:
			// A claim born directly into live is an import, not an approval.
			return claimEffectNone
		case *ev.FromState == catalogv2.ClaimStatePending:
			return claimEffectApproved
		case *ev.FromState == catalogv2.ClaimStateHidden:
			return claimEffectUnbanned
		default:
			return claimEffectNone
		}
	case catalogv2.ClaimStateDeclined:
		return claimEffectDeclined
	case catalogv2.ClaimStateHidden:
		return claimEffectBanned
	case catalogv2.ClaimStatePending:
		return claimEffectRememberSubmitter
	case catalogv2.ClaimStateDraft, catalogv2.ClaimStateNone:
		return claimEffectNone
	default:
		return claimEffectUnknownState
	}
}

func applyClaimEvent(
	ctx context.Context,
	tx pgx.Tx,
	galgame *galgameClient.Client,
	ev *catalogv2.ClaimEvent,
) error {
	effect := effectOf(ev)
	if ev.Site != claimSyncSite {
		slog.Warn("claim 事件来自其他租户, 跳过",
			"event", ev.ID, "site", ev.Site, "work", ev.WorkID, "to_state", ev.ToState)
		return nil
	}
	switch effect {
	case claimEffectUnknownState:
		slog.Warn("收到未识别的 claim 目标状态, 跳过",
			"event", ev.ID, "state", ev.ToState, "work", ev.WorkID)
		return nil
	case claimEffectUnanchored:
		slog.Warn("claim 事件没有 product_work_id (认领已不存在), 跳过通知与封禁",
			"event", ev.ID, "work", ev.WorkID, "to_state", ev.ToState)
		return nil
	case claimEffectNone:
		return nil
	}

	q := sqlcgen.New(tx)
	recorded, err := q.RecordClaimEvent(ctx, sqlcgen.RecordClaimEventParams{
		EventID: ev.ID, WorkID: ev.WorkID, ToState: ev.ToState, ActorUID: int(ev.ActorUID),
	})
	if err != nil {
		return fmt.Errorf("idempotency insert: %w", err)
	}
	if recorded == 0 {
		return nil
	}
	if effect == claimEffectRememberSubmitter {
		return nil
	}

	gid := int(ev.WorkID)
	recipient, err := q.GetSubmitter(ctx, sqlcgen.GetSubmitterParams{WorkID: ev.WorkID, ToState: catalogv2.ClaimStatePending})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("look up submitter (work=%d): %w", ev.WorkID, err)
	}
	if recipient <= 0 {
		slog.Error("claim 事件无法归属投稿人, 跳过通知与发奖",
			"event", ev.ID, "work", ev.WorkID, "gid", gid, "to_state", ev.ToState)
		return nil
	}

	if err := patchRepo.EnsureUser(ctx, tx, recipient); err != nil {
		return fmt.Errorf("ensure recipient user anchor (uid=%d): %w", recipient, err)
	}

	name := claimWorkName(ctx, galgame, gid)
	reason := ""
	if ev.Reason != nil {
		reason = *ev.Reason
	}

	switch effect {
	case claimEffectApproved:
		// The forum pays for the approval. Both sites read this same site=kungal
		// feed and an event does not say which site the submission came from, so
		// paying here too paid all 27 approvals from 2026-08-04 to 2026-09-18
		// twice. The forum sends no notice, so this one stays.
		return writeClaimNotification(ctx, tx, recipient, gid,
			fmt.Sprintf("您提交的《%s》已通过审核", name))
	case claimEffectDeclined:
		text := fmt.Sprintf("您提交的《%s》未通过审核", name)
		if reason != "" {
			text += "：" + reason
		}
		return writeClaimNotification(ctx, tx, recipient, gid, text)
	case claimEffectBanned:
		if err := patchRepo.Unpublish(ctx, tx, gid); err != nil {
			return fmt.Errorf("unpublish banned patch: %w", err)
		}
		text := fmt.Sprintf("您的作品《%s》已被封禁", name)
		if reason != "" {
			text += "：" + reason
		}
		return writeClaimNotification(ctx, tx, recipient, gid, text)
	case claimEffectUnbanned:
		return writeClaimNotification(ctx, tx, recipient, gid,
			fmt.Sprintf("您的作品《%s》已解除封禁", name))
	}
	return nil
}

func claimWorkName(ctx context.Context, galgame *galgameClient.Client, gid int) string {
	if galgame != nil {
		if briefs, err := galgame.GalgameBatch(ctx, []int{gid}, ""); err == nil {
			for i := range briefs {
				if briefs[i].ID != gid {
					continue
				}
				for _, s := range []string{
					briefs[i].NameZhCn, briefs[i].NameZhTw, briefs[i].NameJaJp, briefs[i].NameEnUs,
					briefs[i].DisplayName, briefs[i].Latin,
				} {
					if s != "" {
						return s
					}
				}
			}
		}
	}
	return fmt.Sprintf("#%d", gid)
}

func writeClaimNotification(ctx context.Context, tx pgx.Tx, recipient, gid int, text string) error {
	return messageRepo.New(tx).Create(ctx, messageRepo.Notice{
		Type: "system", Content: text, Link: fmt.Sprintf("/galgame/%d", gid), RecipientID: recipient,
	})
}
