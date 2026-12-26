package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/qbit"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

func write(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
}

func withLibrary(t *testing.T, svc *Service) (dl, lib string) {
	t.Helper()
	root := t.TempDir()
	dl, lib = filepath.Join(root, "torrents"), root
	st := svc.Settings()
	st.Paths.MoviesLibrary = filepath.Join(root, "Movies")
	st.Paths.TVLibrary = filepath.Join(root, "Series")
	if err := svc.SaveSettings(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	return dl, lib
}

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{
		"Star Wars: Episode IV": "Star Wars - Episode IV",
		"10:30 Train":           "10-30 Train",
		`What/If? "Yes" <no>`:   "WhatIf Yes no",
		"Mr. Robot.":            "Mr. Robot",
	} {
		if got := CleanName(in); got != want {
			t.Errorf("CleanName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestImportMovie(t *testing.T) {
	svc, ft := newService(t, []release.Release{rel("Dune.2021.1080p.BluRay.x264-GRP", 9, 80)})
	dl, lib := withLibrary(t, svc)
	ctx := context.Background()
	m := store.Media{Type: "movie", TMDBID: 438631, Title: "Dune", Year: 2021, ReleaseDate: "2021-09-15", Monitored: true}
	if err := svc.Store.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	if err := svc.SearchMedia(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	content := filepath.Join(dl, "Movies", "Dune.2021.1080p.BluRay.x264-GRP")
	write(t, filepath.Join(content, "Dune.2021.1080p.BluRay.x264-GRP.mkv"), 2000)
	write(t, filepath.Join(content, "Sample", "dune-sample.mkv"), 100)
	write(t, filepath.Join(content, "Subs", "2_English.srt"), 10)

	dls, _ := svc.Store.Downloads(ctx, m.ID)
	h := dls[0].InfoHash
	ft.files = map[string][]qbit.File{h: {{Name: "Dune/Dune.mkv", Size: 2000}}}
	ft.torrents = []qbit.Torrent{{Hash: h, State: "uploading", Progress: 1, ContentPath: content}}
	if err := svc.PollDownloads(ctx); err != nil {
		t.Fatal(err)
	}
	d, _ := svc.Store.Download(ctx, dls[0].ID)
	if d.Status != store.DownloadImported {
		t.Fatalf("status = %s (%s)", d.Status, d.Error)
	}
	want := filepath.Join(lib, "Movies", "Dune (2021)", "Dune.2021.1080p.BluRay.x264-GRP.mkv")
	src, _ := os.Stat(filepath.Join(content, "Dune.2021.1080p.BluRay.x264-GRP.mkv"))
	dst, err := os.Stat(want)
	if err != nil || !os.SameFile(src, dst) {
		t.Fatalf("expected hardlink at %s: %v", want, err)
	}
	if _, err := os.Stat(filepath.Join(lib, "Movies", "Dune (2021)", "Dune.2021.1080p.BluRay.x264-GRP.en.srt")); err != nil {
		t.Errorf("subtitle not imported: %v", err)
	}
	if mm, _ := svc.Store.Media(ctx, m.ID); !mm.HasFile {
		t.Error("movie not marked as having a file")
	}
	if len(ft.deleted) != 1 || ft.deleted[0] != h {
		t.Errorf("torrent not removed after import: %v", ft.deleted)
	}
}

func TestImportSeasonPackRenamed(t *testing.T) {
	svc, ft := newService(t, []release.Release{rel("Breaking.Bad.S01.1080p.BluRay.x264", 12, 60)})
	dl, lib := withLibrary(t, svc)
	st := svc.Settings()
	st.Import.RenameFiles = true
	_ = svc.SaveSettings(context.Background(), st)
	m := seedShow(t, svc, "2008-01-20", "2008-01-27", "2008-02-10")
	ctx := context.Background()
	if err := svc.Store.UpsertEpisode(ctx, &store.Episode{MediaID: m.ID, Season: 1, Episode: 1, Title: "Pilot: Part 1", AirDate: "2008-01-20"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.SearchMedia(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	content := filepath.Join(dl, "Series", "Breaking.Bad.S01.1080p.BluRay.x264")
	for _, n := range []string{"S01E01", "S01E02", "S01E03"} {
		write(t, filepath.Join(content, "Breaking.Bad."+n+".1080p.BluRay.x264.mkv"), 1000)
	}
	dls, _ := svc.Store.Downloads(ctx, m.ID)
	h := dls[0].InfoHash
	ft.torrents = []qbit.Torrent{{Hash: h, State: "uploading", Progress: 1, ContentPath: content}}
	if err := svc.PollDownloads(ctx); err != nil {
		t.Fatal(err)
	}
	if d, _ := svc.Store.Download(ctx, dls[0].ID); d.Status != store.DownloadImported {
		t.Fatalf("status = %s (%s)", d.Status, d.Error)
	}
	want := filepath.Join(lib, "Series", "Breaking Bad", "Season 1", "Breaking Bad - S01E01 - Pilot - Part 1 Bluray-1080p.mkv")
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("missing %s", want)
	}
	sum, _ := svc.Summarize(ctx, mustMedia(t, svc, m.ID))
	if sum.Status != StatusAvailable || sum.EpisodeFiles != 3 {
		t.Fatalf("summary = %+v", sum)
	}
}

func TestSkipsSamples(t *testing.T) {
	svc, ft := newService(t, []release.Release{rel("Dune.2021.1080p.BluRay.x264", 9, 80)})
	ctx := context.Background()
	m := store.Media{Type: "movie", TMDBID: 438631, Title: "Dune", Year: 2021, ReleaseDate: "2021-09-15", Monitored: true}
	_ = svc.Store.UpsertMedia(ctx, &m)
	_ = svc.SearchMedia(ctx, m.ID)
	dls, _ := svc.Store.Downloads(ctx, m.ID)
	h := dls[0].InfoHash
	ft.torrents = []qbit.Torrent{{Hash: h, State: "downloading", Progress: 0.1}}
	poll := func(want []int, checked bool) {
		t.Helper()
		if err := svc.PollDownloads(ctx); err != nil {
			t.Fatal(err)
		}
		d, _ := svc.Store.Download(ctx, dls[0].ID)
		if !slices.Equal(ft.skipped, want) || d.FilesChecked != checked {
			t.Fatalf("skipped = %v, checked = %v, want %v, %v", ft.skipped, d.FilesChecked, want, checked)
		}
	}
	poll(nil, false) // no file list yet

	ft.files = map[string][]qbit.File{h: {
		{Name: "Dune/Dune.nfo", Size: 1000, Priority: 1},
		{Name: "Dune/Dune.mkv", Size: 9 << 30, Priority: 1},
		{Name: "Dune/Sample.mkv", Size: 354 << 20, Priority: 1},
		{Name: "Dune/Sample/dune.mkv", Size: 50 << 20, Priority: 1},
		{Name: "Dune/Extra/sample.mkv", Size: 50 << 20, Priority: 0},      // skipped already
		{Name: "Dune/Old/sample.mkv", Size: 50, Priority: 1, Progress: 1}, // here already
		{Name: "Dune/The.Sample.mkv", Size: 2 << 30, Priority: 1},         // too big for one
	}}
	ft.skipErr = errors.New("no answer")
	poll(nil, false) // tried again the next time
	ft.skipErr = nil
	poll([]int{2, 3}, true)
	poll([]int{2, 3}, true) // once, so that someone can turn one on in qBittorrent
}

func TestContentBlockingAndStrikes(t *testing.T) {
	svc, ft := newService(t, []release.Release{
		rel("Dune.2021.1080p.BluRay.x264", 9, 80),
		rel("Dune.2021.2160p.WEB-DL.x265", 15, 40),
	})
	ctx := context.Background()
	m := store.Media{Type: "movie", TMDBID: 438631, Title: "Dune", Year: 2021, ReleaseDate: "2021-09-15", Monitored: true}
	_ = svc.Store.UpsertMedia(ctx, &m)
	_ = svc.SearchMedia(ctx, m.ID)
	dls, _ := svc.Store.Downloads(ctx, m.ID)
	h := dls[0].InfoHash
	ft.files = map[string][]qbit.File{h: {{Name: "Dune/Dune.mkv.exe", Size: 2000}}}
	ft.torrents = []qbit.Torrent{{Hash: h, State: "downloading", Progress: 0.1}}
	if err := svc.PollDownloads(ctx); err != nil {
		t.Fatal(err)
	}
	d, _ := svc.Store.Download(ctx, dls[0].ID)
	if d.Status != store.DownloadFailed {
		t.Fatalf("exe not blocked: %+v", d)
	}
	if blocked, _ := svc.Store.Blocked(ctx, h); !blocked {
		t.Error("release not blocklisted")
	}
	// The re-search picks the other release.
	if err := svc.SearchMedia(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if len(ft.added) != 2 {
		all, _ := svc.Store.Downloads(ctx, m.ID)
		t.Fatalf("no replacement grabbed: %v %+v", ft.added, all)
	}

	// Stall strikes: three 5-minute checks without progress fail it.
	dls, _ = svc.Store.Downloads(ctx, m.ID, store.DownloadDownloading)
	h2 := dls[0].InfoHash
	ft.files = map[string][]qbit.File{h2: {{Name: "Dune.mkv", Size: 2000}}}
	ft.torrents = []qbit.Torrent{{Hash: h2, State: "stalledDL", Progress: 0.2}}
	now := svc.Now()
	for i := 0; i < 4; i++ {
		at := now.Add(time.Duration(i) * 6 * time.Minute)
		svc.Now = func() time.Time { return at }
		if err := svc.PollDownloads(ctx); err != nil {
			t.Fatal(err)
		}
	}
	d, _ = svc.Store.Download(ctx, dls[0].ID)
	if d.Status != store.DownloadFailed {
		t.Fatalf("stalled torrent not failed: %+v", d)
	}
}
