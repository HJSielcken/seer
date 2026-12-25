package core

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/HJSielcken/seer/internal/qbit"
	"github.com/HJSielcken/seer/internal/store"
)

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func link(t *testing.T, src, dst string) {
	t.Helper()
	if _, err := linkOrCopy(src, dst); err != nil {
		t.Fatal(err)
	}
}

// wire is a series with season 1 (a double episode and a single one, from
// one season pack) and season 2 (one file, its own torrent).
type wire struct {
	svc            *Service
	ft             *fakeTorrent
	id             int64
	series, season string
	ids            []int64 // double, single, season 2
	paths          []string
}

func newWire(t *testing.T) wire {
	t.Helper()
	svc, ft := newService(t, nil)
	dl, lib := withLibrary(t, svc)
	ctx := context.Background()
	m := store.Media{Type: "tv", TMDBID: 1438, Title: "The Wire", Monitored: true}
	if err := svc.Store.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []EpisodeKey{{1, 1}, {1, 2}, {1, 3}, {2, 1}, {2, 2}} {
		if err := svc.Store.UpsertEpisode(ctx, &store.Episode{MediaID: m.ID, Season: k.Season, Episode: k.Episode,
			AirDate: "2002-06-02", Monitored: true, HasFile: k != EpisodeKey{2, 2}}); err != nil {
			t.Fatal(err)
		}
	}
	w := wire{svc: svc, ft: ft, id: m.ID, series: filepath.Join(lib, "Series", "The Wire")}
	w.season = filepath.Join(w.series, "Season 1")
	pack, single := filepath.Join(dl, "Series", "The.Wire.S01"), filepath.Join(dl, "Series", "The.Wire.S02E01.mkv")
	for _, f := range []struct {
		src, dir, name string
		season, ep     int
	}{
		{filepath.Join(pack, "a.mkv"), "Season 1", "The Wire - S01E01-E02 - The Target.mkv", 1, 1},
		{filepath.Join(pack, "b.mkv"), "Season 1", "The Wire - S01E03 - The Buys.mkv", 1, 3},
		{single, "Season 2", "The Wire - S02E01 - Ebb Tide.mkv", 2, 1},
	} {
		write(t, f.src, 1000)
		p := filepath.Join(w.series, f.dir, f.name)
		link(t, f.src, p)
		sf := store.File{MediaID: m.ID, Season: &f.season, Episode: &f.ep, Path: p, Size: 1000}
		if err := svc.Store.AddFile(ctx, &sf); err != nil {
			t.Fatal(err)
		}
		w.ids, w.paths = append(w.ids, sf.ID), append(w.paths, p)
	}
	ft.torrents = []qbit.Torrent{{Hash: "pack", Name: "pack", ContentPath: pack}, {Hash: "single", Name: "single", ContentPath: single}}
	return w
}

func TestTitleFiles(t *testing.T) {
	w, ctx := newWire(t), context.Background()
	files, err := w.svc.Store.Files(ctx, w.id)
	if err != nil {
		t.Fatal(err)
	}
	eps, err := w.svc.Store.Episodes(ctx, w.id)
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64][]EpisodeKey{}
	for _, f := range TitleFiles(files, eps) {
		got[f.ID] = f.Episodes
	}
	for i, want := range [][]EpisodeKey{{{1, 1}, {1, 2}}, {{1, 3}}, {{2, 1}}} {
		if !slices.Equal(got[w.ids[i]], want) {
			t.Errorf("file %d has %v, want %v", i, got[w.ids[i]], want)
		}
	}
}

func (w wire) delete(t *testing.T, req DeleteFiles) DeletedFiles {
	t.Helper()
	res, err := w.svc.DeleteFiles(context.Background(), w.id, req, "harmen")
	if err != nil || len(res.Problems) > 0 {
		t.Fatalf("%+v, %v", res, err)
	}
	return res
}

func (w wire) episode(t *testing.T, season, ep int) store.Episode {
	t.Helper()
	eps, _ := w.svc.Store.Episodes(context.Background(), w.id)
	i := slices.IndexFunc(eps, func(e store.Episode) bool { return e.Season == season && e.Episode == ep })
	return eps[i]
}

func TestDeleteDoubleEpisode(t *testing.T) {
	w := newWire(t)
	base := trimExt(w.paths[0])
	write(t, base+".en.srt", 10)
	write(t, base+".nfo", 10)
	other := trimExt(w.paths[1]) + ".en.srt"
	write(t, other, 10)

	w.delete(t, DeleteFiles{Files: w.ids[:1]})
	if exists(w.paths[0]) || exists(base+".en.srt") || exists(base+".nfo") {
		t.Error("file or its extras are still there")
	}
	if !exists(w.paths[1]) || !exists(other) {
		t.Error("another episode was touched")
	}
	for ep, want := range map[int]bool{1: false, 2: false, 3: true} {
		if e := w.episode(t, 1, ep); e.HasFile != want || e.Monitored != want {
			t.Errorf("episode %d: %+v", ep, e)
		}
	}
	// The pack still holds episode 3.
	if len(w.ft.deleted) != 0 {
		t.Errorf("deleted torrents %v", w.ft.deleted)
	}
	if err := w.svc.SearchMedia(context.Background(), w.id); err != nil || len(w.ft.added) != 0 {
		t.Errorf("searched again: %v %v", w.ft.added, err)
	}
}

func TestDeleteSeason(t *testing.T) {
	w := newWire(t)
	write(t, filepath.Join(w.season, "season-poster.jpg"), 10)
	write(t, filepath.Join(w.season, "@eaDir", "x", "thumb.jpg"), 10)
	res := w.delete(t, DeleteFiles{Files: w.ids[:2]})
	if res.Deleted != 2 || !slices.Equal(w.ft.deleted, []string{"pack"}) {
		t.Errorf("%+v, torrents %v", res, w.ft.deleted)
	}
	if exists(w.season) || !exists(w.paths[2]) {
		t.Error("season folder stays, or season 2 is gone")
	}
	if e := w.episode(t, 2, 2); !e.Monitored {
		t.Error("season 2 was unmonitored")
	}
	w.delete(t, DeleteFiles{Files: w.ids[2:], StopSeasons: []int{2}})
	if e := w.episode(t, 2, 2); e.Monitored {
		t.Error("season 2 is still monitored")
	}
	if exists(w.series) || !exists(filepath.Dir(w.series)) {
		t.Error("the series folder should go, the library folder should stay")
	}
	ev, _ := w.svc.Store.Events(context.Background(), w.id, 0, 0, EventDeleted)
	if len(ev) != 2 || ev[1].Detail != "S01E01, S01E02, S01E03 · 2 files deleted · by harmen" {
		t.Errorf("events = %+v", ev)
	}
}

func TestDeleteKeepsUnknownFiles(t *testing.T) {
	w := newWire(t)
	keep := filepath.Join(w.season, "Extras", "interview.mkv")
	write(t, keep, 10)
	extra := filepath.Join(filepath.Dir(w.ft.torrents[0].ContentPath), "The.Wire.S01", "other.mkv")
	write(t, extra, 10)
	w.delete(t, DeleteFiles{Files: w.ids[:2]})
	if !exists(keep) {
		t.Error("a file seer does not know was deleted")
	}
	if len(w.ft.deleted) != 0 {
		t.Error("a torrent with another video was deleted")
	}
}

func TestDeleteOneByOneRemovesOwnTorrent(t *testing.T) {
	w := newWire(t)
	if err := w.svc.Store.AddDownload(context.Background(), &store.Download{MediaID: w.id, InfoHash: "pack", Status: store.DownloadImported}); err != nil {
		t.Fatal(err)
	}
	w.delete(t, DeleteFiles{Files: w.ids[:1]})
	if len(w.ft.deleted) != 0 {
		t.Fatalf("deleted too early: %v", w.ft.deleted)
	}
	w.delete(t, DeleteFiles{Files: w.ids[1:2]})
	if !slices.Equal(w.ft.deleted, []string{"pack"}) {
		t.Errorf("deleted torrents %v", w.ft.deleted)
	}
}

func TestDeleteSeries(t *testing.T) {
	w := newWire(t)
	ctx := context.Background()
	d := store.Download{MediaID: w.id, InfoHash: "busy", Status: store.DownloadDownloading}
	if err := w.svc.Store.AddDownload(ctx, &d); err != nil {
		t.Fatal(err)
	}
	if res := w.delete(t, DeleteFiles{Files: w.ids, RemoveTitle: true}); !res.Removed || res.Deleted != 3 || res.Torrents != 2 {
		t.Errorf("%+v", res)
	}
	if !slices.Contains(w.ft.deleted, "busy") {
		t.Error("the running download was not cancelled")
	}
	if _, err := w.svc.Store.Media(ctx, w.id); err != store.ErrNotFound {
		t.Errorf("media: %v", err)
	}
}

func TestDeleteNeedsLibraryAndOwnFiles(t *testing.T) {
	w := newWire(t)
	ctx := context.Background()
	if _, err := w.svc.DeleteFiles(ctx, w.id, DeleteFiles{Files: []int64{w.ids[0], 99}}, "x"); err != ErrFilesChanged || !exists(w.paths[0]) {
		t.Errorf("unknown id: %v", err)
	}
	// An unmounted library must not look like deleted files.
	lib := filepath.Dir(w.series)
	if err := os.Rename(lib, lib+"-away"); err != nil {
		t.Fatal(err)
	}
	res, err := w.svc.DeleteFiles(ctx, w.id, DeleteFiles{Files: w.ids, RemoveTitle: true}, "x")
	if err != nil || res.Deleted != 0 || res.Removed || len(res.Problems) != 3 {
		t.Errorf("%+v, %v", res, err)
	}
	if e := w.episode(t, 1, 1); !e.HasFile || !e.Monitored {
		t.Errorf("episode changed: %+v", e)
	}
}

func TestDeleteMovieKeepsOtherVersion(t *testing.T) {
	svc, _ := newService(t, nil)
	_, lib := withLibrary(t, svc)
	ctx := context.Background()
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Dune", Year: 2021, Monitored: true, HasFile: true}
	if err := svc.Store.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(lib, "Movies", "Dune (2021)")
	a, b := store.File{MediaID: m.ID, Path: filepath.Join(dir, "Dune.mkv")}, store.File{MediaID: m.ID, Path: filepath.Join(dir, "Dune.2160p.mkv")}
	for _, f := range []*store.File{&a, &b} {
		write(t, f.Path, 100)
		write(t, trimExt(f.Path)+".en.srt", 1)
		if err := svc.Store.AddFile(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	del := func(id int64) store.Media {
		if res, err := svc.DeleteFiles(ctx, m.ID, DeleteFiles{Files: []int64{id}}, "x"); err != nil || res.Deleted != 1 {
			t.Fatalf("%+v %v", res, err)
		}
		got, _ := svc.Store.Media(ctx, m.ID)
		return got
	}
	if got := del(a.ID); !got.HasFile || !got.Monitored || !exists(b.Path) || !exists(trimExt(b.Path)+".en.srt") {
		t.Errorf("after one version: %+v", got)
	}
	if got := del(b.ID); got.HasFile || got.Monitored || exists(dir) {
		t.Errorf("after both: %+v", got)
	}
}
