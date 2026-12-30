package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/HJSielcken/seer/internal/play"
	"github.com/HJSielcken/seer/internal/store"
)

func TestStreamPermission(t *testing.T) {
	stream, watch := store.User{Permissions: []string{store.PermStream}}, store.User{Permissions: []string{store.PermWatch, store.PermCast}}
	for _, x := range [][2]string{
		{"GET", "/api/streams/search"}, {"POST", "/api/streams"}, {"GET", "/api/streams/x"}, {"GET", "/api/streams/x/subtitles/en"}, {"POST", "/api/streams/x/subtitles/en"}, {"POST", "/api/streams/x/subtitles/en/upload"}, {"DELETE", "/api/streams/x"},
		{"GET", "/api/streams/x/subtitle"}, {"POST", "/api/streams/x/subtitle/clean"}, {"POST", "/api/streams/x/subtitle/restore"},
	} {
		perm := permFor(x[0], x[1])
		if !stream.Can(perm) || watch.Can(perm) {
			t.Errorf("%s %s asks for %q", x[0], x[1], perm)
		}
	}
}

func TestStreamRoutes(t *testing.T) {
	mux := http.NewServeMux()
	s := &Server{Play: &play.Player{}}
	s.playRoutes(mux)
	if _, got := mux.Handler(httptest.NewRequest("GET", "/api/streams/search", nil)); got != "GET /api/streams/search" {
		t.Errorf("search goes to %q", got)
	}
	// Without an engine, and after a restart, a stream is gone.
	for method, want := range map[string]int{"GET": http.StatusNotFound, "DELETE": http.StatusNoContent} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, "/api/streams/x", nil))
		if w.Code != want {
			t.Errorf("%s: %d %s", method, w.Code, w.Body)
		}
	}
}
