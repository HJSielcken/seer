package core

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/indexer"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

// gateIndexer answers once its gate is open.
type gateIndexer struct {
	name string
	gate chan struct{}
	rs   []release.Release
	err  error
}

func (g *gateIndexer) Name() string         { return g.name }
func (g *gateIndexer) Supports(string) bool { return true }
func (g *gateIndexer) Search(ctx context.Context, _ indexer.Query) ([]release.Release, error) {
	select {
	case <-g.gate:
		return g.rs, g.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestSearchProgress(t *testing.T) {
	svc, _ := newService(t, nil)
	good, better := rel("Heat.1995.1080p.WEB-DL.x264", 9, 20), rel("Heat.1995.1080p.BluRay.x264", 9, 80)
	good.InfoHash, better.InfoHash = "aa", "bb"
	slow := &gateIndexer{name: "slow", gate: make(chan struct{}), rs: []release.Release{better}}
	fast := &gateIndexer{name: "fast", gate: make(chan struct{}), rs: []release.Release{good}}
	down := &gateIndexer{name: "down", gate: make(chan struct{}), err: errors.New("away")}
	svc.NewIndexers = func(config.Settings) []indexer.Indexer { return []indexer.Indexer{slow, fast, down} }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := svc.SaveSettings(ctx, svc.Settings()); err != nil {
		t.Fatal(err)
	}
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Heat", Year: 1995, OriginalLanguage: "en", Runtime: 170}
	if err := svc.Store.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	var steps []SearchState
	close(fast.gate)
	last, err := svc.ManualSearch(ctx, m.ID, 0, 0, "", "", func(st SearchState) {
		steps = append(steps, st)
		switch len(steps) {
		case 1:
			close(down.gate)
		case 2:
			cancel() // someone closes the page: the search goes on
			close(slow.gate)
		}
	})
	if err != nil || len(steps) != 3 {
		t.Fatalf("%d steps, %v", len(steps), err)
	}
	for i, want := range []struct {
		waiting    []string
		found, bad int
	}{{[]string{"slow", "down"}, 1, 0}, {[]string{"slow"}, 1, 1}, {[]string{}, 2, 1}} {
		st := steps[i]
		if !slices.Equal(st.Waiting, want.waiting) || st.Waiting == nil || len(st.Releases) != want.found || len(st.Errors) != want.bad || st.Sites != 3 {
			t.Errorf("step %d: %+v", i, st)
		}
	}
	if last.Releases[0].InfoHash != "bb" || steps[0].Releases[0].InfoHash != "aa" {
		t.Errorf("order %+v", last.Releases)
	}
	for _, h := range svc.IndexerHealth() {
		if h.Name == "slow" && h.Failures != 0 {
			t.Error("a closed page counted as a failure")
		}
	}

	svc.NewIndexers = func(config.Settings) []indexer.Indexer { return nil }
	if err := svc.SaveSettings(context.Background(), svc.Settings()); err != nil {
		t.Fatal(err)
	}
	calls := 0
	if _, err := svc.ManualSearch(context.Background(), m.ID, 0, 0, "", "", func(st SearchState) { calls++ }); err != nil || calls != 1 {
		t.Errorf("without indexers: %d calls, %v", calls, err)
	}
}
