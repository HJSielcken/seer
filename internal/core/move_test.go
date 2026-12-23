package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/HJSielcken/seer/internal/qbit"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

// movie adds one that seer looks for, with a file when name isn't empty.
func movie(t *testing.T, svc *Service, tmdbID int64, title string, year int, name string) (store.Media, store.File) {
	t.Helper()
	ctx := context.Background()
	m := store.Media{Type: "movie", TMDBID: tmdbID, Title: title, Year: year, HasFile: name != ""}
	if err := svc.Store.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	if name == "" {
		return m, store.File{}
	}
	d := store.Download{MediaID: m.ID, Title: trimExt(name), InfoHash: "h" + strconv.FormatInt(tmdbID, 10), Status: store.DownloadImported}
	if err := svc.Store.AddDownload(ctx, &d); err != nil {
		t.Fatal(err)
	}
	f := store.File{MediaID: m.ID, Path: filepath.Join(svc.Settings().Paths.MoviesLibrary, MovieFolder(m), name), Size: 1000, Release: d.Title, DownloadID: &d.ID}
	write(t, f.Path, 1000)
	if err := svc.Store.AddFile(ctx, &f); err != nil {
		t.Fatal(err)
	}
	return m, f
}

func queued(svc *Service) []int64 {
	var out []int64
	for {
		select {
		case id := <-svc.queue:
			out = append(out, id)
		default:
			return out
		}
	}
}

func TestMoveMovie(t *testing.T) {
	svc, ft := newService(t, nil)
	withLibrary(t, svc)
	ctx := context.Background()
	old, f := movie(t, svc, 1091, "The Thing", 1982, "The.Thing.2011.1080p.BluRay.x264.mkv")
	right, _ := movie(t, svc, 60935, "The Thing", 2011, "")
	base := trimExt(f.Path)
	if err := os.WriteFile(base+".nl.srt", []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	found := []byte("1\n00:00:01,000 --> 00:00:02,000\nFrom 1982\n")
	if err := os.WriteFile(base+".en.srt", found, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := svc.Store.SaveSubtitleID(ctx, "p", "1", subtitleHash(found), "x"); err != nil {
		t.Fatal(err)
	}
	write(t, base+".nfo", 5)

	req := Move{Type: "movie", TMDBID: 60935, Files: []MoveFile{{ID: f.ID}}, Search: true}
	res, err := svc.MoveFiles(ctx, old.ID, req, "harmen")
	if err != nil || res.Moved != 1 || res.MediaID != right.ID || len(res.Problems) > 0 {
		t.Fatalf("%+v, %v", res, err)
	}
	dir := filepath.Join(svc.Settings().Paths.MoviesLibrary, "The Thing (2011)")
	got, _ := svc.Store.File(ctx, f.ID)
	if got.MediaID != right.ID || got.Path != filepath.Join(dir, "The.Thing.2011.1080p.BluRay.x264.mkv") || !exists(got.Path) {
		t.Errorf("file %+v", got)
	}
	if !exists(trimExt(got.Path)+".nl.srt") || exists(trimExt(got.Path)+".en.srt") || exists(trimExt(got.Path)+".nfo") {
		t.Error("only the subtitle that isn't from seer should move along")
	}
	if exists(filepath.Dir(f.Path)) {
		t.Error("the old folder is still there")
	}
	if m := mustMedia(t, svc, old.ID); m.HasFile || !m.Monitored {
		t.Errorf("old title: %+v", m)
	}
	if m := mustMedia(t, svc, right.ID); !m.HasFile || m.Monitored {
		t.Errorf("new title: %+v", m)
	}
	if q := queued(svc); !slices.Equal(q, []int64{old.ID}) {
		t.Errorf("searches %v", q)
	}
	if len(ft.deleted) > 0 {
		t.Errorf("deleted torrents %v", ft.deleted)
	}
	// Blocked for the old title only.
	r := []release.Release{{Title: "The.Thing.2011", InfoHash: "h1091"}}
	rejected := func(id int64) bool {
		return slices.Contains(svc.evaluate(ctx, r, id, release.Target{})[0].Rejected, "moved to another title before")
	}
	if !rejected(old.ID) || rejected(right.ID) {
		t.Error("the release should be blocked for the old title only")
	}
	if list, _ := svc.Store.BlockedReleases(ctx); len(list) != 1 || !list[0].Only || list[0].MediaID != old.ID {
		t.Errorf("blocked %+v", list)
	}
	if _, err := svc.MoveFiles(ctx, right.ID, req, "harmen"); err == nil {
		t.Error("moved to where it is")
	}
	// And back, without a search. The release may be there again.
	req = Move{Type: "movie", TMDBID: 1091, Files: []MoveFile{{ID: f.ID}}}
	if _, err := svc.MoveFiles(ctx, right.ID, req, "harmen"); err != nil {
		t.Fatal(err)
	}
	if rejected(old.ID) || !rejected(right.ID) || len(queued(svc)) > 0 || mustMedia(t, svc, right.ID).Monitored {
		t.Error("moving back")
	}
}

func TestMoveToMovieWithFile(t *testing.T) {
	for _, replace := range []bool{true, false} {
		svc, _ := newService(t, nil)
		withLibrary(t, svc)
		ctx := context.Background()
		old, f := movie(t, svc, 1, "Heat", 1995, "Heat (1995) - Bluray-1080p.mkv")
		right, there := movie(t, svc, 2, "Heat", 1986, "Heat.1986.720p.mkv")
		write(t, trimExt(there.Path)+".nl.srt", 4)
		if _, err := svc.MoveFiles(ctx, old.ID, Move{Type: "movie", TMDBID: 2, Files: []MoveFile{{ID: f.ID}}, Replace: replace}, "harmen"); err != nil {
			t.Fatal(err)
		}
		files, _ := svc.Store.Files(ctx, right.ID)
		if want := map[bool]int{true: 1, false: 2}[replace]; len(files) != want {
			t.Fatalf("replace %v: %+v", replace, files)
		}
		for _, x := range files {
			if !exists(x.Path) || !strings.HasPrefix(filepath.Base(x.Path), "Heat (1986)") {
				t.Errorf("replace %v: %s", replace, x.Path)
			}
		}
		if exists(there.Path) {
			t.Errorf("replace %v: the other file is still %s", replace, there.Path)
		}
		if mustMedia(t, svc, old.ID).HasFile {
			t.Error("the old title still has a file")
		}
	}
}

func TestMoveEpisodes(t *testing.T) {
	w := newWire(t)
	ctx := context.Background()
	// Season 1, episode 3 is really the second of season 2, and it belongs
	// next to the double episode.
	req := Move{Type: "tv", TMDBID: 1438, Files: []MoveFile{{ID: w.ids[1], Season: 2, Episodes: []int{2}}}, Search: true}
	if _, err := w.svc.MoveFiles(ctx, w.id, req, "harmen"); err != nil {
		t.Fatal(err)
	}
	f, _ := w.svc.Store.File(ctx, w.ids[1])
	if *f.Season != 2 || *f.Episode != 2 || !strings.Contains(f.Path, "Season 2/The Wire - S02E02") || !exists(f.Path) || exists(w.paths[1]) {
		t.Errorf("%+v", f)
	}
	if e := w.episode(t, 1, 3); e.HasFile || !e.Monitored {
		t.Errorf("the episode it came from: %+v", e)
	}
	if e := w.episode(t, 2, 2); !e.HasFile {
		t.Errorf("the episode it went to: %+v", e)
	}
	if q := queued(w.svc); !slices.Equal(q, []int64{w.id}) {
		t.Errorf("searches %v", q)
	}
	// Two files that have each other's place.
	req = Move{Type: "tv", TMDBID: 1438, Files: []MoveFile{{ID: w.ids[1], Season: 2, Episodes: []int{1}}, {ID: w.ids[2], Season: 2, Episodes: []int{2}}}, Replace: true}
	if res, err := w.svc.MoveFiles(ctx, w.id, req, "harmen"); err != nil || res.Moved != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	for i, ep := range map[int]int{1: 1, 2: 2} {
		if f, err := w.svc.Store.File(ctx, w.ids[i]); err != nil || *f.Episode != ep || !exists(f.Path) || !w.episode(t, 2, ep).HasFile {
			t.Errorf("episode %d: %+v %v", ep, f, err)
		}
	}

	var bad ErrBadInput
	for _, files := range [][]MoveFile{
		{{ID: w.ids[1], Season: 2}},
		{{ID: w.ids[1], Season: 2, Episodes: []int{1}}, {ID: w.ids[2], Season: 2, Episodes: []int{1}}},
	} {
		if _, err := w.svc.MoveFiles(ctx, w.id, Move{Type: "tv", TMDBID: 1438, Files: files}, "harmen"); !errors.As(err, &bad) {
			t.Errorf("%+v: %v", files, err)
		}
	}
	if _, err := w.svc.MoveFiles(ctx, w.id, Move{Type: "tv", TMDBID: 1438, Files: []MoveFile{{ID: 99, Season: 2, Episodes: []int{1}}}}, "x"); err != ErrFilesChanged {
		t.Error(err)
	}
}

func TestMoveDownloadToSeries(t *testing.T) {
	w := newWire(t)
	ctx, svc := context.Background(), w.svc
	film, _ := movie(t, svc, 5, "Wired", 1989, "")
	_ = svc.Store.SetMonitored(ctx, film.ID, true)
	d := store.Download{MediaID: film.ID, Title: "The.Wire.Pack.1080p", InfoHash: "run", Status: store.DownloadDownloading}
	if err := svc.Store.AddDownload(ctx, &d); err != nil {
		t.Fatal(err)
	}
	w.ft.files = map[string][]qbit.File{"run": {{Name: "Pack/The.Wire.S01E03.mkv", Size: 900}, {Name: "Pack/two.mkv", Size: 900}, {Name: "Pack/extra.mkv", Size: 900}}}
	req := Move{Type: "tv", TMDBID: 1438, Replace: true, Files: []MoveFile{
		{Name: "Pack/The.Wire.S01E03.mkv", Season: 1, Episodes: []int{3}}, {Name: "Pack/two.mkv", Season: 2, Episodes: []int{2}}}}
	if _, err := svc.MoveDownload(ctx, d.ID, req, "harmen"); err != nil {
		t.Fatal(err)
	}
	if mustMedia(t, svc, film.ID).Monitored || len(queued(svc)) > 0 {
		t.Error("seer still looks for the movie")
	}
	if ok, _ := svc.Store.BlockedFor(ctx, "run", film.ID); !ok {
		t.Error("not blocked for the movie")
	}
	d, _ = svc.Store.Download(ctx, d.ID)
	if d.MediaID != w.id || *d.Season != 1 || !slices.Equal(d.Episodes, []int{3}) || !d.Upgrade || len(d.Files) != 2 {
		t.Fatalf("%+v", d)
	}
	content := filepath.Join(t.TempDir(), "Pack")
	for _, n := range []string{"The.Wire.S01E03.mkv", "two.mkv", "extra.mkv"} {
		write(t, filepath.Join(content, n), 900)
	}
	w.ft.torrents = []qbit.Torrent{{Hash: "run", State: "uploading", Progress: 1, ContentPath: content}}
	if err := svc.PollDownloads(ctx); err != nil {
		t.Fatal(err)
	}
	if d, _ = svc.Store.Download(ctx, d.ID); d.Status != store.DownloadImported {
		t.Fatalf("%s: %s", d.Status, d.Error)
	}
	if exists(w.paths[1]) {
		t.Error("the episode it replaces is still there")
	}
	files, _ := svc.Store.Files(ctx, w.id)
	var names []string
	for _, f := range files {
		names = append(names, filepath.Base(f.Path))
	}
	if len(files) != 4 || !slices.Contains(names, "The.Wire.S01E03.mkv") || !slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, "The Wire - S02E02") }) {
		t.Errorf("files %v", names)
	}
	if !w.episode(t, 2, 2).HasFile {
		t.Error("episode 2 of season 2 is missing")
	}
	if _, err := svc.MoveDownload(ctx, d.ID, req, "harmen"); err == nil {
		t.Error("moved a download that is over")
	}
}

func TestMoveDownloadToMovie(t *testing.T) {
	svc, _, show, ids := cancelSetup(t)
	ctx := context.Background()
	right, _ := movie(t, svc, 7, "Slow", 2020, "")
	if _, err := svc.MoveDownload(ctx, ids[0], Move{Type: "movie", TMDBID: 7, Files: []MoveFile{{}}, Search: true}, "harmen"); err != nil {
		t.Fatal(err)
	}
	d, _ := svc.Store.Download(ctx, ids[0])
	if d.MediaID != right.ID || d.Season != nil || len(d.Episodes) != 0 || d.Upgrade {
		t.Errorf("%+v", d)
	}
	if got := monitoredEpisodes(t, svc, show.ID); got != "1/1 1/2 1/3 2/1 2/2 2/3 " {
		t.Errorf("monitored %q", got)
	}
	if q := queued(svc); !slices.Equal(q, []int64{show.ID}) {
		t.Errorf("searches %v", q)
	}
	// Without a search only that episode goes off.
	if _, err := svc.MoveDownload(ctx, ids[1], Move{Type: "movie", TMDBID: 7, Files: []MoveFile{{}}}, "harmen"); err != nil {
		t.Fatal(err)
	}
	if got := monitoredEpisodes(t, svc, show.ID); got != "1/1 1/3 2/1 2/2 2/3 " {
		t.Errorf("monitored %q", got)
	}
}

func TestMoveAndRemoveTitle(t *testing.T) {
	svc, _ := newService(t, nil)
	withLibrary(t, svc)
	ctx := context.Background()
	wrong, f := movie(t, svc, 12254, "Emma", 1996, "Emma.1996.1080p.mkv")
	right, _ := movie(t, svc, 3573, "Emma", 1996, "")
	req := Move{Type: "movie", TMDBID: 3573, Files: []MoveFile{{ID: f.ID}}, Search: true, RemoveTitle: true}

	// With another version left it stays, and nothing of it is touched.
	second := store.File{MediaID: wrong.ID, Path: filepath.Join(filepath.Dir(f.Path), "Emma.1996.720p.mkv"), Size: 500}
	write(t, second.Path, 500)
	if err := svc.Store.AddFile(ctx, &second); err != nil {
		t.Fatal(err)
	}
	res, err := svc.MoveFiles(ctx, wrong.ID, req, "harmen")
	if err != nil || res.Removed || len(res.Problems) != 1 {
		t.Fatalf("moved = %+v, %v", res, err)
	}

	req.Files[0].ID = second.ID
	if res, err = svc.MoveFiles(ctx, wrong.ID, req, "harmen"); err != nil || !res.Removed || len(res.Problems) != 0 {
		t.Fatalf("moved = %+v, %v", res, err)
	}
	if _, err := svc.Store.Media(ctx, wrong.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("the wrong one is still there: %v", err)
	}
	files, _ := svc.Store.Files(ctx, right.ID)
	if len(files) != 2 {
		t.Fatalf("files = %+v", files)
	}
	for _, x := range files {
		if _, err := os.Stat(x.Path); err != nil {
			t.Fatal(err)
		}
	}
	if q := queued(svc); len(q) != 0 {
		t.Fatalf("searches for a removed title: %v", q)
	}
}
