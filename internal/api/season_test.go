package api

import (
	"context"
	"fmt"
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
	// A season of a series that is off switches on that season alone.
	if err := st.SetMonitored(ctx, m.ID, false); err != nil {
		t.Fatal(err)
	}
	do(t, admin, "PATCH", url+"1", `{"monitored":true}`)
	if m, _ = st.Media(ctx, m.ID); !m.Monitored || m.NewEpisodes != store.NewNone || monitored() != [3]int{0, 2, 0} {
		t.Errorf("monitor: %v, new: %s, %v", m.Monitored, m.NewEpisodes, monitored())
	}
	// The missing season is a request now, once however often it is switched.
	do(t, admin, "PATCH", url+"1", `{"monitored":false}`)
	do(t, admin, "PATCH", url+"1", `{"monitored":true}`)
	if reqs, _ := st.Requests(ctx, "u1", "", 0); len(reqs) != 1 || len(reqs[0].Seasons) != 1 || reqs[0].Seasons[0] != 1 {
		t.Errorf("requests = %+v", reqs)
	}
	// Of one that is on, the other seasons stay as they are.
	do(t, admin, "PATCH", url+"2", `{"monitored":true}`)
	if monitored() != [3]int{0, 2, 2} {
		t.Errorf("second season: %v", monitored())
	}
	// The dialog of the series can choose seasons too.
	_ = st.SetMonitored(ctx, m.ID, false)
	media := srv.URL + "/api/media/1"
	if got := do(t, admin, "PATCH", media, `{"monitored":true,"seasons":[2]}`); got != http.StatusNoContent || monitored() != [3]int{0, 0, 2} {
		t.Errorf("chosen seasons: %d, %v", got, monitored())
	}
	_ = st.SetMonitored(ctx, m.ID, false)
	if got := do(t, admin, "PATCH", media, `{"monitored":true,"seasons":[9]}`); got != http.StatusNotFound || monitored() != [3]int{0, 0, 2} {
		t.Errorf("unknown chosen season: %d, %v", got, monitored())
	}
	if got := do(t, admin, "PATCH", media, `{"monitored":false,"seasons":[1]}`); got != http.StatusBadRequest {
		t.Errorf("seasons to switch off: %d", got)
	}
}

func TestMonitorOneEpisode(t *testing.T) {
	srv := newTestServer(t)
	st, ctx := svcOf(t, srv).Store, context.Background()
	m := store.Media{Type: "tv", TMDBID: 1, Title: "The Wire"}
	if err := st.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	for ep := 1; ep <= 3; ep++ {
		if err := st.UpsertEpisode(ctx, &store.Episode{MediaID: m.ID, Season: 1, Episode: ep, Monitored: ep == 1}); err != nil {
			t.Fatal(err)
		}
	}
	admin, kid := client(), client()
	do(t, admin, "POST", srv.URL+"/api/auth/login", `{"username":"harmen","password":"admin-pw"}`)
	do(t, kid, "POST", srv.URL+"/api/auth/login", `{"username":"kid","password":"kid-pw"}`)
	eps, _ := st.Episodes(ctx, m.ID)
	url := func(i int) string { return fmt.Sprintf("%s/api/media/%d/episodes/%d", srv.URL, m.ID, eps[i].ID) }
	check := func(step string, got, want int, on ...bool) {
		t.Helper()
		if got != want {
			t.Errorf("%s: status %d, want %d", step, got, want)
		}
		now, _ := st.Episodes(ctx, m.ID)
		for i, e := range now {
			if e.Monitored != on[i] {
				t.Errorf("%s: episode %d is %v", step, i+1, e.Monitored)
			}
		}
	}
	check("without permission", do(t, kid, "PATCH", url(1), `{"monitored":true}`), http.StatusForbidden, true, false, false)
	// The series is off, so what it was set to before stays off.
	check("on", do(t, admin, "PATCH", url(1), `{"monitored":true}`), http.StatusNoContent, false, true, false)
	if m, _ = st.Media(ctx, m.ID); !m.Monitored || m.NewEpisodes != store.NewNone {
		t.Errorf("series: %v, new: %s", m.Monitored, m.NewEpisodes)
	}
	check("another", do(t, admin, "PATCH", url(2), `{"monitored":true}`), http.StatusNoContent, false, true, true)
	check("off", do(t, admin, "PATCH", url(1), `{"monitored":false}`), http.StatusNoContent, false, false, true)
	check("unknown", do(t, admin, "PATCH", url(1)+"99", `{"monitored":true}`), http.StatusNotFound, false, false, true)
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

func TestQualityOfSeasonAndEpisode(t *testing.T) {
	srv := newTestServer(t)
	st, ctx := svcOf(t, srv).Store, context.Background()
	var ids []int64
	for i := range 2 {
		m := store.Media{Type: "tv", TMDBID: int64(i + 1), Title: "The Wire", Monitored: true}
		if err := st.UpsertMedia(ctx, &m); err != nil {
			t.Fatal(err)
		}
		e := store.Episode{MediaID: m.ID, Season: 1, Episode: 1, Monitored: true}
		if err := st.UpsertEpisode(ctx, &e); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, e.ID)
	}
	admin, kid := client(), client()
	do(t, admin, "POST", srv.URL+"/api/auth/login", `{"username":"harmen","password":"admin-pw"}`)
	do(t, kid, "POST", srv.URL+"/api/auth/login", `{"username":"kid","password":"kid-pw"}`)
	season, episode := srv.URL+"/api/media/1/seasons/", fmt.Sprintf("%s/api/media/1/episodes/", srv.URL)
	mine, other := fmt.Sprint(ids[0]), fmt.Sprint(ids[1])
	for _, c := range []struct {
		who             *http.Client
		url, body       string
		want            int
		season, episode string
	}{
		{kid, season + "1", `{"resolutions":["2160p"]}`, http.StatusForbidden, "[]", "[]"},
		{admin, season + "1", `{"resolutions":["2160p","1080p"]}`, http.StatusNoContent, "[2160p 1080p]", "[]"},
		{admin, episode + mine, `{"resolutions":["720p"]}`, http.StatusNoContent, "[2160p 1080p]", "[720p]"},
		{admin, season + "1", `{"resolutions":["8K"]}`, http.StatusBadRequest, "[2160p 1080p]", "[720p]"},
		{admin, season + "9", `{"resolutions":["720p"]}`, http.StatusNotFound, "[2160p 1080p]", "[720p]"},
		{admin, episode + other, `{"resolutions":["720p"]}`, http.StatusNotFound, "[2160p 1080p]", "[720p]"},
		{admin, season + "1", `{"resolutions":[]}`, http.StatusNoContent, "[]", "[720p]"},
		{admin, episode + mine, `{"resolutions":[]}`, http.StatusNoContent, "[]", "[]"},
	} {
		if got := do(t, c.who, "PATCH", c.url, c.body); got != c.want {
			t.Errorf("%s %s: %d, want %d", c.url, c.body, got, c.want)
		}
		seasons, _ := st.SeasonResolutions(ctx, 1)
		eps, _ := st.Episodes(ctx, 1)
		if s, e := fmt.Sprint(seasons[1]), fmt.Sprint(eps[0].Resolutions); s != c.season || e != c.episode || !eps[0].Monitored {
			t.Errorf("after %s: season %s, episode %s, monitored %v", c.body, s, e, eps[0].Monitored)
		}
	}
}
