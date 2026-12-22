package core

import (
	"context"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/store"
)

func TestLibraryKnowsGenresSizeAndMissingSubtitles(t *testing.T) {
	svc, _ := newService(t, nil)
	ctx := context.Background()
	st := svc.Settings()
	st.TMDB.APIKey, st.Subtitles.Enabled, st.Subtitles.Languages = "k", true, []string{"en"}
	if err := svc.SaveSettings(ctx, st); err != nil {
		t.Fatal(err)
	}
	svc.TMDB().BaseURL = jsonServer(t, map[string]any{
		"/movie/1": map[string]any{"id": 1, "title": "Dune", "vote_average": 7.8, "genres": []any{map[string]any{"id": 878, "name": "Science Fiction"}}},
	})
	now := svc.Now()
	dune := store.Media{Type: "movie", TMDBID: 1, Title: "Dune", AddedAt: now}
	gone := store.Media{Type: "movie", TMDBID: 2, Title: "Not on TMDB", AddedAt: now.Add(-time.Hour)}
	for _, m := range []*store.Media{&dune, &gone} {
		if err := svc.Store.UpsertMedia(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	for path, subs := range map[string]map[string]string{"/a.mkv": {"en": "sidecar", "nl": "missing"}, "/b.mkv": {"en": "missing"}} {
		id := dune.ID
		if path == "/b.mkv" {
			id = gone.ID
		}
		f := store.File{MediaID: id, Path: path, Size: 5, AddedAt: now}
		if err := svc.Store.AddFile(ctx, &f); err != nil {
			t.Fatal(err)
		}
		if err := svc.Store.SetFileSubtitles(ctx, f.ID, subs); err != nil {
			t.Fatal(err)
		}
	}

	svc.FillInfo(ctx)
	lib, err := svc.Library(ctx)
	if err != nil || len(lib) != 2 {
		t.Fatalf("library = %v, %v", lib, err)
	}
	if l := lib[0]; len(l.Genres) != 1 || l.Genres[0] != "Science Fiction" || l.Rating != 7.8 || l.Size != 5 || l.MissingSubtitles {
		t.Errorf("Dune = %+v", l)
	}
	// Dutch is not asked for, English is.
	if l := lib[1]; len(l.Genres) != 0 || !l.MissingSubtitles {
		t.Errorf("not on TMDB = %+v", l)
	}

	due := func(after time.Duration) (ids []int64) {
		at := now.Add(after)
		list, err := svc.Store.MediaDueInfo(ctx, at.AddDate(0, 0, -30), at.AddDate(0, 0, -1), 10)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range list {
			ids = append(ids, m.ID)
		}
		return ids
	}
	if d := due(time.Hour); len(d) != 0 {
		t.Errorf("due after an hour: %v", d)
	}
	if d := due(25 * time.Hour); len(d) != 1 || d[0] != gone.ID {
		t.Errorf("due after a day: %v, want only the failed one", d)
	}
	if d := due(31 * 24 * time.Hour); len(d) != 2 {
		t.Errorf("due after a month: %v", d)
	}
	// A failed refresh keeps what was known, and a removed title takes its info along.
	if err := svc.Store.SaveMediaInfo(ctx, dune.ID, store.MediaInfo{}, false, now); err != nil {
		t.Fatal(err)
	}
	if i, _ := svc.Store.MediaInfos(ctx); i[dune.ID].Rating != 7.8 {
		t.Errorf("after a failed refresh: %+v", i[dune.ID])
	}
	if err := svc.Store.DeleteMedia(ctx, dune.ID, "harmen"); err != nil {
		t.Fatal(err)
	}
	if i, _ := svc.Store.MediaInfos(ctx); len(i) != 1 {
		t.Errorf("info after removing: %+v", i)
	}
}
