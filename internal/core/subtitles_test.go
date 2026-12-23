package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/subs"
)

type fakeSubs struct {
	downloads int
	last      subs.Query
}

func (f *fakeSubs) Configured() bool { return true }
func (f *fakeSubs) Search(_ context.Context, q subs.Query) ([]subs.Subtitle, error) {
	f.last = q
	return []subs.Subtitle{{Provider: "fake", ID: "7", Release: "Dune.2021.1080p.BluRay", Language: "en"}}, nil
}
func (f *fakeSubs) SearchEach(ctx context.Context, q subs.Query, on func(subs.Progress)) {
	searchOnce(ctx, f, q, on)
}
func (f *fakeSubs) Download(context.Context, subs.Subtitle) ([]byte, error) {
	f.downloads++
	return []byte("1\r\n00:00:01,000 --> 00:00:02,000\r\nHi\r\n"), nil
}

// searchOnce is SearchEach for a fake that answers in one go.
func searchOnce(ctx context.Context, s SubtitleSearcher, q subs.Query, on func(subs.Progress)) {
	found, _ := s.Search(ctx, q)
	on(subs.Progress{Found: found, Sites: 1, Waiting: []string{}})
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
	st.Subtitles.SubVault, st.Subtitles.YIFY = false, false
	_ = svc.SaveSettings(context.Background(), st)
	if svc.CanFindSubtitles() {
		t.Fatal("possible without a provider")
	}
	st.Subtitles.OpenSubtitlesAPIKey = "key"
	_ = svc.SaveSettings(context.Background(), st)
	if !svc.CanFindSubtitles() {
		t.Fatal("not possible with an API key")
	}
	st.Subtitles.OpenSubtitlesAPIKey, st.Subtitles.SubVault = "", true
	_ = svc.SaveSettings(context.Background(), st)
	if !svc.CanFindSubtitles() {
		t.Fatal("not possible with SubVault alone")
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

func TestChooseSubtitle(t *testing.T) {
	fs := &fakeSubs{}
	svc, _ := newService(t, nil)
	svc.NewSubs = func(config.Settings) SubtitleSearcher { return fs }
	st := svc.Settings()
	st.Subtitles.Enabled, st.Subtitles.Languages = true, []string{"en", "nl"}
	_ = svc.SaveSettings(context.Background(), st)
	ctx := context.Background()
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Dune", Year: 2021}
	_ = svc.Store.UpsertMedia(ctx, &m)
	dir := t.TempDir()
	video := filepath.Join(dir, "Dune.mp4")
	write(t, video, 200<<10)
	f := store.File{MediaID: m.ID, Path: video}
	if err := svc.Store.AddFile(ctx, &f); err != nil {
		t.Fatal(err)
	}
	_ = svc.Store.SetFileSubtitles(ctx, f.ID, map[string]string{"en": SubEmbedded, "nl": SubMissing})

	if found, err := svc.FindSubtitles(ctx, f, "nl", "", nil); err != nil || len(found.Subtitles) != 1 || found.Subtitles[0].Score == 0 || found.Subtitles[0].Source != "bluray" || fs.last.Language != "nl" {
		t.Fatalf("find: %v %v %+v", found, err, fs.last)
	}
	// The language becomes part of a file name, so only real ones pass.
	for _, bad := range []string{"qq", "../x", ""} {
		if _, err := svc.ChooseSubtitle(ctx, f, bad, subs.Subtitle{Provider: "fake", ID: "7"}); err != ErrSubtitleLanguage {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if _, err := svc.ChooseSubtitle(ctx, f, "nl", subs.Subtitle{Provider: "fake", ID: "7"}); err != nil {
		t.Fatal(err)
	}
	got, _ := svc.Store.File(ctx, f.ID)
	if got.Subtitles["nl"] != SubDownloaded || got.Subtitles["en"] != SubEmbedded {
		t.Fatalf("subtitles = %v", got.Subtitles)
	}
	if _, err := os.Stat(filepath.Join(dir, "Dune.nl.srt")); err != nil {
		t.Fatal(err)
	}
	// Any language can be added, and checking the wanted ones keeps it.
	if _, err := svc.ChooseSubtitle(ctx, f, "pt-br", subs.Subtitle{Provider: "fake", ID: "7"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.ProcessSubtitles(ctx, f); err != nil {
		t.Fatal(err)
	}
	if got, _ = svc.Store.File(ctx, f.ID); got.Subtitles["pt-br"] != SubDownloaded {
		t.Fatalf("after checking: %v", got.Subtitles)
	}
	fs.downloads = 1
	// A second one goes next to the first, with the name of the site.
	key, err := svc.ChooseSubtitle(ctx, f, "nl", subs.Subtitle{Provider: "../YIFY Subtitles", ID: "8"})
	if err != nil || key != "Dune.YIFY Subtitles.nl.srt" || fs.downloads != 2 {
		t.Fatalf("second choice: %q %v, %d downloads", key, err, fs.downloads)
	}
	n := 0
	for _, i := range svc.FileSubtitles(ctx, f) {
		if i.Lang == "nl" && i.Downloaded {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("%d downloaded: %+v", n, svc.FileSubtitles(ctx, f))
	}
}

func TestSweepChecksNewLanguage(t *testing.T) {
	svc, _ := newService(t, nil)
	ctx := context.Background()
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Dune", Year: 2021}
	_ = svc.Store.UpsertMedia(ctx, &m)
	f := store.File{MediaID: m.ID, Path: "/x.mkv"}
	_ = svc.Store.AddFile(ctx, &f)
	_ = svc.Store.SetFileSubtitles(ctx, f.ID, map[string]string{"en": SubEmbedded})
	for lang, want := range map[string]int{"en": 0, "nl": 1} {
		if got, err := svc.Store.FilesMissingSubs(ctx, svc.Now().Add(-1e9), []string{lang}); err != nil || len(got) != want {
			t.Fatalf("%s: %d files, %v", lang, len(got), err)
		}
	}
}

// stubProvider returns what it is given.
type stubProvider struct {
	name string
	list []subs.Subtitle
	serr error
	derr error
}

func (p stubProvider) Name() string           { return p.name }
func (p stubProvider) Configured() bool       { return true }
func (p stubProvider) Covers(subs.Query) bool { return true }
func (p stubProvider) Search(context.Context, subs.Query) ([]subs.Subtitle, error) {
	return p.list, p.serr
}
func (p stubProvider) Download(context.Context, subs.Subtitle) ([]byte, error) {
	return []byte("1\n00:00:01,000 --> 00:00:02,000\n" + p.name + "\n"), p.derr
}

func TestSubtitleFallsBackToNextProvider(t *testing.T) {
	good := []subs.Subtitle{{ID: "1", Release: "Dune.2021.1080p.BluRay.x264-AAA"}, {ID: "2", Release: "Dune.2021.1080p.BluRay.x264-AAA"}}
	weaker := []subs.Subtitle{{ID: "1", Release: "Dune.2021.1080p.BluRay"}}
	svc, _ := newService(t, nil)
	svc.NewSubs = func(config.Settings) SubtitleSearcher {
		return subs.Providers{stubProvider{name: "quota", list: good, derr: subs.ErrQuota}, stubProvider{name: "down", serr: subs.ErrBusy},
			stubProvider{name: "works", list: weaker}}
	}
	st := svc.Settings()
	st.Subtitles.Enabled, st.Subtitles.Languages = true, []string{"en"}
	ctx := context.Background()
	_ = svc.SaveSettings(ctx, st)
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Dune", Year: 2021}
	_ = svc.Store.UpsertMedia(ctx, &m)
	video := filepath.Join(t.TempDir(), "Dune.2021.1080p.BluRay.x264-AAA.mp4")
	write(t, video, 200<<10)
	f := store.File{MediaID: m.ID, Path: video}
	if err := svc.Store.AddFile(ctx, &f); err != nil {
		t.Fatal(err)
	}
	if err := svc.ProcessSubtitles(ctx, f); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(sidecarFor(video, "en"))
	if err != nil || !strings.Contains(string(b), "works") {
		t.Fatalf("srt = %q %v", b, err)
	}
	if found, err := svc.FindSubtitles(ctx, f, "en", "", nil); err != nil || len(found.Subtitles) != 3 || found.Subtitles[2].Provider != "works" || found.Subtitles[0].Group != "AAA" ||
		len(found.Errors) != 1 || found.Sites != 3 {
		t.Fatalf("find: %v %+v", err, found)
	}
}

func TestDescribeSubtitle(t *testing.T) {
	for name, want := range map[string][2]string{
		"Tenzing 2026 1080p ATVP WEB-DL DDP5 1 H 264-NTbforced":           {"webdl", "NTb"},
		"Dune.2021.1080p.BluRay.x264-AAA\nDune.2021.720p.BluRay.x264-BBB": {"bluray", ""},
		"LOL": {"", ""},
		"":    {"", ""},
	} {
		if source, group := describeSubtitle(name); source != want[0] || group != want[1] {
			t.Errorf("%q: %q %q", name, source, group)
		}
	}
}
