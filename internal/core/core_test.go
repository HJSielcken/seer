package core

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/indexer"
	"github.com/HJSielcken/seer/internal/qbit"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

type fakeIndexer struct{ rs []release.Release }

func (f *fakeIndexer) Name() string         { return "fake" }
func (f *fakeIndexer) Supports(string) bool { return true }
func (f *fakeIndexer) Search(_ context.Context, q indexer.Query) ([]release.Release, error) {
	var out []release.Release
	for _, r := range f.rs {
		in := release.Parse(r.Title)
		if q.Type == "tv" && q.Episode > 0 && (len(in.Episodes) == 0 || in.Episodes[0] != q.Episode) {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

type fakeTorrent struct {
	added    []string
	deleted  []string
	torrents []qbit.Torrent
	files    map[string][]qbit.File
	skipped  []int
	skipErr  error
}

func (f *fakeTorrent) Add(_ context.Context, link string, _ qbit.AddOptions) error {
	f.added = append(f.added, link)
	return nil
}
func (f *fakeTorrent) Torrents(context.Context, string, ...string) ([]qbit.Torrent, error) {
	return f.torrents, nil
}
func (f *fakeTorrent) Delete(_ context.Context, _ bool, hashes ...string) error {
	f.deleted = append(f.deleted, hashes...)
	return nil
}
func (f *fakeTorrent) Files(_ context.Context, hash string) ([]qbit.File, error) {
	return f.files[hash], nil
}
func (f *fakeTorrent) SetFilePriority(_ context.Context, hash string, priority int, files ...int) error {
	if f.skipErr != nil {
		return f.skipErr
	}
	if priority == 0 {
		f.skipped = append(f.skipped, files...)
	}
	for _, i := range files {
		f.files[hash][i].Priority = priority
	}
	return nil
}

func newService(t *testing.T, rs []release.Release) (*Service, *fakeTorrent) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	svc := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ft := &fakeTorrent{}
	svc.NewIndexers = func(config.Settings) []indexer.Indexer { return []indexer.Indexer{&fakeIndexer{rs: rs}} }
	svc.NewTorrent = func(config.Settings) TorrentClient { return ft }
	svc.DiskSpace = func(string) (uint64, uint64, error) { return 1 << 45, 1 << 46, nil }
	svc.Now = func() time.Time { return time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC) }
	if err := svc.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	return svc, ft
}

func rel(title string, gb float64, seeds int) release.Release {
	h := strings.Repeat(string(rune('a'+len(title)%26)), 1) + title
	return release.Release{Title: title, InfoHash: h, Magnet: "magnet:" + title, Size: int64(gb * (1 << 30)), Seeders: seeds}
}

func TestMovieSearchGrabsBest(t *testing.T) {
	svc, ft := newService(t, []release.Release{
		rel("Dune.2021.720p.WEBRip.x264", 1.5, 500),
		rel("Dune.2021.1080p.BluRay.x264", 9, 80),
		rel("Dune.2021.HDCAM", 1.5, 900),
	})
	ctx := context.Background()
	m := store.Media{Type: "movie", TMDBID: 438631, Title: "Dune", Year: 2021, ReleaseDate: "2021-09-15", Monitored: true}
	if err := svc.Store.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	if err := svc.SearchMedia(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if len(ft.added) != 1 || ft.added[0] != "magnet:Dune.2021.1080p.BluRay.x264" {
		t.Fatalf("added = %v", ft.added)
	}
	// Second search must not grab again while a download is active.
	_ = svc.SearchMedia(ctx, m.ID)
	if len(ft.added) != 1 {
		t.Fatalf("grabbed twice: %v", ft.added)
	}

	dls, _ := svc.Store.Downloads(ctx, m.ID)
	ft.torrents = []qbit.Torrent{{Hash: dls[0].InfoHash, State: "uploading", Progress: 1, ContentPath: "/dl/Dune"}}
	if err := svc.PollDownloads(ctx); err != nil {
		t.Fatal(err)
	}
	d, _ := svc.Store.Download(ctx, dls[0].ID)
	if d.Status != store.DownloadCompleted || d.ContentPath != "/dl/Dune" {
		t.Fatalf("download = %+v", d)
	}
}

func seedShow(t *testing.T, svc *Service, airDates ...string) store.Media {
	t.Helper()
	ctx := context.Background()
	m := store.Media{Type: "tv", TMDBID: 1396, Title: "Breaking Bad", Year: 2008, Monitored: true}
	if err := svc.Store.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	for i, ad := range airDates {
		e := store.Episode{MediaID: m.ID, Season: 1, Episode: i + 1, AirDate: ad}
		if err := svc.Store.UpsertEpisode(ctx, &e); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.Store.MonitorSeasons(ctx, m.ID, []int{1}); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestShowPrefersSeasonPack(t *testing.T) {
	svc, ft := newService(t, []release.Release{
		rel("Breaking.Bad.S01E01.1080p.WEB-DL", 1, 50),
		rel("Breaking.Bad.S01.1080p.BluRay.x264", 12, 60),
	})
	m := seedShow(t, svc, "2008-01-20", "2008-01-27", "2008-02-10")
	if err := svc.SearchMedia(context.Background(), m.ID); err != nil {
		t.Fatal(err)
	}
	if len(ft.added) != 1 || !strings.Contains(ft.added[0], "S01.1080p") {
		t.Fatalf("added = %v", ft.added)
	}
	dls, _ := svc.Store.Downloads(context.Background(), m.ID)
	if len(dls[0].Episodes) != 3 {
		t.Fatalf("pack should cover 3 episodes: %v", dls[0].Episodes)
	}
}

func TestAiringShowGrabsEpisodes(t *testing.T) {
	svc, ft := newService(t, []release.Release{
		rel("Breaking.Bad.S01E01.1080p.WEB-DL", 1, 50),
		rel("Breaking.Bad.S01E02.1080p.WEB-DL", 1, 50),
		rel("Breaking.Bad.S01.1080p.WEB-DL", 2, 50),
	})
	// Episode 3 airs in the future, so no pack; 1 and 2 individually.
	m := seedShow(t, svc, "2026-12-01", "2026-12-08", "2026-12-28")
	if err := svc.SearchMedia(context.Background(), m.ID); err != nil {
		t.Fatal(err)
	}
	if len(ft.added) != 2 {
		t.Fatalf("added = %v", ft.added)
	}
	sum, _ := svc.Summarize(context.Background(), mustMedia(t, svc, m.ID))
	if sum.Status != StatusDownloading || sum.EpisodeCount != 2 {
		t.Fatalf("summary = %+v", sum)
	}
}

func mustMedia(t *testing.T, svc *Service, id int64) store.Media {
	m, err := svc.Store.Media(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestHybridTorrentTracked(t *testing.T) {
	svc, ft := newService(t, []release.Release{rel("Dune.2021.1080p.BluRay.x264", 9, 80)})
	ctx := context.Background()
	m := store.Media{Type: "movie", TMDBID: 438631, Title: "Dune", Year: 2021, ReleaseDate: "2021-09-15", Monitored: true}
	_ = svc.Store.UpsertMedia(ctx, &m)
	_ = svc.SearchMedia(ctx, m.ID)
	dls, _ := svc.Store.Downloads(ctx, m.ID)
	v1 := dls[0].InfoHash
	// qBittorrent lists hybrid torrents under their (truncated) v2 hash.
	v2 := strings.Repeat("f", 64)
	ft.torrents = []qbit.Torrent{{Hash: v2[:40], InfohashV1: v1, InfohashV2: v2, State: "downloading", Progress: 0.3}}
	svc.Now = func() time.Time { return time.Now().Add(time.Hour) } // past the magnet grace period
	if err := svc.PollDownloads(ctx); err != nil {
		t.Fatal(err)
	}
	d, _ := svc.Store.Download(ctx, dls[0].ID)
	if d.Status != store.DownloadDownloading || d.Progress != 0.3 || d.ClientHash != v2[:40] {
		t.Fatalf("download = %+v", d)
	}
	// A new search must not add it again.
	_ = svc.SearchMedia(ctx, m.ID)
	if len(ft.added) != 1 {
		t.Fatalf("added twice: %v", ft.added)
	}
}

func TestWaitForDigitalRelease(t *testing.T) {
	svc, ft := newService(t, []release.Release{rel("Fresh.Movie.2026.1080p.WEB-DL.x264", 4, 100)})
	ctx := context.Background()
	// In cinemas 30 days ago, no digital date known (no TMDB key): wait.
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Fresh Movie", Year: 2026, ReleaseDate: "2026-11-21", Monitored: true}
	if err := svc.Store.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	_ = svc.SearchMedia(ctx, m.ID)
	if len(ft.added) != 0 {
		t.Fatalf("grabbed a cinema-only movie: %v", ft.added)
	}
	// 100 days after the cinema release the fallback has passed.
	m.ReleaseDate = "2026-09-12"
	if err := svc.Store.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	_ = svc.SearchMedia(ctx, m.ID)
	if len(ft.added) != 1 {
		t.Fatalf("added = %v", ft.added)
	}
}

func TestFailedDownloadOfUnmonitoredSeriesIsNotReplaced(t *testing.T) {
	svc, _ := newService(t, nil)
	ctx := context.Background()
	m := seedShow(t, svc, "2008-01-20")
	for _, monitored := range []bool{false, true} {
		if err := svc.Store.SetMonitored(ctx, m.ID, monitored); err != nil {
			t.Fatal(err)
		}
		svc.fail(ctx, &store.Download{MediaID: m.ID, InfoHash: "x", Title: "Breaking.Bad.S01"}, "stalled")
		if queued := len(svc.queue) == 1; queued != monitored {
			t.Errorf("monitored %v: searched again = %v", monitored, queued)
		}
	}
}

// pagedIndexer has the info hashes on the pages of its releases.
type pagedIndexer struct {
	fakeIndexer
	hashes map[string]string // by page
	read   []string
}

func (p *pagedIndexer) Resolve(_ context.Context, r release.Release) (release.Release, error) {
	p.read = append(p.read, r.PageURL)
	h, ok := p.hashes[r.PageURL]
	if !ok {
		return r, errors.New("gone")
	}
	r.InfoHash, r.Magnet = h, "magnet:"+h
	return r, nil
}

func TestReleaseWithoutHashIsLookedUp(t *testing.T) {
	ctx := context.Background()
	paged := func(page, title string, seeds int) release.Release {
		return release.Release{Title: title, Indexer: "fake", PageURL: page, Size: 9 << 30, Seeders: seeds}
	}
	ix := &pagedIndexer{hashes: map[string]string{"blocked": "bad", "good": "ok", "worst": "ok2"}, fakeIndexer: fakeIndexer{rs: []release.Release{
		paged("gone", "Dune 2021 1080p BluRay x264", 900), paged("blocked", "Dune 2021 1080p BluRay x264-A", 500),
		paged("good", "Dune 2021 1080p BluRay x264-B", 100), paged("worst", "Dune 2021 1080p BluRay x264-C", 1)}}}
	svc, ft := newService(t, nil)
	svc.NewIndexers = func(config.Settings) []indexer.Indexer { return []indexer.Indexer{ix} }
	if err := svc.Load(ctx); err != nil {
		t.Fatal(err)
	}
	m := store.Media{Type: "movie", TMDBID: 438631, Title: "Dune", Year: 2021, ReleaseDate: "2021-09-15", Monitored: true}
	if err := svc.Store.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	_ = svc.Store.Block(ctx, "bad", m.ID, "x", "failed")
	if err := svc.SearchMedia(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if len(ft.added) != 1 || ft.added[0] != "magnet:ok" || len(ix.read) != 3 {
		t.Errorf("added %v after reading %v", ft.added, ix.read)
	}
	// Someone picking one gets it as well.
	if d, err := svc.GrabRelease(ctx, m.ID, ix.rs[3], 0, 0, false); err != nil || d.InfoHash != "ok2" {
		t.Errorf("%+v %v", d, err)
	}
}

// textIndexer keeps what was searched for.
type textIndexer struct {
	mu    sync.Mutex
	asked []string
}

func (x *textIndexer) Name() string         { return "text" }
func (x *textIndexer) Supports(string) bool { return true }
func (x *textIndexer) TextOnly() bool       { return true }
func (x *textIndexer) Search(_ context.Context, q indexer.Query) ([]release.Release, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.asked = append(x.asked, indexer.SearchText(q))
	return nil, nil
}

func TestSeasonSearches(t *testing.T) {
	for _, c := range []struct {
		season, episode int
		want            []string
	}{
		{1, 0, []string{"Law Order S01", "Law Order Season 01", "Law Order Season 1"}},
		{16, 0, []string{"Law Order S16", "Law Order Season 16"}},
		{1, 3, []string{"Law Order S01E03"}},
	} {
		x := &textIndexer{}
		svc, _ := newService(t, nil)
		svc.NewIndexers = func(config.Settings) []indexer.Indexer { return []indexer.Indexer{x} }
		if err := svc.Load(context.Background()); err != nil {
			t.Fatal(err)
		}
		svc.SearchReleases(context.Background(), indexer.Query{Type: "tv", Title: "Law & Order", Season: c.season, Episode: c.episode})
		slices.Sort(x.asked)
		if !slices.Equal(x.asked, c.want) {
			t.Errorf("season %d episode %d: asked %q", c.season, c.episode, x.asked)
		}
	}
}
