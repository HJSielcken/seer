package core

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/store"
)

// A title page is loaded every few seconds and after every button press. It
// must not wait for Jellyfin each time a title isn't there yet.
func TestJellyfinIsNotAskedOnEveryPageLoad(t *testing.T) {
	var asked atomic.Int32
	jf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		io.WriteString(w, `{"Items":[]}`)
	}))
	defer jf.Close()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	s := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	cfg := config.Default()
	cfg.Jellyfin = config.Jellyfin{URL: jf.URL, APIKey: "k"}
	if err := s.SaveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	before := asked.Load()
	for range 3 {
		s.ResolveJellyfinID(ctx, &store.Media{ID: 1, Type: "tv", TMDBID: 5})
	}
	if n := asked.Load() - before; n != 1 {
		t.Errorf("Jellyfin was asked %d times for one title, want 1", n)
	}
	s.ResolveJellyfinID(ctx, &store.Media{ID: 2, Type: "tv", TMDBID: 6})
	if n := asked.Load() - before; n != 2 {
		t.Errorf("another title: asked %d times in total, want 2", n)
	}
}
