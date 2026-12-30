package core

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/stream"
	"github.com/HJSielcken/seer/internal/stream/streamtest"
)

func TestCleanStreamSubtitle(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // without ffmpeg anything is a video
	svc, _ := newService(t, nil)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "film.mp4"), make([]byte, 1<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	e := &stream.Engine{Log: slog.New(slog.DiscardHandler), Change: streamtest.Quiet, Settings: func() config.Stream { return config.Stream{Enabled: true, Streams: 1} }}
	t.Cleanup(e.Stop)
	st, err := e.Open("me", stream.Source{Name: "Film", Magnet: streamtest.Seed(t, dir, "film.mp4", 64<<10), Pick: func([]stream.File) (int, error) { return 0, nil }})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	key, err := svc.AddStreamSubtitle(st, "en", []byte("1\n00:00:01,000 --> 00:00:02,000\n[door] Hello\n\n2\n00:00:03,000 --> 00:00:04,000\nMAN: Yes\n\n3\n00:00:05,000 --> 00:00:06,000\nWell\n"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := svc.ViewStreamSubtitle(ctx, st, key)
	if err != nil || v.Tagged != 2 || !v.HI || v.Cleaned || v.Live || len(v.Cues) != 3 || v.Cues[0].Start != "00:00:01,000" || v.Cues[0].Clean != "Hello" || v.Cues[2].Parts != nil {
		t.Fatalf("%+v %v", v, err)
	}
	if err := svc.CleanStreamSubtitle(ctx, st, key, []int{0, 1}); !errors.Is(err, ErrNothingToClean) {
		t.Error(err)
	}
	if err := svc.CleanStreamSubtitle(ctx, st, key, []int{7}); !errors.Is(err, ErrSubtitleChanged) {
		t.Error(err)
	}
	if err := svc.CleanStreamSubtitle(ctx, st, key, []int{1}); err != nil {
		t.Fatal(err)
	}
	if v, err = svc.ViewStreamSubtitle(ctx, st, key); err != nil || !v.Cleaned || v.Tagged != 1 || !v.Cues[1].Kept || v.Cues[1].Parts != nil || v.Cues[0].Parts == nil {
		t.Errorf("%+v %v", v, err)
	}
	if err := svc.CleanStreamSubtitle(ctx, st, key, nil); !errors.Is(err, ErrNothingToClean) {
		t.Error(err)
	}
	if err := svc.RestoreStreamSubtitle(st, key); err != nil {
		t.Error(err)
	}
	if err := svc.RestoreStreamSubtitle(st, key); !errors.Is(err, ErrNotCleaned) {
		t.Error(err)
	}
	if _, err := svc.ViewStreamSubtitle(ctx, st, "added:9"); !errors.Is(err, ErrNoSubtitle) {
		t.Error(err)
	}
}
