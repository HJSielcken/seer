package api

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/HJSielcken/seer/internal/store"
)

func TestManageFilesNeedsPermission(t *testing.T) {
	srv := newTestServer(t)
	st, ctx := svcOf(t, srv).Store, context.Background()
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Dune", HasFile: true}
	if err := st.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	f := store.File{MediaID: m.ID, Path: filepath.Join(t.TempDir(), "Dune.mkv")}
	if err := os.WriteFile(f.Path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := st.AddFile(ctx, &f); err != nil {
		t.Fatal(err)
	}
	admin, kid := client(), client()
	do(t, admin, "POST", srv.URL+"/api/auth/login", `{"username":"harmen","password":"admin-pw"}`)
	do(t, kid, "POST", srv.URL+"/api/auth/login", `{"username":"kid","password":"kid-pw"}`)
	url := srv.URL + "/api/media/1/files"
	for _, c := range []struct {
		who          *http.Client
		method, path string
		body         string
		want         int
	}{
		{kid, "GET", "", "", http.StatusForbidden},
		{kid, "POST", "/delete", `{"files":[1]}`, http.StatusForbidden},
		{admin, "GET", "", "", http.StatusOK},
		{admin, "POST", "/delete", `{}`, http.StatusBadRequest},
		{admin, "POST", "/delete", `{"files":[7]}`, http.StatusConflict},
	} {
		if got := do(t, c.who, c.method, url+c.path, c.body); got != c.want {
			t.Errorf("%s %s %s: %d, want %d", c.method, c.path, c.body, got, c.want)
		}
	}
	if _, err := os.Stat(f.Path); err != nil {
		t.Fatal("deleted too early")
	}
	if got := do(t, admin, "POST", url+"/delete", `{"files":[1]}`); got != http.StatusOK {
		t.Errorf("delete: %d", got)
	}
	if _, err := os.Stat(f.Path); err == nil {
		t.Error("still on disk")
	}
}
