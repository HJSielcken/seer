package tmdb

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRecentMovieAsksOnce(t *testing.T) {
	asked, down := 0, true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"id":7,"title":"Seven Umbrellas"}`))
	}))
	defer srv.Close()
	c := New("key", "en-US", "NL")
	c.BaseURL = srv.URL
	if _, err := c.RecentMovie(context.Background(), 7); err == nil {
		t.Fatal("no error while TMDB is down")
	}
	down = false // an error is not kept
	for range 3 {
		if m, err := c.RecentMovie(context.Background(), 7); err != nil || m.Title != "Seven Umbrellas" {
			t.Fatal(m.Title, err)
		}
	}
	if asked != 2 {
		t.Errorf("asked TMDB %d times, want 2", asked)
	}
}

func TestRecentCacheStaysSmall(t *testing.T) {
	var c recentCache[int64]
	for id := range int64(recentMax + 20) {
		_, _ = c.get(id, func() (int64, error) { return id, nil })
	}
	if len(c.m) != recentMax {
		t.Errorf("keeps %d titles, want %d", len(c.m), recentMax)
	}
	if _, ok := c.m[0]; ok {
		t.Error("the oldest is still there")
	}
}
