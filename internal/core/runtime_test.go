package core

import (
	"context"
	"testing"

	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

func TestTVRuntime(t *testing.T) {
	eps := []store.Episode{{Season: 0, Episode: 1, Runtime: 5}, {Season: 1, Episode: 1, Runtime: 60}, {Season: 1, Episode: 2, Runtime: 40},
		{Season: 1, Episode: 3}, {Season: 2, Episode: 1}, {Season: 2, Episode: 2}}
	for _, c := range []struct{ season, episode, want int }{
		{1, 1, 60}, {1, 3, 50}, {1, 0, 150}, {2, 1, 50}, {2, 0, 100}, {0, 1, 5}, {3, 0, 0}, {3, 1, 50},
	} {
		if got := tvRuntime(eps, c.season, c.episode); got != c.want {
			t.Errorf("season %d episode %d: %d minutes, want %d", c.season, c.episode, got, c.want)
		}
	}
	if got := tvRuntime(nil, 1, 1); got != release.EpisodeRuntime {
		t.Errorf("nothing known: %d", got)
	}
}

// A movie from before seer kept running times gets its own from TMDB.
func TestSearchLearnsRuntime(t *testing.T) {
	svc, ft := newService(t, []release.Release{rel("Dune.2021.1080p.BluRay.x264", 45, 80), rel("Dune.2021.1080p.WEB-DL.x264", 20, 5)})
	ctx := context.Background()
	st := svc.Settings()
	st.TMDB.APIKey = "k"
	if err := svc.SaveSettings(ctx, st); err != nil {
		t.Fatal(err)
	}
	svc.TMDB().BaseURL = jsonServer(t, map[string]any{"/movie/1": map[string]any{"id": 1, "runtime": 60, "original_language": "en"}})
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Dune", Year: 2021, ReleaseDate: "2021-09-15", Monitored: true}
	if err := svc.Store.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	if err := svc.SearchMedia(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if got := mustMedia(t, svc, m.ID); got.Runtime != 60 {
		t.Errorf("runtime = %d", got.Runtime)
	}
	if len(ft.added) != 1 || ft.added[0] != "magnet:Dune.2021.1080p.WEB-DL.x264" {
		t.Errorf("added = %v", ft.added)
	}
}
