package core

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/HJSielcken/seer/internal/store"
)

func TestRecommend(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t, nil)
	cfg := svc.Settings()
	cfg.TMDB.APIKey = "k"
	if err := svc.SaveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	hits := func(typ string, ids ...int) obj {
		l := list{}
		for _, id := range ids {
			l = append(l, obj{"id": id, "media_type": typ, "title": fmt.Sprint(id), "name": fmt.Sprint(id), "poster_path": "/p.jpg"})
		}
		return obj{"results": l}
	}
	svc.TMDB().BaseURL = jsonServer(t, map[string]any{
		// 2 is in the library, 90 was withdrawn, 15 is in two lists.
		"/movie/1/recommendations": hits("movie", 2, 10, 11, 90, 12, 15),
		"/movie/2/recommendations": hits("movie", 20, 15, 21, 22),
		"/tv/1/recommendations":    hits("tv", 10),
		"/trending/tv/week":        hits("tv", 1, 30, 31),
		"/trending/movie/week":     hits("movie", 1, 41),
		"/trending/all/week":       hits("movie", 1, 40),
	})
	ids := func(user, typ string) (out []int64, personal bool) {
		t.Helper()
		rs, personal, err := svc.Recommend(ctx, user, typ)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rs {
			out = append(out, r.TMDBID)
		}
		return out, personal
	}

	if got, personal := ids("u1", ""); personal || !slices.Equal(got, []int64{1, 40}) {
		t.Errorf("empty library: %v, personal %v", got, personal)
	}

	var media []store.Media
	for _, m := range []store.Media{{Type: "movie", TMDBID: 1}, {Type: "movie", TMDBID: 2}, {Type: "tv", TMDBID: 1}, {Type: "movie", TMDBID: 3}} {
		if err := svc.Store.UpsertMedia(ctx, &m); err != nil {
			t.Fatal(err)
		}
		media = append(media, m)
	}
	gone := store.Media{Type: "movie", TMDBID: 90}
	if err := svc.Store.UpsertMedia(ctx, &gone); err != nil {
		t.Fatal(err)
	}
	for _, r := range []store.Request{
		{MediaID: media[0].ID, UserID: "u1"},
		{MediaID: gone.ID, UserID: "u1", Status: store.RequestWithdrawn},
	} {
		if err := svc.Store.AddRequest(ctx, &r); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.Store.DeleteMedia(ctx, gone.ID, "u1"); err != nil {
		t.Fatal(err)
	}

	// Movie 3 is unknown to TMDB, which only leaves its own list out.
	got, personal := ids("u1", "movie")
	if !personal || got[0] != 15 {
		t.Errorf("movies: %v, personal %v, want 15 first", got, personal)
	}
	slices.Sort(got)
	if want := []int64{10, 11, 12, 15, 20, 21, 22}; !slices.Equal(got, want) {
		t.Errorf("movies: %v, want %v", got, want)
	}
	// A movie and a series with the same id are two titles.
	if got, _ := ids("u1", ""); len(got) != 8 {
		t.Errorf("everything: %v", got)
	}
	// One recommended series is too few.
	if got, personal := ids("u1", "tv"); personal || !slices.Equal(got, []int64{30, 31}) {
		t.Errorf("series: %v, personal %v", got, personal)
	}

	// What somebody hid is not suggested, and suggests nothing: without movie 1
	// too little is left. Others notice nothing of it.
	for _, h := range []store.HiddenTitle{{Type: "movie", TMDBID: 1}, {Type: "tv", TMDBID: 30}} {
		if err := svc.Store.HideTitle(ctx, "u1", h); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := ids("u1", "movie"); !slices.Equal(got, []int64{41}) {
		t.Errorf("movies after hiding one: %v", got)
	}
	if got, _ := ids("u1", "tv"); !slices.Equal(got, []int64{31}) {
		t.Errorf("series after hiding one: %v", got)
	}
	if got, _ := ids("u2", "tv"); !slices.Equal(got, []int64{30, 31}) {
		t.Errorf("series of somebody else: %v", got)
	}
}
