package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

// withJellyfin serves these items by type. It sees the library in /media.
func withJellyfin(t *testing.T, svc *Service, lib string, items map[string][]map[string]any) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q, out := r.URL.Query(), []map[string]any{}
		for typ, list := range items {
			for _, it := range list {
				if typ == q.Get("IncludeItemTypes") || it["Id"] == q.Get("Ids") {
					out = append(out, it)
				}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"Items": out, "TotalRecordCount": len(out)})
	}))
	t.Cleanup(srv.Close)
	st := svc.Settings()
	st.Jellyfin.URL, st.Jellyfin.APIKey = srv.URL, "k"
	st.Paths.JellyfinMap = config.PathMap{From: lib, To: "/media"}
	if err := svc.SaveSettings(context.Background(), st); err != nil {
		t.Fatal(err)
	}
}

func TestSyncJellyfinFindsFiles(t *testing.T) {
	svc, ft := newService(t, []release.Release{rel("Heat.1995.1080p.BluRay.x264", 9, 80)})
	_, lib := withLibrary(t, svc)
	ctx := context.Background()
	p := svc.Settings().Paths
	in := func(path string) string { return "/media" + path[len(lib):] }

	heat, _ := movie(t, svc, 949, "Heat", 1995, "")
	one, two := filepath.Join(p.MoviesLibrary, "Heat (1995)/Heat 720p WEB.mkv"), filepath.Join(p.MoviesLibrary, "Heat (1995)/Heat 1080p.mkv")
	write(t, one, 500)
	write(t, two, 700)
	// Two movies with one name: the file is with one in seer, and with the
	// other in Jellyfin.
	emma, _ := movie(t, svc, 3573, "Emma", 1996, "")
	other, file := movie(t, svc, 12254, "Emma", 1996, "Emma.1996.1080p.mkv")
	sub := trimExt(file.Path) + ".nl.srt"
	write(t, sub, 10)

	show := store.Media{Type: "tv", TMDBID: 5, Title: "Show", Year: 2020}
	if err := svc.Store.UpsertMedia(ctx, &show); err != nil {
		t.Fatal(err)
	}
	for ep := 1; ep <= 2; ep++ {
		if err := svc.Store.UpsertEpisode(ctx, &store.Episode{MediaID: show.ID, Season: 1, Episode: ep}); err != nil {
			t.Fatal(err)
		}
	}
	double := filepath.Join(p.TVLibrary, "Show/Season 1/Show.S01E01E02.mkv")
	write(t, double, 900)

	tmdb := func(id string) map[string]string { return map[string]string{"Tmdb": id} }
	withJellyfin(t, svc, lib, map[string][]map[string]any{
		"Movie": {
			{"Id": "heat", "ProviderIds": tmdb("949"), "Path": in(one), "MediaSources": []map[string]string{{"Path": in(one)}, {"Path": in(two)}, {"Path": "/media/gone.mkv"}}},
			{"Id": "emma", "ProviderIds": tmdb("3573"), "Path": in(file.Path)},
		},
		"Series":  {{"Id": "show", "ProviderIds": tmdb("5")}},
		"Episode": {{"Id": "ep", "SeriesId": "show", "ParentIndexNumber": 1, "IndexNumber": 1, "IndexNumberEnd": 2, "Path": in(double)}},
	})
	for range 2 { // again changes nothing
		if _, err := svc.SyncJellyfin(ctx); err != nil {
			t.Fatal(err)
		}
	}

	files, _ := svc.Store.Files(ctx, heat.ID)
	if len(files) != 2 || files[0].Path != two || files[0].Size != 700 || files[0].Resolution != "1080p" || !files[0].Found {
		t.Fatalf("files = %+v", files)
	}
	managed, err := svc.ManagedFiles(ctx, show.ID)
	if err != nil || len(managed.Files) != 1 || len(managed.Files[0].Episodes) != 2 || len(managed.Unknown) != 0 {
		t.Fatalf("show = %+v, %v", managed, err)
	}
	if managed, err = svc.ManagedFiles(ctx, emma.ID); err != nil || len(managed.Files) != 0 || managed.Jellyfin == nil ||
		managed.Jellyfin.MediaID != other.ID || managed.Jellyfin.ID != file.ID || !managed.Jellyfin.Only {
		t.Fatalf("emma = %+v, %v", managed, err)
	}
	if f, _ := svc.Store.File(ctx, file.ID); f.MediaID != other.ID || f.Found {
		t.Fatalf("the other Emma lost its file: %+v", f)
	}

	// Deleting one version leaves the other, and it doesn't come back.
	if _, err := svc.DeleteFiles(ctx, heat.ID, DeleteFiles{Files: []int64{files[0].ID}}, "harmen"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(two); !os.IsNotExist(err) {
		t.Fatal("the file is still there")
	}
	if _, err := svc.SyncJellyfin(ctx); err != nil {
		t.Fatal(err)
	}
	if files, _ = svc.Store.Files(ctx, heat.ID); len(files) != 1 || files[0].Path != one {
		t.Fatalf("files = %+v", files)
	}

	// seer doesn't replace it by itself, also not with something better.
	st := svc.Settings()
	st.Profile.Upgrades = true
	if err := svc.SaveSettings(ctx, st); err != nil {
		t.Fatal(err)
	}
	_ = svc.Store.SetMonitored(ctx, heat.ID, true)
	svc.SearchUpgrades(ctx)
	if len(ft.added) != 0 {
		t.Fatalf("replaces a file it didn't download: %v", ft.added)
	}

	// The file of the wrong Emma can go to the right one.
	if _, err := svc.MoveFiles(ctx, other.ID, Move{Type: "movie", TMDBID: 3573, Files: []MoveFile{{ID: file.ID}}}, "harmen"); err != nil {
		t.Fatal(err)
	}
	// Both have the same folder, so the file and its subtitle stay in place.
	if files, _ = svc.Store.Files(ctx, emma.ID); len(files) != 1 || files[0].Path != file.Path {
		t.Fatalf("emma = %+v", files)
	}
	for _, p := range []string{file.Path, sub} {
		if _, err := os.Stat(p); err != nil {
			t.Fatal(err)
		}
	}
	if o, _ := svc.Store.Media(ctx, other.ID); o.HasFile {
		t.Fatal("the other Emma is still ready")
	}

	// Without a sync, looking at the files finds them; one out of reach is named.
	if err := svc.Store.DeleteFile(ctx, files[0].ID); err != nil {
		t.Fatal(err)
	}
	if managed, err = svc.ManagedFiles(ctx, emma.ID); err != nil || len(managed.Files) != 1 || managed.Jellyfin != nil {
		t.Fatalf("emma = %+v, %v", managed, err)
	}
	_ = svc.Store.DeleteFile(ctx, managed.Files[0].ID)
	if err := os.Remove(file.Path); err != nil {
		t.Fatal(err)
	}
	if managed, err = svc.ManagedFiles(ctx, emma.ID); err != nil || managed.Jellyfin == nil || managed.Jellyfin.MediaID != 0 || managed.Jellyfin.Path != file.Path {
		t.Fatalf("emma = %+v, %v", managed, err)
	}
}

func TestSubtitleSweepLeavesFoundFiles(t *testing.T) {
	svc, _ := newService(t, nil)
	svc.NewSubs = func(config.Settings) SubtitleSearcher { return &fakeSubs{} }
	withLibrary(t, svc)
	ctx := context.Background()
	m, _ := movie(t, svc, 438631, "Dune", 2021, "")
	path := filepath.Join(svc.Settings().Paths.MoviesLibrary, "Dune (2021)/Dune.2021.1080p.BluRay.mkv")
	write(t, path, 500)
	if err := svc.Store.AddFoundFile(ctx, store.File{MediaID: m.ID, Path: path, Release: "Dune.2021.1080p.BluRay"}); err != nil {
		t.Fatal(err)
	}
	st := svc.Settings()
	st.Subtitles.Enabled, st.Subtitles.Languages = true, []string{"en"}
	if err := svc.SaveSettings(ctx, st); err != nil {
		t.Fatal(err)
	}
	svc.SubtitleSweep(ctx)
	files, _ := svc.Store.Files(ctx, m.ID)
	if files[0].Subtitles["en"] != SubMissing {
		t.Fatalf("subtitles = %v", files[0].Subtitles)
	}
	if err := svc.ProcessSubtitles(ctx, files[0]); err != nil { // asked for
		t.Fatal(err)
	}
	if files, _ = svc.Store.Files(ctx, m.ID); files[0].Subtitles["en"] != SubDownloaded {
		t.Fatalf("subtitles = %v", files[0].Subtitles)
	}
}

// Jellyfin lists deleted files until it looks at the folder again.
func TestDeletedSeriesStaysDeleted(t *testing.T) {
	w := newWire(t)
	ctx, lib := context.Background(), w.svc.Settings().Paths.TVLibrary
	in := func(path string) string { return "/media" + path[len(lib):] }
	episodes := []map[string]any{}
	for i, k := range []EpisodeKey{{1, 1}, {1, 3}, {2, 1}} {
		episodes = append(episodes, map[string]any{"Id": w.paths[i], "SeriesId": "wire", "ParentIndexNumber": k.Season, "IndexNumber": k.Episode, "Path": in(w.paths[i])})
	}
	withJellyfin(t, w.svc, lib, map[string][]map[string]any{
		"Series":  {{"Id": "wire", "ProviderIds": map[string]string{"Tmdb": "1438"}, "Path": in(w.series)}},
		"Episode": episodes,
	})
	sync := func() {
		t.Helper()
		if _, err := w.svc.SyncJellyfin(ctx); err != nil {
			t.Fatal(err)
		}
	}
	sync()
	if m := mustMedia(t, w.svc, w.id); m.JellyfinID != "wire" {
		t.Fatalf("not found in Jellyfin: %+v", m)
	}
	nothing := func(when string) {
		t.Helper()
		eps, _ := w.svc.Store.Episodes(ctx, w.id)
		for _, e := range eps {
			if e.HasFile {
				t.Errorf("%s: S%02dE%02d has a file again", when, e.Season, e.Episode)
			}
		}
	}

	w.delete(t, DeleteFiles{Files: w.ids})
	m := mustMedia(t, w.svc, w.id) // the series itself stays
	if w.svc.ResolveJellyfinID(ctx, &m); m.JellyfinID != "" {
		t.Errorf("found the deleted series: %q", m.JellyfinID)
	}
	sync()
	nothing("after a sync")

	// Removed as well, it doesn't come back by itself, and is empty when added.
	if err := w.svc.Store.DeleteMedia(ctx, w.id, "harmen"); err != nil {
		t.Fatal(err)
	}
	sync()
	if _, err := w.svc.Store.MediaByTMDB(ctx, "tv", 1438); err != store.ErrNotFound {
		t.Errorf("the series came back: %v", err)
	}
	m = store.Media{Type: "tv", TMDBID: 1438, Title: "The Wire"}
	if err := w.svc.Store.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Store.UpsertEpisode(ctx, &store.Episode{MediaID: m.ID, Season: 1, Episode: 1}); err != nil {
		t.Fatal(err)
	}
	w.id = m.ID
	sync()
	nothing("added again")
	if w.svc.ResolveJellyfinID(ctx, &m); m.JellyfinID != "" {
		t.Errorf("added again with the old files: %q", m.JellyfinID)
	}
}

func TestGone(t *testing.T) {
	svc, _ := newService(t, nil)
	_, lib := withLibrary(t, svc)
	there := filepath.Join(svc.Settings().Paths.TVLibrary, "a.mkv")
	write(t, there, 1)
	missing := filepath.Join(filepath.Dir(there), "b.mkv")
	for _, c := range []struct {
		paths []string
		want  bool
	}{
		{nil, false}, {[]string{missing}, true}, {[]string{missing, there}, false}, // another version
		{[]string{filepath.Join(lib, "elsewhere.mkv")}, false}, // seer can't tell
	} {
		if got := svc.Gone(c.paths); got != c.want {
			t.Errorf("%v: %v", c.paths, got)
		}
	}
	// A library out of reach is no deleted library.
	if err := os.Rename(filepath.Dir(there), filepath.Dir(there)+"-away"); err != nil {
		t.Fatal(err)
	}
	if svc.Gone([]string{missing}) {
		t.Error("deleted while the library is away")
	}
}

func TestRemoveFromLibrary(t *testing.T) {
	svc, ft := newService(t, []release.Release{rel("Heat.1995.1080p.BluRay.x264", 9, 80), rel("Show.S01.1080p.BluRay.x264", 9, 80)})
	_, lib := withLibrary(t, svc)
	ctx := context.Background()
	p := svc.Settings().Paths
	in := func(path string) string { return "/media" + path[len(lib):] }
	film, episode := filepath.Join(p.MoviesLibrary, "Heat (1995)/Heat 1080p.mkv"), filepath.Join(p.TVLibrary, "Show/Season 1/Show.S01E01.mkv")
	write(t, film, 500)
	write(t, episode, 500)
	tmdb := func(id string) map[string]string { return map[string]string{"Tmdb": id} }
	withJellyfin(t, svc, lib, map[string][]map[string]any{
		"Movie":   {{"Id": "heat", "ProviderIds": tmdb("949"), "Path": in(film)}},
		"Series":  {{"Id": "show", "ProviderIds": tmdb("5"), "Path": in(filepath.Join(p.TVLibrary, "Show"))}},
		"Episode": {{"Id": "ep", "SeriesId": "show", "ParentIndexNumber": 1, "IndexNumber": 1, "Path": in(episode)}},
	})
	st := svc.Settings()
	st.TMDB.APIKey = "k"
	if err := svc.SaveSettings(ctx, st); err != nil {
		t.Fatal(err)
	}
	svc.TMDB().BaseURL = jsonServer(t, map[string]any{
		"/movie/949":     obj{"id": 949, "title": "Heat", "release_date": "1995-12-15"},
		"/tv/5":          obj{"id": 5, "name": "Show", "first_air_date": "2020-01-01", "seasons": list{obj{"season_number": 1}}},
		"/tv/5/season/1": tmdbSeason(1, "2020-01-01"),
	})
	sync := func() {
		t.Helper()
		if _, err := svc.SyncJellyfin(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for _, x := range []struct {
		typ  string
		id   int64
		path string
	}{{"movie", 949, film}, {"tv", 5, episode}} {
		sync()
		m, err := svc.Store.MediaByTMDB(ctx, x.typ, x.id)
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.Store.AddDownload(ctx, &store.Download{MediaID: m.ID, InfoHash: x.typ, Status: store.DownloadDownloading}); err != nil {
			t.Fatal(err)
		}
		remove := func() {
			t.Helper()
			if err := svc.RemoveFromLibrary(ctx, m.ID, "harmen"); err != nil {
				t.Fatal(err)
			}
			sync()
			if _, err := svc.Store.MediaByTMDB(ctx, x.typ, x.id); err != store.ErrNotFound {
				t.Fatalf("%s came back: %v", x.typ, err)
			}
			if !exists(x.path) {
				t.Fatalf("%s is deleted", x.path)
			}
		}
		linked := func(how string) {
			t.Helper()
			files, _ := svc.Store.Files(ctx, m.ID)
			if len(files) != 1 || files[0].Path != x.path || m.JellyfinID == "" {
				t.Errorf("%s: %+v has %+v", how, m, files)
			}
			if sum, _ := svc.Summarize(ctx, m); sum.Status != StatusAvailable {
				t.Errorf("%s: %s", how, sum.Status)
			}
		}
		remove()
		if ft.deleted[len(ft.deleted)-1] != x.typ {
			t.Errorf("the download goes on: %v", ft.deleted)
		}
		if m, err = svc.AddToLibrary(ctx, x.typ, x.id); err != nil {
			t.Fatal(err)
		}
		linked("added")
		remove()
		if m, err = svc.Request(ctx, x.typ, x.id, nil, "", Requester{ID: "h", Name: "harmen", Approved: true}); err != nil {
			t.Fatal(err)
		}
		linked("requested")
		if err := svc.SearchMedia(ctx, m.ID); err != nil || len(ft.added) != 0 {
			t.Errorf("downloads what is there: %v %v", ft.added, err)
		}
	}
}
