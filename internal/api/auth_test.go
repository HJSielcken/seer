package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/core"
	"github.com/HJSielcken/seer/internal/store"
)

// fakeJellyfin accepts "harmen"/"admin-pw" (admin) and "kid"/"kid-pw".
func fakeJellyfin(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/Users/AuthenticateByName":
			var b struct{ Username, Pw string }
			_ = json.NewDecoder(r.Body).Decode(&b)
			users := map[string][3]string{"harmen": {"admin-pw", "u1", "true"}, "kid": {"kid-pw", "u2", "false"}}
			u, ok := users[b.Username]
			if !ok || u[0] != b.Pw {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			io.WriteString(w, `{"User":{"Id":"`+u[1]+`","Name":"`+b.Username+`","Policy":{"IsAdministrator":`+u[2]+`}},"AccessToken":"tok"}`)
		case "/Users":
			io.WriteString(w, `[{"Id":"u1","Name":"harmen","Policy":{"IsAdministrator":true}},{"Id":"u2","Name":"kid","Policy":{}},{"Id":"u3","Name":"granny","Policy":{}}]`)
		case "/Sessions/Logout":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

var servers = map[*httptest.Server]*core.Service{}

func svcOf(t *testing.T, srv *httptest.Server) *core.Service { return servers[srv] }

func newTestServer(t *testing.T) *httptest.Server {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := core.New(st, log)
	ctx := context.Background()
	if err := svc.Load(ctx); err != nil {
		t.Fatal(err)
	}
	cfg := svc.Settings()
	cfg.Jellyfin = config.Jellyfin{URL: fakeJellyfin(t).URL, APIKey: "k"}
	if err := svc.SaveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	api := &Server{Svc: svc, Env: config.Env{AuthUser: "admin", AuthPassword: "fallback"}, Log: log,
		Web: fstest.MapFS{"index.html": {Data: []byte("ui")}}, Base: ctx}
	srv := httptest.NewServer(api.Handler())
	t.Cleanup(srv.Close)
	servers[srv] = svc
	return srv
}

func client() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

func do(t *testing.T, c *http.Client, method, url, body string) int {
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func TestJellyfinLoginAndRoles(t *testing.T) {
	srv := newTestServer(t)
	anon := client()
	if code := do(t, anon, "GET", srv.URL+"/api/library", ""); code != http.StatusUnauthorized {
		t.Fatalf("anonymous library = %d", code)
	}
	if code := do(t, anon, "GET", srv.URL+"/", ""); code != http.StatusOK {
		t.Fatalf("UI = %d", code)
	}
	if code := do(t, anon, "POST", srv.URL+"/api/auth/login", `{"username":"kid","password":"nope"}`); code != http.StatusUnauthorized {
		t.Fatalf("bad password = %d", code)
	}

	kid := client()
	if code := do(t, kid, "POST", srv.URL+"/api/auth/login", `{"username":"kid","password":"kid-pw"}`); code != http.StatusOK {
		t.Fatalf("kid login = %d", code)
	}
	if code := do(t, kid, "GET", srv.URL+"/api/library", ""); code != http.StatusOK {
		t.Fatalf("kid library = %d", code)
	}
	if code := do(t, kid, "GET", srv.URL+"/api/requests", ""); code != http.StatusOK {
		t.Fatalf("kid requests = %d", code)
	}
	if code := do(t, kid, "GET", srv.URL+"/api/update", ""); code != http.StatusOK {
		t.Fatalf("kid update = %d", code)
	}
	for _, path := range []string{"/api/settings", "/api/downloads", "/api/system", "/api/users"} {
		if code := do(t, kid, "GET", srv.URL+path, ""); code != http.StatusForbidden {
			t.Fatalf("kid %s = %d, want 403", path, code)
		}
	}

	admin := client()
	if code := do(t, admin, "POST", srv.URL+"/api/auth/login", `{"username":"harmen","password":"admin-pw"}`); code != http.StatusOK {
		t.Fatalf("admin login = %d", code)
	}
	if code := do(t, admin, "GET", srv.URL+"/api/users", ""); code != http.StatusOK {
		t.Fatalf("admin users = %d", code)
	}

	// Fallback password works without Jellyfin, also as basic auth.
	local := client()
	if code := do(t, local, "POST", srv.URL+"/api/auth/login", `{"username":"admin","password":"fallback"}`); code != http.StatusOK {
		t.Fatalf("fallback login = %d", code)
	}
	req, _ := http.NewRequest("GET", srv.URL+"/api/settings", nil)
	req.SetBasicAuth("admin", "fallback")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("basic auth = %v %v", resp.StatusCode, err)
	}
	resp.Body.Close()

	// Import everyone from Jellyfin, then let kid manage downloads.
	if code := do(t, admin, "POST", srv.URL+"/api/users/import", ""); code != http.StatusOK {
		t.Fatalf("import = %d", code)
	}
	if code := do(t, admin, "GET", srv.URL+"/api/users/u3", ""); code != http.StatusOK {
		t.Fatalf("imported granny = %d", code)
	}
	// A user seer knows but Jellyfin no longer has is flagged on import.
	if _, err := svcOf(t, srv).Store.UpsertUser(context.Background(), store.User{ID: "old", Name: "old"}, false); err != nil {
		t.Fatal(err)
	}
	if code := do(t, admin, "POST", srv.URL+"/api/users/import", ""); code != http.StatusOK {
		t.Fatalf("re-import = %d", code)
	}
	if u, _ := svcOf(t, srv).Store.User(context.Background(), "old"); !u.Gone {
		t.Fatalf("old user not marked gone: %+v", u)
	}
	if u, _ := svcOf(t, srv).Store.User(context.Background(), "u3"); u.Gone {
		t.Fatal("granny marked gone")
	}
	if code := do(t, admin, "DELETE", srv.URL+"/api/users/old", ""); code != http.StatusNoContent {
		t.Fatalf("delete user = %d", code)
	}
	if code := do(t, admin, "PATCH", srv.URL+"/api/users/u2", `{"permissions":["request","manage_downloads"]}`); code != http.StatusOK {
		t.Fatalf("grant = %d", code)
	}
	if code := do(t, kid, "GET", srv.URL+"/api/downloads", ""); code != http.StatusOK {
		t.Fatalf("kid downloads after grant = %d", code)
	}
	if code := do(t, kid, "GET", srv.URL+"/api/settings", ""); code != http.StatusForbidden {
		t.Fatalf("kid settings after grant = %d", code)
	}
	if code := do(t, kid, "PATCH", srv.URL+"/api/me", `{"email":"kid@example.com","notifyEvents":["imported"]}`); code != http.StatusOK {
		t.Fatalf("kid prefs = %d", code)
	}

	// A user manager who isn't admin can't escalate.
	if code := do(t, admin, "PATCH", srv.URL+"/api/users/u2", `{"permissions":["request","manage_users"]}`); code != http.StatusOK {
		t.Fatalf("grant manage_users = %d", code)
	}
	for _, c := range []struct{ path, body string }{
		{"/api/users/u2", `{"permissions":["request","manage_users","manage_settings"]}`}, // self
		{"/api/users/u3", `{"permissions":["request","manage_settings"]}`},                // more than they have
		{"/api/users/u3", `{"permissions":["admin"]}`},                                    // admin
		{"/api/users/u1", `{"permissions":["request"]}`},                                  // an admin
		{"/api/users/u1", `{"hasPrefs":true,"email":"x@example.com"}`},                    // an admin's prefs
	} {
		if code := do(t, kid, "PATCH", srv.URL+c.path, c.body); code != http.StatusForbidden {
			t.Errorf("kid PATCH %s %s = %d, want 403", c.path, c.body, code)
		}
	}
	if code := do(t, kid, "PATCH", srv.URL+"/api/users/u3", `{"permissions":["request","manage_users"]}`); code != http.StatusOK {
		t.Fatalf("kid grants what it has = %d", code)
	}

	if code := do(t, kid, "POST", srv.URL+"/api/auth/logout", ""); code != http.StatusNoContent {
		t.Fatalf("logout = %d", code)
	}
	if code := do(t, kid, "GET", srv.URL+"/api/library", ""); code != http.StatusUnauthorized {
		t.Fatalf("after logout = %d", code)
	}
}

func TestSentryDSNOnlyWhenSet(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	st, err := store.Open(filepath.Join(t.TempDir(), "seer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := core.New(st, log)
	if err := svc.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	const dsn = "https://key@sentry.example.com/1"
	for _, want := range []string{"", dsn} {
		h := (&Server{Svc: svc, Env: config.Env{AuthPassword: "secret", SentryDSN: want}, Log: log, Web: fstest.MapFS{}, Base: t.Context()}).Handler()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/auth/me", nil))
		var got map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if dsn, there := got["sentryDsn"]; there != (want != "") || there && dsn != want {
			t.Errorf("with %q the web app got %v", want, got)
		}
		if got["user"] != nil || got["loginRequired"] != true {
			t.Errorf("not signed in: %v", got)
		}
	}
}
