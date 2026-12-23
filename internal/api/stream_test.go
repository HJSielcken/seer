package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/HJSielcken/seer/internal/store"
)

func TestStreamOffAndOn(t *testing.T) {
	srv := newTestServer(t)
	post := func(path, body string) int {
		req, _ := http.NewRequest("POST", srv.URL+path, strings.NewReader(body))
		req.SetBasicAuth("admin", "fallback")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	body := `{"release":{"title":"Alien","infoHash":"` + strings.Repeat("ab", 20) + `"}}`
	if got := post("/api/stream", body); got != http.StatusForbidden {
		t.Errorf("off: %d", got)
	}
	svc := servers[srv]
	cfg := svc.Settings()
	cfg.StreamInBrowser = true
	if err := svc.SaveSettings(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if got := post("/api/stream", body); got != http.StatusOK {
		t.Errorf("on: %d", got)
	}
	if got := post("/api/stream/unknown", ""); got != http.StatusGone {
		t.Errorf("a stream that isn't there: %d", got)
	}
	for _, m := range []string{"GET", "POST"} {
		if p := permFor(m, "/api/stream/x"); p != store.PermManageLibrary {
			t.Errorf("%s needs %q", m, p)
		}
	}
}
