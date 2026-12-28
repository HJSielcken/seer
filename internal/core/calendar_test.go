package core

import (
	"context"
	"testing"

	"github.com/HJSielcken/seer/internal/store"
)

// Today is 21 December 2026, see newService.
func TestReleaseDatesSayWhenSearchingStarts(t *testing.T) {
	dates := func(typ int, date string) obj {
		return obj{"iso_3166_1": "US", "release_dates": list{obj{"type": typ, "release_date": date + "T00:00:00.000Z"}}}
	}
	svc, _ := newService(t, nil)
	st := svc.Settings()
	st.TMDB.APIKey = "k"
	if err := svc.SaveSettings(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	svc.TMDB().BaseURL = jsonServer(t, map[string]any{
		"/movie/1": obj{"id": 1},
		"/movie/2": obj{"id": 2, "release_dates": obj{"results": list{dates(4, "2027-02-10"), dates(4, "2027-02-02"), dates(5, "2027-03-01")}}},
		"/movie/3": obj{"id": 3, "release_dates": obj{"results": list{dates(5, "2026-12-01")}}},
	})
	for _, c := range []struct {
		name, cinema string
		tmdb         int64
		want         ReleaseDates
	}{
		{"no home date yet", "2026-12-25", 1, ReleaseDates{Cinema: "2026-12-25", SearchFrom: "2027-03-25", Estimated: true}},
		{"digital before disc", "2026-12-25", 2, ReleaseDates{Cinema: "2026-12-25", Digital: "2027-02-02", Physical: "2027-03-01", SearchFrom: "2027-02-02"}},
		{"disc is out", "2026-10-01", 3, ReleaseDates{Cinema: "2026-10-01", Physical: "2026-12-01"}},
		{"old movie", "2010-07-15", 1, ReleaseDates{Cinema: "2010-07-15"}},
	} {
		if got := svc.ReleaseDates(context.Background(), store.Media{Type: "movie", TMDBID: c.tmdb, ReleaseDate: c.cinema}); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
	// Without waiting for the digital release, the cinema date counts.
	st.Profile.WaitForDigital = false
	base := svc.TMDB().BaseURL
	if err := svc.SaveSettings(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	svc.TMDB().BaseURL = base
	if got := svc.ReleaseDates(context.Background(), store.Media{Type: "movie", TMDBID: 1, ReleaseDate: "2026-12-25"}); got.SearchFrom != "2026-12-25" || got.Estimated {
		t.Errorf("not waiting: %+v", got)
	}
}

func TestCalendarSaysWhatYouHaveItIn(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t, nil)
	movie := store.Media{Type: "movie", TMDBID: 1, Title: "Digger", ReleaseDate: "2010-07-15"}
	show := store.Media{Type: "tv", TMDBID: 2, Title: "Show"}
	for _, m := range []*store.Media{&movie, &show} {
		if err := svc.Store.UpsertMedia(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.Store.SetMediaFile(ctx, movie.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	season, day := 1, "2010-07-16"
	add := func(mediaID int64, season, episode *int, path, resolution string) {
		t.Helper()
		if err := svc.Store.AddFile(ctx, &store.File{MediaID: mediaID, Season: season, Episode: episode, Path: path, Resolution: resolution}); err != nil {
			t.Fatal(err)
		}
	}
	add(movie.ID, nil, nil, "/m.mkv", "1080p")
	for ep, resolution := range map[int]string{1: "1080p", 2: "720p"} {
		date := day
		if ep == 2 {
			date = "2010-07-17"
		}
		if err := svc.Store.UpsertEpisode(ctx, &store.Episode{MediaID: show.ID, Season: season, Episode: ep, AirDate: date}); err != nil {
			t.Fatal(err)
		}
		if err := svc.Store.SetEpisodeFile(ctx, show.ID, season, ep, true); err != nil {
			t.Fatal(err)
		}
		add(show.ID, &season, &ep, "/"+resolution+".mkv", resolution)
	}
	got, err := svc.Calendar(ctx, "2010-07-15", "2010-07-17")
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]string{}
	for _, e := range got {
		have[e.Date] = e.Resolution
	}
	if len(got) != 3 || have["2010-07-15"] != "1080p" || have[day] != "1080p" || have["2010-07-17"] != "720p" {
		t.Errorf("got %+v", got)
	}
}
