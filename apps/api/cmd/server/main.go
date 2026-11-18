package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"kun-galgame-patch-api/internal/app"
	"kun-galgame-patch-api/pkg/config"
	"kun-galgame-patch-api/pkg/health"
	"kun-galgame-patch-api/pkg/logger"

	"github.com/joho/godotenv"
)

func main() {
	_ = godotenv.Load()

	logger.Init(os.Getenv("KUN_SERVER_MODE"))
	cfg := config.Load()

	health.MaybeProbe(cfg.Server.Port, "/healthz")

	application := app.New(cfg)
	application.RegisterRoutes()

	go func() {
		addr := fmt.Sprintf(":%s", cfg.Server.Port)
		log.Printf("Server starting on %s", addr)
		if err := application.Fiber.Listen(addr); err != nil {
			log.Fatalf("Failed to start server: %v", err)
		}
	}()

	var mcp *http.Server
	if addr := cfg.Agent.MCPAddr; addr != "" {
		mcp = &http.Server{Addr: addr, Handler: application.AgentMCP, ReadHeaderTimeout: 10 * time.Second}
		go func() {
			slog.Info("agent MCP listening", "addr", addr)
			if err := mcp.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				slog.Error("agent MCP stopped; the assistant answers without moyu's tools", "error", err)
			}
		}()
	}

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("Shutting down server...")
	if mcp != nil {
		_ = mcp.Shutdown(context.Background())
	}
	if err := application.Fiber.ShutdownWithContext(context.Background()); err != nil {
		log.Printf("Server forced to shutdown: %v", err)
	}
	if application.CronStop != nil {
		application.CronStop()
	}
	log.Println("Server exited")
}
