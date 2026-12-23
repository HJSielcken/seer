package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/subs"
)

// subSite offers the subtitles in list; the text of each is its id.
type subSite struct {
	list     []subs.Subtitle
	searches int
}

func (f *subSite) Configured() bool { return true }
func (f *subSite) Search(context.Context, subs.Query) ([]subs.Subtitle, error) {
	f.searches++
	return f.list, nil
}
func (f *subSite) SearchEach(ctx context.Context, q subs.Query, on func(subs.Progress)) {
	searchOnce(ctx, f, q, on)
}
func (f *subSite) Download(_ context.Context, s subs.Subtitle) ([]byte, error) {
	return []byte("1\n00:00:01,000 --> 00:00:02,000\n" + s.ID + "\n"), nil
}

func TestUpgradeSubtitles(t *testing.T) {
	site := &subSite{list: []subs.Subtitle{{Provider: "fake", ID: "other group", Release: "Dune.2021.1080p.BluRay.x264-OTHER", Language: "en"}}}
	svc, _ := newService(t, nil)
	svc.NewSubs = func(config.Settings) SubtitleSearcher { return site }
	ctx := context.Background()
	change(t, svc, func(st *config.Settings) { st.Subtitles.Languages = []string{"en"} })
	now := time.Now()
	svc.Now = func() time.Time { return now }
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Dune", Year: 2021}
	_ = svc.Store.UpsertMedia(ctx, &m)
	const name = "Dune.2021.1080p.BluRay.x264-GRP"
	video := filepath.Join(t.TempDir(), name+".mkv")
	write(t, video, 200<<10)
	f := store.File{MediaID: m.ID, Path: video, Release: name}
	_ = svc.Store.AddFile(ctx, &f)
	svc.SubtitleSweep(ctx)
	text := func() string {
		b, _ := os.ReadFile(trimExt(video) + ".en.srt")
		return string(b)
	}
	round := func(want string) {
		t.Helper()
		now = now.Add(25 * time.Hour)
		svc.UpgradeSubtitles(ctx)
		if !strings.Contains(text(), want) {
			t.Fatalf("subtitle is %q, want %q", text(), want)
		}
	}
	if !strings.Contains(text(), "other group") {
		t.Fatal(text())
	}
	round("other group") // nothing better yet

	exact := subs.Subtitle{Provider: "fake", ID: "same group", Release: name, Language: "en"}
	site.list = append(site.list, exact)
	change(t, svc, func(st *config.Settings) { st.Subtitles.Upgrade = false })
	round("other group")
	change(t, svc, func(st *config.Settings) { st.Subtitles.Upgrade = true })
	round("same group")

	// A file that someone changed is theirs.
	site.list = append(site.list, subs.Subtitle{Provider: "fake", ID: "hash", Release: name, Language: "en", HashMatch: true})
	_ = svc.Store.SaveSubtitleScore(ctx, store.SubtitleScore{FileID: f.ID, Lang: "en", Score: 80, Hash: "of what was there", AddedAt: now})
	round("same group")
	searches := site.searches
	round("same group")
	if site.searches != searches {
		t.Error("still looks for a better one")
	}
}
