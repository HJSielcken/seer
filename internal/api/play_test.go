package api

import (
	"testing"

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
		{"GET", "/api/cast", false, true, false},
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
