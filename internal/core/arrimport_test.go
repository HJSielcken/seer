package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

type obj = map[string]any
type list = []any

// jsonServer answers GET requests by path, or path?query when listed so.
func jsonServer(t *testing.T, routes map[string]any) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("%s %s: only reading is allowed", r.Method, r.URL)
		}
		body, ok := routes[r.URL.Path+"?"+r.URL.RawQuery]
		if !ok {
			body, ok = routes[r.URL.Path]
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func profile(id int, name string, res int) obj {
	return obj{"id": id, "name": name, "items": list{
		obj{"quality": obj{"name": "WEBDL-other", "resolution": 720}, "allowed": false},
		obj{"quality": obj{"name": "WEBDL", "resolution": res}, "allowed": true}}}
}

func arrEpisode(season, ep int, air string, monitored bool, file int) obj {
	return obj{"seasonNumber": season, "episodeNumber": ep, "airDateUtc": air + "T20:00:00Z", "monitored": monitored,
		"hasFile": file > 0, "episodeFileId": file}
}

func tmdbSeason(n int, airDates ...string) obj {
	eps := list{}
	for i, d := range airDates {
		eps = append(eps, obj{"season_number": n, "episode_number": i + 1, "name": "Episode", "air_date": d})
	}
	return obj{"season_number": n, "episodes": eps}
}

const badHash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// arrSetup is a small library in Sonarr and Radarr, seen from a day in
// December 2026. Sonarr has its files under /tv, seer under a temp folder.
func arrSetup(t *testing.T, rs []release.Release) (*Service, *fakeTorrent, ArrSource, ArrSource) {
	t.Helper()
	svc, ft := newService(t, rs)
	dir := t.TempDir()
	st := svc.Settings()
	st.TMDB.APIKey = "k"
	st.Paths.TVLibrary = filepath.Join(dir, "Series")
	st.Paths.MoviesLibrary = filepath.Join(dir, "Movies")
	if err := svc.SaveSettings(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"Series/Severance/Season 1/e1.mkv", "Movies/Dune (2021)/Dune.mkv"} {
		p = filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("video"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	svc.TMDB().BaseURL = jsonServer(t, map[string]any{
		"/find/371980": obj{"tv_results": list{obj{"id": 95396}}},
		"/find/999":    obj{},
		"/tv/95396": obj{"id": 95396, "name": "Severance", "first_air_date": "2022-02-18", "seasons": list{
			obj{"season_number": 1}, obj{"season_number": 2}}},
		// Episode 4 is old and not in Sonarr; season 2 episode 2 is new.
		"/tv/95396/season/1": tmdbSeason(1, "2022-02-18", "2022-02-25", "2022-03-04", "2022-03-11"),
		"/tv/95396/season/2": tmdbSeason(2, "2027-01-08", "2027-01-15"),
		"/tv/1399":           obj{"id": 1399, "name": "Old Show", "first_air_date": "2011-04-17", "seasons": list{obj{"season_number": 1}}},
		"/tv/1399/season/1":  tmdbSeason(1, "2011-04-17"),
		"/movie/438631":      obj{"id": 438631, "title": "Dune", "release_date": "2021-09-15"},
		"/movie/27205":       obj{"id": 27205, "title": "Inception", "release_date": "2010-07-15"},
		"/movie/5000":        obj{"id": 5000, "title": "Next Year", "release_date": "2027-06-01"},
	})
	sonarr := jsonServer(t, map[string]any{
		"/api/v3/system/status":  obj{"appName": "Sonarr", "version": "4.0"},
		"/api/v3/qualityprofile": list{profile(4, "HD-1080p", 1080), profile(5, "Ultra-HD", 2160), profile(6, "Unused", 720)},
		"/api/v3/series": list{
			// An older Sonarr gives no TMDB id.
			obj{"id": 1, "title": "Severance", "year": 2022, "tvdbId": 371980, "monitored": true, "qualityProfileId": 5,
				"rootFolderPath": "/tv/", "seasons": list{obj{"seasonNumber": 1, "monitored": true}, obj{"seasonNumber": 2, "monitored": true}}},
			obj{"id": 2, "title": "Old Show", "year": 2011, "tmdbId": 1399, "monitored": false, "qualityProfileId": 4, "rootFolderPath": "/tv"},
			obj{"id": 3, "title": "Unknown", "tvdbId": 999, "monitored": true, "qualityProfileId": 4},
		},
		"/api/v3/episode?seriesId=1": list{
			arrEpisode(1, 1, "2022-02-18", true, 11), arrEpisode(1, 2, "2022-02-25", true, 0),
			arrEpisode(1, 3, "2022-03-04", false, 0), arrEpisode(2, 1, "2027-01-08", true, 0),
			arrEpisode(9, 1, "2022-04-01", true, 12)},
		"/api/v3/episode?seriesId=2": list{arrEpisode(1, 1, "2011-04-17", true, 0)},
		"/api/v3/episode?seriesId=3": list{},
		"/api/v3/episodefile": list{
			obj{"id": 11, "path": "/tv/Severance/Season 1/e1.mkv", "size": 5, "sceneName": "Severance.S01E01.2160p.WEB",
				"quality": obj{"quality": obj{"resolution": 2160}}},
			obj{"id": 12, "path": "/tv/Severance/Season 9/gone.mkv", "size": 5}},
		"/api/v3/blocklist": obj{"totalRecords": 2, "records": list{
			obj{"seriesId": 1, "sourceTitle": "Severance.S01E02.2160p.BAD", "protocol": "torrent", "message": "stalled"},
			obj{"seriesId": 1, "sourceTitle": "Severance.S01E02.2160p.NOHASH", "protocol": "torrent"}}},
		"/api/v3/history": obj{"totalRecords": 1, "records": list{
			obj{"seriesId": 1, "sourceTitle": "Severance.S01E02.2160p.BAD", "downloadId": strings.ToUpper(badHash)}}},
	})
	radarr := jsonServer(t, map[string]any{
		"/api/v3/system/status":  obj{"appName": "Radarr", "version": "5.0"},
		"/api/v3/qualityprofile": list{profile(5, "Ultra-HD", 2160)},
		"/api/v3/movie": list{
			obj{"id": 1, "title": "Dune", "year": 2021, "tmdbId": 438631, "monitored": true, "hasFile": true, "isAvailable": true,
				"qualityProfileId": 5, "rootFolderPath": "/films", "movieFile": obj{"id": 1, "path": "/films/Dune (2021)/Dune.mkv", "size": 5}},
			obj{"id": 2, "title": "Inception", "year": 2010, "tmdbId": 27205, "monitored": true, "isAvailable": true, "qualityProfileId": 5},
			obj{"id": 3, "title": "Next Year", "year": 2027, "tmdbId": 5000, "monitored": true, "qualityProfileId": 5},
		},
		"/api/v3/blocklist": obj{"totalRecords": 0, "records": list{}},
	})
	return svc, ft, ArrSource{sonarr, "k"}, ArrSource{radarr, "k"}
}

func runImport(t *testing.T, svc *Service, id string, q map[string][]string) ArrStatus {
	t.Helper()
	if err := svc.StartArrImport(context.Background(), id, q, Requester{ID: "u1", Name: "harmen", Approved: true}); err != nil {
		t.Fatal(err)
	}
	for range 500 {
		if st := svc.ArrStatus(); st.Finished {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("import did not finish")
	return ArrStatus{}
}

func TestArrPreviewWritesNothing(t *testing.T) {
	svc, _, sonarr, radarr := arrSetup(t, nil)
	ctx := context.Background()
	p, err := svc.PreviewArr(ctx, sonarr, radarr)
	if err != nil {
		t.Fatal(err)
	}
	tv, mv := p.Apps[0], p.Apps[1]
	if tv.Titles != 2 || tv.Monitored != 1 || tv.Missing != 1 || tv.Files != 2 || tv.FilesFound != 1 ||
		tv.Blocked != 2 || tv.BlockedByName != 1 || !slices.Equal(tv.NotFound, []string{"Unknown"}) {
		t.Errorf("sonarr = %+v", tv)
	}
	if mv.Titles != 3 || mv.Missing != 1 || mv.Upcoming != 1 || mv.FilesFound != 1 {
		t.Errorf("radarr = %+v", mv)
	}
	if len(tv.Profiles) != 2 || !slices.Equal(tv.Profiles[0].Suggested, []string{"1080p"}) || !slices.Equal(tv.Profiles[1].Suggested, []string{"2160p"}) {
		t.Errorf("profiles = %+v", tv.Profiles)
	}
	if lib, _ := svc.Store.ListMedia(ctx); len(lib) != 0 {
		t.Errorf("preview added %d titles", len(lib))
	}
	if b, _ := svc.Store.Blocked(ctx, badHash); b {
		t.Error("preview blocked a release")
	}
}

func TestArrImport(t *testing.T) {
	good := release.Release{Title: "Severance.S01E02.2160p.WEB-DL.GOOD", InfoHash: "good", Magnet: "magnet:good", Size: 3 << 30, Seeders: 5}
	hd, bad, noHash := good, good, good
	hd.Title, hd.InfoHash, hd.Magnet, hd.Seeders = "Severance.S01E02.1080p.WEB-DL", "hd", "magnet:hd", 900
	bad.Title, bad.InfoHash, bad.Seeders = "Severance.S01E02.2160p.Renamed", strings.ToUpper(badHash), 900
	noHash.Title, noHash.InfoHash, noHash.Seeders = "Severance S01E02 2160p NOHASH", "other", 900
	svc, ft, sonarr, radarr := arrSetup(t, []release.Release{good, hd, bad, noHash})
	ctx := context.Background()
	p, err := svc.PreviewArr(ctx, sonarr, radarr)
	if err != nil {
		t.Fatal(err)
	}
	st := runImport(t, svc, p.ID, map[string][]string{"radarr:5": {"2160p", "1080p"}})
	if st.Error != "" || st.Series != 2 || st.Movies != 3 || st.Files != 2 || st.Requests != 3 || st.Blocked != 2 {
		t.Errorf("status = %+v", st)
	}
	if len(st.Problems) != 1 || !strings.HasPrefix(st.Problems[0].Reason, "1 episode with a file left out") {
		t.Errorf("problems = %+v", st.Problems)
	}

	show, err := svc.Store.MediaByTMDB(ctx, "tv", 95396)
	if err != nil || !show.Monitored || !slices.Equal(show.Resolutions, []string{"2160p"}) {
		t.Fatalf("show = %+v, %v", show, err)
	}
	eps, _ := svc.Store.Episodes(ctx, show.ID)
	var got []string
	for _, e := range eps {
		s := epLabel(&e.Season, []int{e.Episode})[:6]
		if e.Monitored {
			s += "+"
		}
		if e.HasFile {
			s += "file"
		}
		got = append(got, s)
	}
	// S01E04 is old and unknown to Sonarr, S02E02 is announced since.
	if want := "S01E01+file S01E02+ S01E03 S01E04 S02E01+ S02E02+"; strings.Join(got, " ") != want {
		t.Errorf("episodes = %v, want %s", got, want)
	}
	files, _ := svc.Store.Files(ctx, show.ID)
	if len(files) != 1 || files[0].Release != "Severance.S01E01.2160p.WEB" || files[0].Resolution != "2160p" || *files[0].Episode != 1 {
		t.Errorf("files = %+v", files)
	}
	if old, _ := svc.Store.MediaByTMDB(ctx, "tv", 1399); old.Monitored || !slices.Equal(old.Resolutions, []string{"1080p"}) {
		t.Errorf("unmonitored show = %+v", old)
	}
	dune, _ := svc.Store.MediaByTMDB(ctx, "movie", 438631)
	if !dune.HasFile || !dune.Monitored || !slices.Equal(dune.Resolutions, []string{"2160p", "1080p"}) {
		t.Errorf("dune = %+v", dune)
	}
	reqs, _ := svc.Store.Requests(ctx, "u1", store.RequestApproved, 0)
	if len(reqs) != 3 {
		t.Errorf("requests = %+v", reqs)
	}

	// The wanted episode is searched in its own quality, without the blocked
	// releases.
	if err := svc.SearchMedia(ctx, show.ID); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ft.added, []string{"magnet:good"}) {
		t.Errorf("added = %v", ft.added)
	}

	// A preview is imported once, and importing again changes nothing.
	if err := svc.StartArrImport(ctx, p.ID, nil, Requester{}); !errors.Is(err, ErrArrExpired) {
		t.Errorf("second start: %v", err)
	}
	if p, err = svc.PreviewArr(ctx, sonarr, radarr); err != nil || p.Apps[0].Known != 2 {
		t.Fatalf("preview = %+v, %v", p, err)
	}
	if st = runImport(t, svc, p.ID, nil); st.Files+st.Requests+st.Blocked != 0 || st.Series != 2 {
		t.Errorf("second import = %+v", st)
	}
}

func TestArrImportKeepsWhatWasRequested(t *testing.T) {
	svc, _, sonarr, _ := arrSetup(t, nil)
	ctx := context.Background()
	if _, err := svc.RequestShow(ctx, 1399, []int{1}, "someone"); err != nil {
		t.Fatal(err)
	}
	p, err := svc.PreviewArr(ctx, sonarr, ArrSource{})
	if err != nil {
		t.Fatal(err)
	}
	runImport(t, svc, p.ID, nil)
	if m, _ := svc.Store.MediaByTMDB(ctx, "tv", 1399); !m.Monitored {
		t.Error("a requested series was unmonitored")
	}
}

func TestArrPreviewNeedsURLAndKey(t *testing.T) {
	svc, _, sonarr, _ := arrSetup(t, nil)
	for _, in := range [][2]ArrSource{{}, {sonarr, {URL: "http://radarr"}}} {
		if _, err := svc.PreviewArr(context.Background(), in[0], in[1]); !errors.Is(err, ErrArrInput) {
			t.Errorf("%+v: %v", in, err)
		}
	}
}
