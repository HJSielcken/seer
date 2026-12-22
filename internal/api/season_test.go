package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/HJSielcken/seer/internal/store"
)

func TestUnmonitorOneSeason(t *testing.T) {
	srv := newTestServer(t)
	st, ctx := svcOf(t, srv).Store, context.Background()
	m := store.Media{Type: "tv", TMDBID: 1, Title: "The Wire", Monitored: true}
	if err := st.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	for sn := 1; sn <= 2; sn++ {
		for ep := 1; ep <= 2; ep++ {
			if err := st.UpsertEpisode(ctx, &store.Episode{MediaID: m.ID, Season: sn, Episode: ep, Monitored: true}); err != nil {
				t.Fatal(err)
			}
		}
	}
	monitored := func() (seasons [3]int) {
		eps, _ := st.Episodes(ctx, m.ID)
		for _, e := range eps {
			if e.Monitored {
				seasons[e.Season]++
			}
		}
		return seasons
	}
	admin, kid := client(), client()
	do(t, admin, "POST", srv.URL+"/api/auth/login", `{"username":"harmen","password":"admin-pw"}`)
	do(t, kid, "POST", srv.URL+"/api/auth/login", `{"username":"kid","password":"kid-pw"}`)
	url := srv.URL + "/api/media/1/seasons/"

	if got := do(t, kid, "PATCH", url+"1", `{"monitored":false}`); got != http.StatusForbidden {
		t.Errorf("without permission: %d", got)
	}
	if got := do(t, admin, "PATCH", url+"1", `{"monitored":false}`); got != http.StatusNoContent || monitored() != [3]int{0, 0, 2} {
		t.Errorf("unmonitor: %d, %v", got, monitored())
	}
	if m, _ = st.Media(ctx, m.ID); !m.Monitored {
		t.Error("the series was unmonitored too")
	}
	if got := do(t, admin, "PATCH", url+"9", `{"monitored":false}`); got != http.StatusNotFound {
		t.Errorf("unknown season: %d", got)
	}
	if got := do(t, admin, "PATCH", url+"1", `{}`); got != http.StatusBadRequest {
		t.Errorf("empty body: %d", got)
	}
	// Monitoring a season of an unmonitored series has to work as well.
	if err := st.SetMonitored(ctx, m.ID, false); err != nil {
		t.Fatal(err)
	}
	do(t, admin, "PATCH", url+"1", `{"monitored":true}`)
	if m, _ = st.Media(ctx, m.ID); !m.Monitored || monitored() != [3]int{0, 2, 2} {
		t.Errorf("monitor: %v, %v", m.Monitored, monitored())
	}
	// The missing season is a request now, once however often it is switched.
	do(t, admin, "PATCH", url+"1", `{"monitored":false}`)
	do(t, admin, "PATCH", url+"1", `{"monitored":true}`)
	if reqs, _ := st.Requests(ctx, "u1", "", 0); len(reqs) != 1 || len(reqs[0].Seasons) != 1 || reqs[0].Seasons[0] != 1 {
		t.Errorf("requests = %+v", reqs)
	}
}

func TestMonitorMovieRecordsRequest(t *testing.T) {
	srv := newTestServer(t)
	st, ctx := svcOf(t, srv).Store, context.Background()
	missing, have := store.Media{Type: "movie", TMDBID: 1, Title: "Missing"}, store.Media{Type: "movie", TMDBID: 2, Title: "Have", HasFile: true}
	for _, m := range []*store.Media{&missing, &have} {
		if err := st.UpsertMedia(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	c := client()
	do(t, c, "POST", srv.URL+"/api/auth/login", `{"username":"harmen","password":"admin-pw"}`)
	for _, body := range []string{`{"monitored":true}`, `{"monitored":false}`, `{"monitored":true}`} {
		for _, id := range []string{"1", "2"} {
			if got := do(t, c, "PATCH", srv.URL+"/api/media/"+id, body); got != http.StatusNoContent {
				t.Fatalf("%s %s: %d", id, body, got)
			}
		}
	}
	reqs, _ := st.Requests(ctx, "", "", 0)
	if len(reqs) != 1 || reqs[0].MediaID != missing.ID || reqs[0].UserID != "u1" || reqs[0].Status != store.RequestApproved {
		t.Errorf("requests = %+v", reqs)
	}
	if m, _ := st.Media(ctx, missing.ID); !m.Monitored {
		t.Error("not monitored")
	}
}

func TestAnswersAreNotCached(t *testing.T) {
	srv := newTestServer(t)
	res, err := http.Get(srv.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if got := res.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control %q", got)
	}
}
