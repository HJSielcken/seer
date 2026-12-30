package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/core"
	"github.com/HJSielcken/seer/internal/store"
)

// What the environment says can't be changed in seer, and doesn't get in the way of the rest.
func TestSettingsFromEnv(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "seer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// Somebody saved another key before the variable was there.
	was := config.Default()
	was.TMDB.APIKey = "saved"
	if err := st.SaveSettings(t.Context(), was); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SEER_TMDB_API_KEY", "from-env")
	t.Setenv("SEER_PUBLIC_URL", "not an address?") // nobody can correct it in seer
	t.Setenv("SEER_CHROMECASTS", "10.0.0.2")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := core.New(st, log)
	if err := svc.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := svc.Settings().TMDB.APIKey; got != "from-env" {
		t.Errorf("at the start the key is %q", got)
	}

	s := &Server{Svc: svc, Log: log, Web: fstest.MapFS{}, Base: t.Context()}
	send := func(method, body string) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest(method, "/api/settings", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%s = %d %s", method, w.Code, w.Body)
		}
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	page := send("GET", "")
	from, _ := page["fromEnv"].(map[string]any)
	if len(from) != 2 || from["tmdb.apiKey"] != "SEER_TMDB_API_KEY" || from["notify.seerUrl"] != "SEER_PUBLIC_URL" {
		t.Errorf("fromEnv = %v", from)
	}
	lists, _ := json.Marshal(page["listsFromEnv"])
	if string(lists) != `{"play.chromecasts":{"items":["10.0.0.2"],"name":"SEER_CHROMECASTS"}}` {
		t.Errorf("listsFromEnv = %s", lists)
	}
	page["tmdb"].(map[string]any)["apiKey"] = "typed"
	page["tmdb"].(map[string]any)["region"] = "DE"
	page["play"].(map[string]any)["chromecasts"] = []string{"10.0.0.3"}
	body, _ := json.Marshal(page)
	send("PUT", string(body))
	got := svc.Settings()
	if got.TMDB.APIKey != "from-env" || got.TMDB.Region != "DE" || !slices.Equal(got.Play.Chromecasts, []string{"10.0.0.3", "10.0.0.2"}) {
		t.Errorf("after saving: %+v %v", got.TMDB, got.Play.Chromecasts)
	}
}
