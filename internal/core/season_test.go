package core

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/HJSielcken/seer/internal/qbit"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

const pack = "Breaking.Bad.S01.1080p.BluRay.x264"

func packFile(n string) string { return "Breaking.Bad." + n + ".1080p.BluRay.x264" }

// runningPack is a season of three episodes that has just started, listed out
// of order, with subtitles for the first.
func runningPack(t *testing.T) (svc *Service, ft *fakeTorrent, m store.Media, content, hash string) {
	t.Helper()
	svc, ft = newService(t, []release.Release{rel(pack, 12, 60)})
	dl, _ := withLibrary(t, svc)
	m = seedShow(t, svc, "2008-01-20", "2008-01-27", "2008-02-10")
	if err := svc.SearchMedia(context.Background(), m.ID); err != nil {
		t.Fatal(err)
	}
	content = filepath.Join(dl, "Series", pack)
	dls, _ := svc.Store.Downloads(context.Background(), m.ID)
	hash = dls[0].InfoHash
	ft.torrents = []qbit.Torrent{{Hash: hash, State: "downloading", Progress: 0.1, ContentPath: content}}
	ft.files = map[string][]qbit.File{hash: {
		{Name: pack + "/" + packFile("S01E03") + ".mkv", Size: 1000, Priority: 1},
		{Name: pack + "/" + packFile("S01E01") + ".mkv", Size: 1000, Priority: 1},
		{Name: pack + "/" + packFile("S01E02") + ".mkv", Size: 1000, Priority: 1},
		{Name: pack + "/" + packFile("S01E01") + ".en.srt", Size: 10, Priority: 1},
	}}
	return svc, ft, m, content, hash
}

func poll(t *testing.T, svc *Service) store.Download {
	t.Helper()
	if err := svc.PollDownloads(context.Background()); err != nil {
		t.Fatal(err)
	}
	dls, _ := svc.Store.Downloads(context.Background(), 0)
	return dls[0]
}

func have(t *testing.T, svc *Service, mediaID int64) (out []int) {
	t.Helper()
	eps, _ := svc.Store.Episodes(context.Background(), mediaID)
	for _, e := range eps {
		if e.HasFile {
			out = append(out, e.Episode)
		}
	}
	return out
}

func TestSeasonComesInOneByOne(t *testing.T) {
	svc, ft, m, content, h := runningPack(t)
	ctx := context.Background()
	files := ft.files[h]
	priorities := func() (out []int) {
		for _, f := range files {
			out = append(out, f.Priority)
		}
		return out
	}
	poll(t, svc)
	if got := priorities(); !slices.Equal(got, []int{1, 7, 6, 7}) {
		t.Fatalf("priorities at the start = %v", got)
	}

	// The first episode is complete, but its subtitles aren't.
	write(t, filepath.Join(content, packFile("S01E01")+".mkv"), 1000)
	files[1].Progress = 1
	poll(t, svc)
	if got := have(t, svc, m.ID); len(got) != 0 {
		t.Fatalf("imported without its subtitles: %v", got)
	}
	write(t, filepath.Join(content, packFile("S01E01")+".en.srt"), 10)
	files[3].Progress = 1
	d := poll(t, svc)
	if got := have(t, svc, m.ID); !slices.Equal(got, []int{1}) || d.Status != store.DownloadDownloading {
		t.Fatalf("have %v, status %s", got, d.Status)
	}
	if got := priorities(); !slices.Equal(got, []int{6, 7, 7, 7}) {
		t.Fatalf("priorities after the first = %v", got)
	}
	first := filepath.Join(svc.Settings().Paths.TVLibrary, "Breaking Bad", "Season 1", packFile("S01E01")+".mkv")
	src, _ := os.Stat(filepath.Join(content, packFile("S01E01")+".mkv"))
	if dst, err := os.Stat(first); err != nil || !os.SameFile(src, dst) {
		t.Fatalf("no hardlink at %s: %v", first, err)
	}
	if _, err := os.Stat(trimExt(first) + ".en.srt"); err != nil {
		t.Error(err)
	}
	if len(ft.deleted) != 0 {
		t.Fatalf("torrent removed too early: %v", ft.deleted)
	}

	// Deleting it leaves the rest of the season coming in, and it stays away.
	plan, err := svc.ManagedFiles(ctx, m.ID)
	if err != nil || len(plan.Files) != 1 {
		t.Fatalf("files = %+v, %v", plan, err)
	}
	if _, err := svc.DeleteFiles(ctx, m.ID, DeleteFiles{Files: []int64{plan.Files[0].ID}}, "Dana"); err != nil {
		t.Fatal(err)
	}
	if len(ft.deleted) != 0 {
		t.Fatalf("deleting an episode removed the season: %v", ft.deleted)
	}
	write(t, filepath.Join(content, packFile("S01E02")+".mkv"), 1000)
	write(t, filepath.Join(content, packFile("S01E03")+".mkv"), 1000)
	files[0].Progress, files[2].Progress = 1, 1
	ft.torrents[0].Progress, ft.torrents[0].State = 1, "uploading"
	if d = poll(t, svc); d.Status != store.DownloadImported {
		t.Fatalf("status = %s (%s)", d.Status, d.Error)
	}
	if got := have(t, svc, m.ID); !slices.Equal(got, []int{2, 3}) {
		t.Fatalf("have %v at the end", got)
	}
	if len(ft.deleted) != 1 {
		t.Errorf("torrent not removed after import: %v", ft.deleted)
	}
}

func TestSeasonOrderLeavesChoicesAlone(t *testing.T) {
	svc, ft, _, _, h := runningPack(t)
	ft.files[h][0].Priority = 7 // somebody wants episode 3 first
	ft.files[h][1].Priority = 0 // and not the first
	poll(t, svc)
	if f := ft.files[h]; f[0].Priority != 7 || f[1].Priority != 0 || f[2].Priority != 7 {
		t.Fatalf("files = %+v", f)
	}
}

func TestMoveSeasonTakesBackWhatArrived(t *testing.T) {
	svc, ft, m, content, h := runningPack(t)
	ctx := context.Background()
	to := store.Media{Type: "tv", TMDBID: 99, Title: "Other Show", Year: 2010}
	if err := svc.Store.UpsertMedia(ctx, &to); err != nil {
		t.Fatal(err)
	}
	if err := svc.Store.UpsertEpisode(ctx, &store.Episode{MediaID: to.ID, Season: 1, Episode: 1, AirDate: "2010-01-01"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Store.UpsertEpisode(ctx, &store.Episode{MediaID: to.ID, Season: 1, Episode: 2, AirDate: "2010-01-08"}); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(content, packFile("S01E01")+".mkv"), 1000)
	write(t, filepath.Join(content, packFile("S01E01")+".en.srt"), 10)
	ft.files[h][1].Progress, ft.files[h][3].Progress = 1, 1
	d := poll(t, svc)
	if got := have(t, svc, m.ID); !slices.Equal(got, []int{1}) {
		t.Fatalf("have %v", got)
	}
	_, err := svc.MoveDownload(ctx, d.ID, Move{Type: "tv", TMDBID: 99, Files: []MoveFile{
		{Name: ft.files[h][1].Name, Season: 1, Episodes: []int{1}},
		{Name: ft.files[h][2].Name, Season: 1, Episodes: []int{2}},
	}}, "Dana")
	if err != nil {
		t.Fatal(err)
	}
	if got := have(t, svc, m.ID); len(got) != 0 {
		t.Fatalf("the wrong series still has %v", got)
	}
	poll(t, svc)
	if got := have(t, svc, to.ID); !slices.Equal(got, []int{1}) {
		t.Fatalf("the right series has %v", got)
	}
}
