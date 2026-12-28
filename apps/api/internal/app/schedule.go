package app

import (
	"context"
	"log/slog"
	"time"

	"kun-galgame-patch-api/internal/platform/account"
	"kun-galgame-patch-api/internal/platform/archive"
	authRepo "kun-galgame-patch-api/internal/platform/auth/repository"
	"kun-galgame-patch-api/internal/platform/catalogsync"
	"kun-galgame-patch-api/internal/platform/community/inbox"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/history"
	"kun-galgame-patch-api/internal/platform/imageref"
	"kun-galgame-patch-api/internal/platform/rating"
	"kun-galgame-patch-api/internal/platform/repack"
	"kun-galgame-patch-api/pkg/imageclient"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/robfig/cron/v3"
)

// jobs is everything the schedule runs.
type jobs struct {
	pool          *pgxpool.Pool
	accounts      *authRepo.AuthRepository
	galgame       *galgameClient.Client
	images        *imageclient.Client
	comments      imageref.CommentImages
	notifications *inbox.Inbox
	ratings       *rating.Mirror
	repacks       *repack.Service
	listings      *archive.Sweeper
	history       *history.Sync
	deletions     *account.DeletionSync
}

// start registers the jobs and answers how to stop them. A job still running
// when its next turn comes is skipped, never doubled.
func (j jobs) start() func() {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.Local
	}
	c := cron.New(cron.WithLocation(loc), cron.WithChain(cron.SkipIfStillRunning(cron.DiscardLogger)))
	add := func(name, spec string, timeout time.Duration, run func(context.Context) error) {
		if _, err := c.AddFunc(spec, func() {
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			if err := run(ctx); err != nil {
				slog.Error("定时任务失败", "job", name, "error", err)
			}
		}); err != nil {
			slog.Error("定时任务注册失败", "job", name, "error", err)
		}
	}
	// counted logs only a run that did something: most ticks find nothing.
	counted := func(name string, run func(context.Context) (int, error)) func(context.Context) error {
		return func(ctx context.Context) error {
			n, err := run(ctx)
			if n > 0 {
				slog.Info("定时任务完成", "job", name, "applied", n)
			}
			return err
		}
	}

	add("daily-reset", "0 0 * * *", time.Minute, func(ctx context.Context) error {
		n, err := j.accounts.ResetDaily(ctx)
		if err == nil {
			slog.Info("每日重置完成", "affected", n)
		}
		return err
	})

	if catalog := j.galgame.V2(); catalog != nil && catalog.Configured() {
		add("catalog-claims", catalogsync.ClaimSchedule, 2*time.Minute, func(ctx context.Context) error {
			applied, cursor, err := catalogsync.RunClaimEventSync(ctx, j.pool, catalog, j.galgame)
			if applied > 0 {
				slog.Info("catalog claim 同步完成", "applied", applied, "cursor", cursor)
			}
			return err
		})
		add("catalog-mirror", catalogsync.MirrorSchedule, 10*time.Minute, func(ctx context.Context) error {
			updated, caughtUp, err := catalogsync.RunCatalogMirrorSync(ctx, j.pool, catalog, j.galgame)
			if err == nil && (updated > 0 || !caughtUp) {
				slog.Info("catalog 展示轴同步完成", "updated", updated, "caught_up", caughtUp)
			}
			return err
		})
		add("catalog-merges", catalogsync.MergeSchedule, 10*time.Minute, func(ctx context.Context) error {
			report, caughtUp, err := catalogsync.RunCatalogMergeSync(ctx, j.pool, catalog, true)
			if err == nil && (report.Applied() > 0 || !caughtUp) {
				slog.Info("catalog 合并同步完成",
					"folded", report.Folded, "renumbered", report.Renumbered,
					"ledger", report.Ledger, "revoked", report.Revoked, "caught_up", caughtUp)
			}
			return err
		})
	}

	if j.images.Configured() {
		add("image-refping", "0 4 * * *", 30*time.Minute, func(ctx context.Context) error {
			updated, notFound, err := imageref.Ping(ctx, j.pool, j.images, j.comments)
			if err == nil {
				slog.Info("image ref-ping 完成", "updated", updated, "not_found", notFound)
			}
			return err
		})
	} else {
		slog.Warn("image ref-ping 未注册: image service 客户端未配置, 正文与评论里的图片不再续期, 过期后会被回收")
	}

	if j.notifications.Configured() {
		add("community-inbox", "@every 20s", time.Minute, counted("community-inbox", j.notifications.Sync))
	}
	if j.ratings.Configured() {
		add("rating-mirror", "@every 2m", 10*time.Minute, counted("rating-mirror", j.ratings.Sync))
	}
	if j.repacks.Configured() {
		add("repack-purge", "@every 1m", 5*time.Minute, counted("repack-purge", j.repacks.Purge))
	}
	if j.listings.Configured() {
		add("archive-listing", "@every 1m", 10*time.Minute, func(ctx context.Context) error {
			sum, err := j.listings.Run(ctx)
			if sum != (archive.Summary{}) {
				slog.Info("压缩包目录读取完成", "ready", sum.Ready, "unsupported", sum.Unsupported, "failed", sum.Failed, "deleted", sum.Deleted)
			}
			return err
		})
	}
	if j.history.Configured() {
		add("history-switches", "@every 1m", 5*time.Minute, counted("history-switches", j.history.Sync))
	}
	add("deleted-accounts", "@every 1h", 10*time.Minute, counted("deleted-accounts", j.deletions.Sync))

	c.Start()
	slog.Info("定时任务已启动")
	return func() {
		<-c.Stop().Done()
		slog.Info("定时任务已停止")
	}
}
