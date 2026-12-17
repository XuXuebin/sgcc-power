package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"sgcc-power/internal/config"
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
	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
		<-sig
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	log.Printf("sgcc-power listening on %s (data dir %s)", addr, filepath.Clean(dataDir))
	log.Fatal(srv.ListenAndServe())
}
