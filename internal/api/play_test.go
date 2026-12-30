package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/HJSielcken/seer/internal/play"
	"github.com/HJSielcken/seer/internal/store"
)

func TestPlayPermissions(t *testing.T) {
	watch, cast, none := store.User{Permissions: []string{store.PermWatch}}, store.User{Permissions: []string{store.PermCast}}, store.User{}
	for _, x := range []struct {
		method, path      string
		watch, cast, none bool
	}{
		{"GET", "/api/play/info/1", true, true, true}, // which is empty without either
		{"PUT", "/api/play/style", true, true, true},
		{"POST", "/api/play", true, false, false},
		{"POST", "/api/play/x/delay", true, false, false},
		{"POST", "/api/play/x/subtitles", true, false, false},
		{"GET", "/api/play/continue", true, false, false},
		{"PUT", "/api/play/watched", true, false, false},
		{"GET", "/api/favorites", true, true, true},
		{"PUT", "/api/favorites/1", true, true, true},
		{"GET", "/api/play/x/video.mp4", true, false, false},
		{"GET", "/api/cast", true, true, true}, // which looks itself
		{"POST", "/api/cast", false, true, false},
		{"POST", "/api/cast/screen:x/stop", true, false, false},
		{"GET", "/api/play/orders/x", true, false, false},
		{"POST", "/api/cast/tv/stop", false, true, false},
		{"GET", "/api/cast/links/x", false, true, false},
		{"POST", "/api/tv/app", true, false, false},
		{"POST", "/api/tv/play", true, false, false},
		{"GET", "/api/tv/links/x", true, false, false},
		{"GET", "/api/playing", false, false, false},
		{"DELETE", "/api/playing/x", false, false, false},
	} {
		perm := permFor(x.method, x.path)
		for _, u := range []struct {
			name string
			user store.User
			want bool
		}{{"watch", watch, x.watch}, {"cast", cast, x.cast}, {"none", none, x.none}} {
			if got := perm == "" || u.user.Can(perm); got != u.want {
				t.Errorf("%s %s with %s: %v", x.method, x.path, u.name, got)
			}
		}
	}
}

// Two routes that both fit an address make the server stop as it starts.
func TestPlayRoutes(t *testing.T) {
	mux := http.NewServeMux()
	(&Server{Play: &play.Player{}}).playRoutes(mux)
	for path, want := range map[string]string{
		"/api/play/orders/x":    "GET /api/play/orders/{id}",
		"/api/play/info/1":      "GET /api/play/info/{id}",
		"/api/play/x/video.mp4": "GET /api/play/{id}/{part...}",
	} {
		if _, got := mux.Handler(httptest.NewRequest("GET", path, nil)); got != want {
			t.Errorf("%s goes to %q", path, got)
		}
	}
}
