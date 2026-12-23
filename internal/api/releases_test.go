package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/indexer"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

type slowIndexer struct {
	mcpIndexer
	gate chan struct{}
}

func (slowIndexer) Name() string { return "slow" }
func (s slowIndexer) Search(ctx context.Context, q indexer.Query) ([]release.Release, error) {
	select {
	case <-s.gate:
	case <-ctx.Done():
	}
	return nil, ctx.Err()
}

// The first site's results are there before the slow one has answered.
func TestReleasesInParts(t *testing.T) {
	m := newMCP(t)
	slow := slowIndexer{gate: make(chan struct{})}
	m.svc.NewIndexers = func(config.Settings) []indexer.Indexer { return []indexer.Indexer{mcpIndexer{}, slow} }
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := m.svc.SaveSettings(ctx, m.svc.Settings()); err != nil {
		t.Fatal(err)
	}
	media := store.Media{Type: "movie", TMDBID: 348, Title: "Alien", Year: 1979, OriginalLanguage: "en", Runtime: 117}
	if err := m.svc.Store.UpsertMedia(ctx, &media); err != nil {
		t.Fatal(err)
	}
	get := func(id int64) *http.Response {
		req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/api/media/%d/releases", m.url, id), nil)
		req.SetBasicAuth("admin", "fallback")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}
	resp := get(media.ID)
	lines := bufio.NewScanner(resp.Body)
	lines.Buffer(nil, 1<<20)
	for i, waiting := range []int{1, 0} {
		var got struct {
			Releases []release.Scored
			Waiting  []string
			Sites    int
			Current  *int
		}
		if !lines.Scan() {
			t.Fatalf("no line %d: %v", i, lines.Err())
		}
		if err := json.Unmarshal(lines.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Waiting) != waiting || len(got.Releases) != 2 || got.Sites != 2 || got.Current == nil {
			t.Errorf("line %d: %s", i, lines.Text())
		}
		if i == 0 {
			close(slow.gate)
		}
	}
	if lines.Scan() {
		t.Errorf("more: %s", lines.Text())
	}
	if resp := get(999); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown title: %d", resp.StatusCode)
	}
}
