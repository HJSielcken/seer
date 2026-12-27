package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
)

func TestClientIP(t *testing.T) {
	proxies, err := config.ParseProxies("172.20.0.5, 10.0.0.0/8")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Env: config.Env{TrustedProxies: proxies}}
	for _, c := range []struct {
		name, remote string
		forwarded    []string
		want         string
	}{
		{"no proxy", "203.0.113.7:1234", nil, "203.0.113.7"},
		{"header from an untrusted address", "203.0.113.7:1234", []string{"1.1.1.1"}, "203.0.113.7"},
		{"trusted proxy", "172.20.0.5:1234", []string{"203.0.113.7"}, "203.0.113.7"},
		{"made-up addresses come first", "172.20.0.5:1234", []string{"1.1.1.1, 203.0.113.7"}, "203.0.113.7"},
		{"several headers", "172.20.0.5:1234", []string{"1.1.1.1", "203.0.113.7"}, "203.0.113.7"},
		{"two proxies", "172.20.0.5:1234", []string{"203.0.113.7, 10.1.2.3"}, "203.0.113.7"},
		{"garbage", "172.20.0.5:1234", []string{"nonsense"}, "172.20.0.5"},
		{"trusted proxy without the header", "172.20.0.5:1234", nil, "172.20.0.5"},
		{"IPv6 client", "172.20.0.5:1234", []string{"2001:db8::1"}, "2001:db8::1"},
		{"IPv4 in IPv6", "[::ffff:172.20.0.5]:1234", []string{"203.0.113.7"}, "203.0.113.7"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		r.Header["X-Forwarded-For"] = c.forwarded
		if got := s.clientIP(r); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// limited returns a request function whose client address is passed on by a
// trusted proxy.
func limited(t *testing.T, jellyfinURL string) func(ip, method, path, body, user, pass string) int {
	srv := newTestServer(t)
	svc := svcOf(t, srv)
	cfg := svc.Settings()
	if jellyfinURL != "keep" {
		cfg.Jellyfin.URL = jellyfinURL
		if err := svc.SaveSettings(t.Context(), cfg); err != nil {
			t.Fatal(err)
		}
	}
	proxies, _ := config.ParseProxies("127.0.0.1")
	h := (&Server{Svc: svc, Log: svc.Log, Base: t.Context(),
		Env: config.Env{AuthUser: "admin", AuthPassword: "fallback", TrustedProxies: proxies}}).Handler()
	return func(ip, method, path, body, user, pass string) int {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:1"
		r.Header.Set("X-Forwarded-For", ip)
		if user != "" {
			r.SetBasicAuth(user, pass)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
}

func TestLoginLimitPerClient(t *testing.T) {
	try := limited(t, "keep")
	bad, good := `{"username":"kid","password":"nope"}`, `{"username":"kid","password":"kid-pw"}`
	for i := range 10 {
		if code := try("203.0.113.7", "POST", "/api/auth/login", bad, "", ""); code != http.StatusUnauthorized {
			t.Fatalf("attempt %d = %d", i, code)
		}
	}
	if code := try("203.0.113.7", "POST", "/api/auth/login", good, "", ""); code != http.StatusTooManyRequests {
		t.Fatalf("after 10 failures = %d", code)
	}
	if code := try("203.0.113.8", "POST", "/api/auth/login", good, "", ""); code != http.StatusOK {
		t.Fatalf("someone else behind the same proxy = %d", code)
	}
}

func TestBasicAuthLimit(t *testing.T) {
	try := limited(t, "keep")
	// Another service's credentials don't count.
	for range 20 {
		if code := try("203.0.113.7", "GET", "/api/auth/me", "", "npm-user", "x"); code != http.StatusOK {
			t.Fatalf("foreign basic auth = %d", code)
		}
	}
	for i := range 10 {
		// /api/auth/me is public, but would give away a right password.
		path, want := "/api/library", http.StatusUnauthorized
		if i%2 == 0 {
			path, want = "/api/auth/me", http.StatusOK
		}
		if code := try("203.0.113.7", "GET", path, "", "admin", "nope"); code != want {
			t.Fatalf("attempt %d on %s = %d", i, path, code)
		}
	}
	for _, path := range []string{"/api/library", "/api/auth/me"} {
		if code := try("203.0.113.7", "GET", path, "", "admin", "fallback"); code != http.StatusTooManyRequests {
			t.Fatalf("%s after 10 failures = %d", path, code)
		}
	}
	if code := try("203.0.113.8", "GET", "/api/library", "", "admin", "fallback"); code != http.StatusOK {
		t.Fatalf("someone else = %d", code)
	}
}

// Wrong local passwords count when Jellyfin can't check them either.
func TestLocalLoginLimitWithoutJellyfin(t *testing.T) {
	for url, want := range map[string]int{"": http.StatusUnauthorized, "http://127.0.0.1:1": http.StatusBadGateway} {
		try := limited(t, url)
		for i := range 10 {
			if code := try("203.0.113.7", "POST", "/api/auth/login", `{"username":"admin","password":"nope"}`, "", ""); code != want {
				t.Fatalf("Jellyfin %q, attempt %d = %d, want %d", url, i, code, want)
			}
		}
		if code := try("203.0.113.7", "POST", "/api/auth/login", `{"username":"admin","password":"fallback"}`, "", ""); code != http.StatusTooManyRequests {
			t.Fatalf("Jellyfin %q, after 10 failures = %d", url, code)
		}
	}
}

func TestFrom(t *testing.T) {
	proxies, err := config.ParseProxies("172.20.0.5")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Env: config.Env{TrustedProxies: proxies}}
	for _, c := range []struct{ remote, forwarded, want string }{
		{"192.168.1.20:1234", "", "192.168.1.20"},
		{"172.20.0.5:1234", "192.168.1.20", "192.168.1.20"},
		{"172.20.0.6:1234", "192.168.1.20", ""}, // it is the address of a proxy
	} {
		r := httptest.NewRequest("GET", "/api/playing", nil)
		r.RemoteAddr = c.remote
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-For", c.forwarded)
		}
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "x"})
		if got := s.from(r); got.Address != c.want || got.Session != "x" {
			t.Errorf("%s for %q = %+v", c.remote, c.forwarded, got)
		}
	}
}
