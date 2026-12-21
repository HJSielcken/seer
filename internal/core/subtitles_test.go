package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/subs"
)

type fakeSubs struct{ downloads int }

func (f *fakeSubs) Configured() bool { return true }
func (f *fakeSubs) Search(context.Context, subs.Query) ([]subs.Subtitle, error) {
	return []subs.Subtitle{{FileID: 7, Release: "Dune.2021.1080p.BluRay", Language: "en"}}, nil
}
func (f *fakeSubs) Download(context.Context, int64) ([]byte, error) {
	f.downloads++
	return []byte("1\r\n00:00:01,000 --> 00:00:02,000\r\nHi\r\n"), nil
}

func TestProcessSubtitles(t *testing.T) {
	fs := &fakeSubs{}
	svc, _ := newService(t, nil)
	svc.NewSubs = func(config.Settings) SubtitleSearcher { return fs }
	st := svc.Settings()
	st.Subtitles.Languages = []string{"en", "nl"}
	_ = svc.SaveSettings(context.Background(), st)
	ctx := context.Background()

	m := store.Media{Type: "movie", TMDBID: 1, Title: "Dune", Year: 2021}
	_ = svc.Store.UpsertMedia(ctx, &m)
	dir := t.TempDir()
	video := filepath.Join(dir, "Dune.2021.1080p.BluRay.mkv")
	write(t, video, 200<<10)
	write(t, filepath.Join(dir, "Dune.2021.1080p.BluRay.nl.srt"), 10)
	f := store.File{MediaID: m.ID, Path: video, Release: "Dune.2021.1080p.BluRay"}
	if err := svc.Store.AddFile(ctx, &f); err != nil {
		t.Fatal(err)
	}
	svc.SubtitleSweep(ctx)
	got, _ := svc.Store.File(ctx, f.ID)
	if got.Subtitles["en"] != SubDownloaded || got.Subtitles["nl"] != SubSidecar {
		t.Fatalf("subtitles = %v", got.Subtitles)
	}
	b, err := os.ReadFile(filepath.Join(dir, "Dune.2021.1080p.BluRay.en.srt"))
	if err != nil || string(b) != "1\n00:00:01,000 --> 00:00:02,000\nHi\n" {
		t.Fatalf("srt = %q %v", b, err)
	}
	// Checked files are not processed again by the sweep.
	svc.SubtitleSweep(ctx)
	if fs.downloads != 1 {
		t.Fatalf("downloads = %d", fs.downloads)
	}
}

func TestCanFindSubtitles(t *testing.T) {
	svc, _ := newService(t, nil)
	st := svc.Settings()
	st.Subtitles.Enabled, st.Subtitles.Languages, st.Subtitles.OpenSubtitlesAPIKey = true, []string{"en"}, ""
	_ = svc.SaveSettings(context.Background(), st)
	if svc.CanFindSubtitles() {
		t.Fatal("possible without an API key")
	}
	st.Subtitles.OpenSubtitlesAPIKey = "key"
	_ = svc.SaveSettings(context.Background(), st)
	if !svc.CanFindSubtitles() {
		t.Fatal("not possible with an API key")
	}
	st.Subtitles.Enabled = false
	_ = svc.SaveSettings(context.Background(), st)
	if svc.CanFindSubtitles() {
		t.Fatal("possible while switched off")
	}
}

func TestSubtitleLanguages(t *testing.T) {
	svc, _ := newService(t, nil)
	st := svc.Settings()
	st.Subtitles.Enabled, st.Subtitles.Languages = true, []string{" EN", "", "nl"}
	_ = svc.SaveSettings(context.Background(), st)
	if got := svc.SubtitleLanguages(); len(got) != 2 || got[0] != "en" || got[1] != "nl" {
		t.Fatalf("languages = %v", got)
	}
	st.Subtitles.Enabled = false
	_ = svc.SaveSettings(context.Background(), st)
	if got := svc.SubtitleLanguages(); got == nil || len(got) != 0 {
		t.Fatalf("switched off: %#v", got)
	}
}
