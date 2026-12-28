package main

import (
	"context"
	"errors"
	"log"
	"log/slog"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"kun-galgame-patch-api/internal/app"
	"kun-galgame-patch-api/pkg/config"
	"kun-galgame-patch-api/pkg/health"
	"kun-galgame-patch-api/pkg/logger"

	"github.com/joho/godotenv"
)

// Docker follows SIGTERM with SIGKILL after ten seconds.
const shutdownTimeout = 8 * time.Second

func main() {
	_ = godotenv.Load()

	// The container healthcheck runs this binary every 10s; probing before Load
	// keeps it from opening a database connection to read the config store.
	health.MaybeProbe(config.Env("KUN_SERVER_PORT", "5214"), "/healthz")

	cfg := config.Load()
	logger.Init(cfg.Server.Mode)

	application := app.New(cfg)
	server := &http.Server{
		Addr:              ":" + cfg.Server.Port,
		Handler:           application.Handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    32 << 10,
	}

	server.RegisterOnShutdown(application.CloseStreams)
	agentTools := &http.Server{Addr: cfg.Agent.MCPAddr, Handler: application.AgentTools, ReadHeaderTimeout: 10 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		log.Printf("Server starting on %s", server.Addr)
		if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("Failed to start server: %v", err)
		}
	}()
	go func() {
		slog.Info("agent tools listening", "addr", agentTools.Addr)
		if err := agentTools.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			slog.Error("agent tools stopped; the assistant answers without them", "error", err)
		}
	}()
	<-ctx.Done()

	log.Println("Shutting down server...")
	drain, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(drain); err != nil {
		log.Printf("Server forced to shutdown: %v", err)
	}
	_ = agentTools.Shutdown(drain)
	application.Close()
	log.Println("Server exited")
}
