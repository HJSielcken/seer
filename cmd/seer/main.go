// Command seer is a lightweight replacement for Sonarr, Radarr, Jellyseerr,
// Bazarr and Prowlarr.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/HJSielcken/seer/internal/api"
	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/convert"
	"github.com/HJSielcken/seer/internal/core"
	"github.com/HJSielcken/seer/internal/play"
	"github.com/HJSielcken/seer/internal/setup"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/stream"
	"github.com/HJSielcken/seer/internal/webpush"
	"github.com/HJSielcken/seer/web"
)

func main() {
	level := slog.LevelInfo
	if os.Getenv("SEER_DEBUG") != "" {
		level = slog.LevelDebug
	}
	logs := core.NewLogBuffer(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}), 5000)
	log := slog.New(logs)
	if len(os.Args) > 1 && os.Args[1] == "setup" {
		id := func(key string) int { n, _ := strconv.Atoi(cmp.Or(os.Getenv(key), "1000")); return n }
		if err := (setup.Setup{UID: id("PUID"), GID: id("PGID"), Settings: config.Default(), Log: log}).Run(); err != nil {
			log.Error("setup", "err", err)
			os.Exit(1)
		}
		return
	}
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
	if done, err := api.ApplyRestore(env.DataDir); err != nil {
		return fmt.Errorf("restore the backup: %w", err)
	} else if done {
		log.Info("the backup is restored", "before", api.ReplacedFile)
	}
	st, err := store.Open(filepath.Join(env.DataDir, "seer.db"))
	if err != nil {
		return err
	}
	defer st.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var restart atomic.Bool

	svc := core.New(st, log)
	svc.Logs = logs
	if err := svc.Load(ctx); err != nil {
		return err
	}
	if svc.Push, err = webpush.Open(env.DataDir); err != nil {
		log.Warn("push notifications are off", "err", err)
	}
	player := play.New(st, log, svc.Settings, svc.Jellyfin, svc.ResolveJellyfinID, env.Listen)
	player.Files = svc
	player.Streams = &stream.Engine{Settings: func() config.Stream { return svc.Settings().Play.Stream }, Limits: svc.TorrentLimits, Log: log}
	player.NextStream = svc.NextStream
	player.Convert = &convert.Engine{Log: log}
	go player.Convert.Chip()
	svc.Chip = func() core.Check {
		c := player.Convert.Chip()
		return core.ChipCheck(c.Device != "", c.Missing, c.Why)
	}
	svc.SubtitleChanged = player.SubtitleEdited
	player.Resume(ctx)
	go player.Run(ctx)
	go player.Streams.Run(ctx)
	go svc.SetUpJellyfin(ctx, env.SetupUser, env.SetupPassword)
	loop := make(chan struct{})
	go func() { svc.Run(ctx); close(loop) }()

	srv := &http.Server{
		Addr: env.Listen,
		Handler: (&api.Server{Svc: svc, Env: env, Log: log, Web: web.Dist(), Base: ctx, Play: player,
			Restart: func() { restart.Store(true); stop() }}).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		// A crash while answering is logged with the rest.
		ErrorLog: slog.NewLogLogger(logs, slog.LevelWarn),
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		log.Info("seer stops", "restart", restart.Load())
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	if env.AuthPassword == "" && svc.Settings().Jellyfin.URL == "" {
		log.Warn("no sign-in configured: set up Jellyfin or SEER_AUTH_PASSWORD, until then the web UI is open to anyone who can reach it")
	}
	log.Info("seer listening", "version", core.Version, "addr", env.Listen, "data", env.DataDir)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	if !restart.Load() {
		return nil
	}
	// Start over in the same process, so it also works without anything that
	// would start seer again. First let go of the port and the database.
	<-stopped
	select {
	case <-loop:
	case <-time.After(20 * time.Second):
	}
	if err := st.Close(); err != nil {
		log.Warn("close the database", "err", err)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return syscall.Exec(exe, os.Args, os.Environ())
}
