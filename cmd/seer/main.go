// Command seer is a lightweight replacement for Sonarr, Radarr, Jellyseerr,
// Bazarr and Prowlarr.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/HJSielcken/seer/internal/api"
	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/core"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/webpush"
	"github.com/HJSielcken/seer/web"
)

func main() {
	level := slog.LevelInfo
	if os.Getenv("SEER_DEBUG") != "" {
		level = slog.LevelDebug
	}
	logs := core.NewLogBuffer(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}), 1000)
	log := slog.New(logs)
	if err := run(log, logs); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger, logs *core.LogBuffer) error {
	env, err := config.LoadEnv()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(env.DataDir, 0o755); err != nil {
		return err
	}
	st, err := store.Open(filepath.Join(env.DataDir, "seer.db"))
	if err != nil {
		return err
	}
	defer st.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	svc := core.New(st, log)
	svc.Logs = logs
	if err := svc.Load(ctx); err != nil {
		return err
	}
	if svc.Push, err = webpush.Open(env.DataDir); err != nil {
		log.Warn("push notifications are off", "err", err)
	}
	go svc.Run(ctx)

	srv := &http.Server{
		Addr:              env.Listen,
		Handler:           (&api.Server{Svc: svc, Env: env, Log: log, Web: web.Dist(), Base: ctx}).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	if env.AuthPassword == "" && svc.Settings().Jellyfin.URL == "" {
		log.Warn("no sign-in configured: set up Jellyfin or SEER_AUTH_PASSWORD, until then the web UI is open to anyone who can reach it")
	}
	log.Info("seer listening", "addr", env.Listen, "data", env.DataDir)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
