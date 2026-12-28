package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/HJSielcken/seer/internal/store"
)

func TestArrImportNeedsSettingsPermission(t *testing.T) {
	srv := newTestServer(t)
	kid, admin := client(), client()
	do(t, kid, "POST", srv.URL+"/api/auth/login", `{"username":"kid","password":"kid-pw"}`)
	do(t, admin, "POST", srv.URL+"/api/auth/login", `{"username":"harmen","password":"admin-pw"}`)
	for _, c := range []struct {
		who                *http.Client
		method, path, body string
		want               int
	}{
		{kid, "POST", "/api/arr/preview", `{}`, http.StatusForbidden},
		{kid, "GET", "/api/arr/import", "", http.StatusForbidden},
		{kid, "POST", "/api/arr/import", `{}`, http.StatusForbidden},
		{admin, "POST", "/api/arr/preview", `{}`, http.StatusBadRequest},
		{admin, "GET", "/api/arr/import", "", http.StatusOK},
		{admin, "POST", "/api/arr/import", `{"id":"old"}`, http.StatusConflict},
	} {
		if got := do(t, c.who, c.method, srv.URL+c.path, c.body); got != c.want {
			t.Errorf("%s %s: %d, want %d", c.method, c.path, got, c.want)
		}
	}
}

func TestQualityPerTitle(t *testing.T) {
	srv := newTestServer(t)
	st, ctx := svcOf(t, srv).Store, context.Background()
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Dune"}
	if err := st.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	c := client()
	do(t, c, "POST", srv.URL+"/api/auth/login", `{"username":"harmen","password":"admin-pw"}`)
	if got := do(t, c, "PATCH", srv.URL+"/api/media/1", `{"resolutions":["2160p"]}`); got != http.StatusNoContent {
		t.Fatalf("set quality: %d", got)
	}
	if got := do(t, c, "PATCH", srv.URL+"/api/media/1", `{"upgrades":"on"}`); got != http.StatusNoContent {
		t.Fatalf("upgrades: %d", got)
	}
	if got := do(t, c, "PATCH", srv.URL+"/api/media/1", `{"upgrades":"yes"}`); got != http.StatusBadRequest {
		t.Fatalf("unknown upgrades: %d", got)
	}
	if got := do(t, c, "PATCH", srv.URL+"/api/media/1", `{"resolutions":["8K"]}`); got != http.StatusBadRequest {
		t.Errorf("unknown quality: %d", got)
	}
	if m, _ = st.Media(ctx, m.ID); !slices.Equal(m.Resolutions, []string{"2160p"}) {
		t.Errorf("resolutions = %v", m.Resolutions)
	}
	// The page also says what a title without its own quality follows.
	res, err := c.Get(srv.URL + "/api/media/1")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var page struct{ DefaultResolutions []string }
	if err := json.NewDecoder(res.Body).Decode(&page); err != nil || !slices.Equal(page.DefaultResolutions, svcOf(t, srv).Settings().Profile.Resolutions) {
		t.Errorf("in Settings: %v, %v", page.DefaultResolutions, err)
	}
}
