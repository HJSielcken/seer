package core

import (
	"context"
	"slices"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/indexer"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

// titleIndexer finds releases only by one title, and keeps what was asked.
type titleIndexer struct {
	fakeIndexer
	title string
	asked []indexer.Query
}

func (x *titleIndexer) Search(ctx context.Context, q indexer.Query) ([]release.Release, error) {
	x.asked = append(x.asked, q)
	if q.Title != x.title {
		return nil, nil
	}
	return x.fakeIndexer.Search(ctx, q)
}

func TestAlternativeTitles(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t, nil)
	ix := &titleIndexer{title: "Edge of Tomorrow", fakeIndexer: fakeIndexer{rs: []release.Release{rel("Edge.of.Tomorrow.2014.1080p.BluRay.x264", 9, 80)}}}
	svc.NewIndexers = func(config.Settings) []indexer.Indexer { return []indexer.Indexer{ix} }
	set := svc.Settings()
	set.TMDB.APIKey = "k"
	if err := svc.SaveSettings(ctx, set); err != nil {
		t.Fatal(err)
	}
	title := func(country, name string) map[string]any { return map[string]any{"iso_3166_1": country, "title": name} }
	svc.TMDB().BaseURL = jsonServer(t, map[string]any{"/movie/1": map[string]any{"origin_country": []string{"KR"}, "alternative_titles": map[string]any{"titles": []any{
		title("GB", "Edge of Tomorrow"), title("US", "All You Need Is Kill"), title("DE", "Der Morgen"), title("US", "Live, Die, Repeat"), title("US", "Taken"),
		title("KR", "Naeil"), title("KR", "내일"), title("NZ", "Edge-of-Tomorrow"),
	}}}})
	m := store.Media{Type: "movie", TMDBID: 1, IMDBID: "tt1", Title: "Live Die Repeat", Year: 2014, OriginalLanguage: "en", Runtime: 113}
	taken := store.Media{Type: "movie", TMDBID: 2, Title: "Taken", Year: 2014}
	for _, x := range []*store.Media{&m, &taken} {
		if err := svc.Store.UpsertMedia(ctx, x); err != nil {
			t.Fatal(err)
		}
	}
	if st, err := svc.ManualSearch(ctx, m.ID, 0, 0, "", "", nil); err != nil || len(st.Releases) != 0 {
		t.Fatalf("%v %v", st, err)
	}
	if got, err := svc.SearchTitles(ctx, m.ID); err != nil || !slices.Equal(got, []string{"All You Need Is Kill", "Naeil", "Edge of Tomorrow"}) {
		t.Errorf("titles %q %v", got, err)
	}
	st, err := svc.ManualSearch(ctx, m.ID, 0, 0, "", "Edge of Tomorrow", nil)
	if err != nil || len(st.Releases) != 1 || !st.Releases[0].Accepted() {
		t.Errorf("%+v %v", st, err)
	}
	if q := ix.asked[len(ix.asked)-1]; q.IMDBID != "" || q.Year != 2014 {
		t.Errorf("asked %+v", q)
	}
	// Only titles that TMDB has are searched with.
	_, _ = svc.ManualSearch(ctx, m.ID, 0, 0, "", "Something else", nil)
	if q := ix.asked[len(ix.asked)-1]; q.Title != m.Title {
		t.Errorf("asked %+v", q)
	}
}
