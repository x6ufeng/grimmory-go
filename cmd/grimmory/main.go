package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/config"
	"github.com/x6ufeng/grimmory-go/internal/db"
	"github.com/x6ufeng/grimmory-go/internal/httpapi"
	"github.com/x6ufeng/grimmory-go/internal/metadata"
	"github.com/x6ufeng/grimmory-go/internal/scan"
	"github.com/x6ufeng/grimmory-go/internal/storage"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))

	cfg, err := config.Load()
	if err != nil {
		slog.Error("config", "err", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		slog.Error("data dir", "err", err)
		os.Exit(1)
	}
	layout := storage.Layout{DataDir: cfg.DataDir, BookdropDir: cfg.BookdropDir}
	if err := layout.Ensure(); err != nil {
		slog.Error("storage", "err", err)
		os.Exit(1)
	}

	sqlDB, err := db.Open(cfg.DatabasePath)
	if err != nil {
		slog.Error("database", "err", err)
		os.Exit(1)
	}
	defer sqlDB.Close()

	st := store.New(sqlDB)
	metadata.KoboFetcherURL = cfg.KoboFetcherURL
	if cfg.KoboStore != "" {
		metadata.DefaultKoboStore = cfg.KoboStore
	}
	secret, err := st.EnsureJWTSecret(context.Background())
	if err != nil {
		slog.Error("jwt secret", "err", err)
		os.Exit(1)
	}

	// Refresh the bookdrop index in the background at startup.
	go func() {
		n, err := scan.Bookdrop(context.Background(), st, layout)
		if err != nil {
			slog.Warn("bookdrop scan", "err", err)
			return
		}
		slog.Info("bookdrop indexed", "files", n)
	}()

	srv := &httpapi.Server{Cfg: cfg, Store: st, Layout: layout, Secret: secret}
	if err := srv.StartFileWatcher(context.Background()); err != nil {
		slog.Warn("file watcher", "err", err)
	} else {
		defer srv.StopFileWatcher()
	}
	cronCtx, cronCancel := context.WithCancel(context.Background())
	defer cronCancel()
	srv.StartCronScheduler(cronCtx)
	httpSrv := &http.Server{
		Addr:              ":" + strconv.Itoa(cfg.Port),
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
	}

	go func() {
		slog.Info("grimmory-go listening",
			"addr", httpSrv.Addr,
			"db", cfg.DatabasePath,
			"data", cfg.DataDir,
			"bookdrop", cfg.BookdropDir,
			"version", cfg.Version,
			"koboFetcher", cfg.KoboFetcherURL,
		)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server", "err", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
	slog.Info("stopped")
}
