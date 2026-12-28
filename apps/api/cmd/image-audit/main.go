package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/imageref"
	"kun-galgame-patch-api/pkg/config"
	"kun-galgame-patch-api/pkg/logger"

	"github.com/joho/godotenv"
)

var legacyHosts = []string{"image.moyu.moe", "image.kungal.com"}

func main() {
	_ = godotenv.Load()

	failOnFindings := flag.Bool("fail", true, "exit non-zero if any issue is found (set false for report-only)")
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

	covered := map[string]bool{}
	for _, c := range imageref.ContentTokenColumns {
		covered[c.Table+"."+c.Col] = true
	}

	type col struct{ TableName, ColumnName string }
	cols, err := database.Rows[col](ctx, db, `
		SELECT table_name::text, column_name::text FROM information_schema.columns
		WHERE table_schema = 'public'
		  AND data_type IN ('text','character varying','character','json','jsonb')
		ORDER BY table_name, column_name`)
	if err != nil {
		slog.Error("枚举列失败", "error", err)
		os.Exit(2)
	}

	count := func(table, column, operator, pattern string) int64 {
		n, err := database.Value[int64](ctx, db,
			fmt.Sprintf(`SELECT count(*) FROM %q WHERE %q::text %s $1`, table, column, operator), pattern)
		if err != nil {
			slog.Error("扫描列失败", "column", table+"."+column, "error", err)
			os.Exit(2)
		}
		return n
	}

	var legacyHits, gapHits int
	for _, c := range cols {
		key := c.TableName + "." + c.ColumnName

		for _, host := range legacyHosts {
			if n := count(c.TableName, c.ColumnName, "LIKE", "%"+host+"%"); n > 0 {
				slog.Error("legacy CDN URL 仍存在(迁移未完成)", "column", key, "host", host, "rows", n)
				legacyHits++
			}
		}

		if n := count(c.TableName, c.ColumnName, "~", `/image/[0-9a-f]{64}`); n > 0 && !covered[key] {
			slog.Error("内容图 token 所在列未被 ref-ping 覆盖(将被 GC)", "column", key, "rows", n,
				"fix", "把该列加入 imageref.ContentTokenColumns")
			gapHits++
		}
	}

	present := map[string]bool{}
	for _, c := range cols {
		present[c.TableName+"."+c.ColumnName] = true
	}
	for k := range covered {
		if !present[k] {
			slog.Warn("imageref.ContentTokenColumns 列不存在(打错表/列名?)", "column", k)
		}
	}

	if legacyHits+gapHits > 0 {
		slog.Error("image-audit 不通过", "legacy_url_columns", legacyHits, "uncovered_token_columns", gapHits)
		if *failOnFindings {
			os.Exit(1)
		}
		return
	}
	slog.Info("image-audit 通过", "scanned_columns", len(cols),
		"legacy_url_columns", 0, "uncovered_token_columns", 0)
}
