package api

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/core"
	"github.com/HJSielcken/seer/internal/store"
)

func TestBlockedPermissions(t *testing.T) {
	srv := newTestServer(t)
	svc := svcOf(t, srv)
	ctx := context.Background()
	kid, admin := client(), client()
	do(t, kid, "POST", srv.URL+"/api/auth/login", `{"username":"kid","password":"kid-pw"}`)
	do(t, admin, "POST", srv.URL+"/api/auth/login", `{"username":"harmen","password":"admin-pw"}`)
	_ = svc.Store.Block(ctx, "aa", 0, "Dune.2021", "stalled")
	if code := do(t, kid, "DELETE", srv.URL+"/api/blocked?hash=aa", ""); code != http.StatusForbidden {
		t.Fatalf("kid = %d", code)
	}
	if err := svc.Store.SetPermissions(ctx, "u2", []string{store.PermManageDownloads}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/api/blocked", 200}, {"DELETE", "/api/blocked", 400}, {"DELETE", "/api/blocked?hash=aa", 204}, {"DELETE", "/api/blocked?hash=aa", 404},
		{"DELETE", "/api/blocked?media=0", 204},
		// A backup holds every password, so managing downloads isn't enough.
		{"GET", "/api/backup", 403}, {"POST", "/api/backup/restore", 403},
	} {
		if code := do(t, kid, c.method, srv.URL+c.path, ""); code != c.want {
			t.Errorf("%s %s = %d, want %d", c.method, c.path, code, c.want)
		}
	}
	// Nor is managing the settings: a restore replaces the users too.
	if err := svc.Store.SetPermissions(ctx, "u2", []string{store.PermManageSettings}); err != nil {
		t.Fatal(err)
	}
	if code := do(t, kid, "GET", srv.URL+"/api/settings", ""); code != 200 {
		t.Errorf("settings = %d", code)
	}
	for _, c := range [][2]string{{"GET", "/api/backup"}, {"POST", "/api/backup/restore"}} {
		if code := do(t, kid, c[0], srv.URL+c[1], ""); code != http.StatusForbidden {
			t.Errorf("%s %s with manage settings = %d", c[0], c[1], code)
		}
	}
}

func TestBackupAndRestore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "seer.db"))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := core.New(st, log)
	if err := svc.Load(ctx); err != nil {
		t.Fatal(err)
	}
	restarts := 0
	s := &Server{Svc: svc, Env: config.Env{DataDir: dir}, Log: log, Web: fstest.MapFS{}, Base: ctx, Restart: func() { restarts++ }}
	cfg := svc.Settings()
	cfg.Jellyfin.URL = ""
	cfg.TMDB.APIKey = "from-the-backup"
	_ = svc.SaveSettings(ctx, cfg)
	send := func(method, path string, body []byte) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest(method, path, bytes.NewReader(body)))
		return w
	}
	got := send("GET", "/api/backup", nil)
	if got.Code != 200 || got.Header().Get("Content-Disposition") == "" {
		t.Fatalf("backup = %d %s", got.Code, got.Body)
	}
	file := got.Body.Bytes()
	cfg.TMDB.APIKey = "changed since"
	_ = svc.SaveSettings(ctx, cfg)

	// Nothing that isn't a backup gets through.
	var other bytes.Buffer
	z := zip.NewWriter(&other)
	p, _ := z.Create("seer.db")
	p.Write([]byte("no database"))
	z.Close()
	for _, bad := range [][]byte{nil, []byte("junk"), other.Bytes(), file[:len(file)/2]} {
		if w := send("POST", "/api/backup/restore", bad); w.Code != 400 {
			t.Errorf("a bad backup = %d %s", w.Code, w.Body)
		}
	}
	if done, err := ApplyRestore(dir); done || err != nil || restarts != 0 {
		t.Fatal(done, err, restarts)
	}

	if w := send("POST", "/api/backup/restore", file); w.Code != http.StatusAccepted || restarts != 1 {
		t.Fatalf("restore = %d %s, %d restarts", w.Code, w.Body, restarts)
	}
	st.Close()
	if done, err := ApplyRestore(dir); !done || err != nil {
		t.Fatal(done, err)
	}
	for path, want := range map[string]string{"seer.db": "from-the-backup", ReplacedFile: "changed since"} {
		st, err := store.Open(filepath.Join(dir, path))
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := st.Settings(ctx, config.Default())
		st.Close()
		if err != nil || cfg.TMDB.APIKey != want {
			t.Errorf("%s has %q %v", path, cfg.TMDB.APIKey, err)
		}
	}
	left, _ := os.ReadDir(dir)
	for _, e := range left {
		if e.IsDir() {
			t.Errorf("%s is left behind", e.Name())
		}
	}
}

func TestChooseUpgrades(t *testing.T) {
	srv := newTestServer(t)
	st, ctx := svcOf(t, srv).Store, context.Background()
	kid, admin := client(), client()
	do(t, kid, "POST", srv.URL+"/api/auth/login", `{"username":"kid","password":"kid-pw"}`)
	do(t, admin, "POST", srv.URL+"/api/auth/login", `{"username":"harmen","password":"admin-pw"}`)
	var ids []int64
	for i := range 3 {
		m := store.Media{Type: "movie", TMDBID: int64(i + 1), Title: "Dune"}
		if err := st.UpsertMedia(ctx, &m); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, m.ID)
	}
	_ = st.SetUpgrades(ctx, ids[:1], true)
	body := fmt.Sprintf(`{"on":[%d],"off":[%d]}`, ids[1], ids[0])
	for _, m := range []string{"GET", "PUT"} {
		if code := do(t, kid, m, srv.URL+"/api/upgrades", body); code != http.StatusForbidden {
			t.Errorf("kid %s = %d", m, code)
		}
	}
	if code := do(t, admin, "PUT", srv.URL+"/api/upgrades", body); code != http.StatusNoContent {
		t.Fatalf("put = %d", code)
	}
	if code := do(t, admin, "GET", srv.URL+"/api/upgrades", ""); code != http.StatusOK {
		t.Errorf("get = %d", code)
	}
	for i, want := range []bool{false, true, false} {
		if m, _ := st.Media(ctx, ids[i]); m.Upgrades != want {
			t.Errorf("title %d: %v", i, m.Upgrades)
		}
	}
}
