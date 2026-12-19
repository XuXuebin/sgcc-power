package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"sgcc-power/internal/config"
	"sgcc-power/internal/history"
	"sgcc-power/internal/server"
	"sgcc-power/internal/service"
)

func main() {
	log.SetFlags(log.LstdFlags)
	dataDir := os.Getenv("SGCC_DATA_DIR")
	if dataDir == "" {
		dataDir = "./data"
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		log.Fatal(err)
	}
	cfg, err := config.Open(dataDir)
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	svc := service.New(cfg)
	// SQLite history is on by default; SGCC_HISTORY=off disables it (the
	// /api/history/* endpoints then answer 503). A corrupt database is a hard
	// error so the container log shows the real cause instead of silent loss.
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("SGCC_HISTORY")), "off") {
		hist, err := history.Open(dataDir)
		if err != nil {
			log.Fatalf("打开历史数据库失败: %v", err)
		}
		svc.SetHistory(hist)
	}
	hist := svc.History()

	addr := os.Getenv("SGCC_ADDR")
	if addr == "" {
		addr = ":8099"
	}

	// Warm the cache before serving so the first hit returns real data.
	svc.Refresh()
	go svc.Loop()

	srv := &http.Server{
		Addr:              addr,
		Handler:           server.NewHandler(svc),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	log.Printf("sgcc-power listening on %s (data dir %s)", addr, filepath.Clean(dataDir))
	select {
	case sig := <-sigCh:
		log.Printf("received %s, shutting down", sig)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			log.Printf("server error: %v", err)
		}
	}
	// Close SQLite after the server stopped so the WAL is checkpointed cleanly.
	if hist != nil {
		if err := hist.Close(); err != nil {
			log.Printf("close history db: %v", err)
		}
	}
}
