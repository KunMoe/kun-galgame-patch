package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"

	"kun-galgame-patch-api/internal/infrastructure/database"
	galgameClient "kun-galgame-patch-api/internal/platform/galgame/client"
	"kun-galgame-patch-api/internal/platform/galgame/filter"
	"kun-galgame-patch-api/pkg/config"
	"kun-galgame-patch-api/pkg/logger"

	"github.com/joho/godotenv"
)

func main() {
	_ = godotenv.Load()

	dryRun := flag.Bool("dry-run", false, "只打印计划，不写库")
	onlyNull := flag.Bool("only-null", true, "只补 release_date IS NULL 的行（false = 全量刷新，覆盖已有值）")
	concurrency := flag.Int("concurrency", 8, "并发 GetGalgame 请求数")
	flag.Parse()

	cfg := config.Load()
	logger.Init(cfg.Server.Mode)

	ctx := context.Background()
	db, err := database.Open(ctx, cfg.Database)
	if err != nil {
		slog.Error("连接数据库失败", "error", err)
		os.Exit(1)
	}
	defer db.Close()
	galgame := galgameClient.NewWithKey(cfg.NextMoeAPI.BaseURL, cfg.NextMoeAPI.APIKey)
	ids, err := database.Column[int](ctx, db,
		`SELECT id FROM patch WHERE NOT $1::bool OR release_date IS NULL ORDER BY id`, *onlyNull)
	if err != nil {
		slog.Error("拉取 patch id 失败", "error", err)
		os.Exit(1)
	}
	slog.Info("backfill release_date 开始",
		"candidates", len(ids), "dry_run", *dryRun, "only_null", *onlyNull, "concurrency", *concurrency)

	var scanned, updated, noDate, failed atomic.Int64
	sem := make(chan struct{}, *concurrency)
	var wg sync.WaitGroup

	for _, id := range ids {
		wg.Add(1)
		sem <- struct{}{}
		go func(id int) {
			defer wg.Done()
			defer func() { <-sem }()

			n := scanned.Add(1)
			if n%500 == 0 {
				slog.Info("进度", "scanned", n, "updated", updated.Load(), "no_date", noDate.Load(), "failed", failed.Load())
			}

			env, err := galgame.GetGalgame(ctx, id, "")
			if err != nil || env == nil {
				failed.Add(1)
				return
			}
			if env.Galgame.ReleaseDate == nil {
				noDate.Add(1)
				return
			}
			d := filter.ParseGalgameReleaseDate(*env.Galgame.ReleaseDate)
			if d == nil {
				noDate.Add(1)
				return
			}
			if *dryRun {
				updated.Add(1)
				return
			}
			if _, err := db.Exec(ctx, `UPDATE patch SET release_date = $1, updated = now() WHERE id = $2`, d, id); err != nil {
				slog.Warn("更新 release_date 失败", "id", id, "error", err)
				failed.Add(1)
				return
			}
			updated.Add(1)
		}(id)
	}
	wg.Wait()

	slog.Info("backfill release_date 完成",
		"scanned", scanned.Load(), "updated", updated.Load(),
		"no_date", noDate.Load(), "failed", failed.Load())
}
