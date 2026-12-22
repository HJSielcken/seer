package core

import (
	"context"
	"fmt"
	"testing"

	"github.com/HJSielcken/seer/internal/store"
)

// chosen lists the monitored episodes as "1x1 2x3".
func chosen(t *testing.T, svc *Service, id int64) string {
	t.Helper()
	eps, err := svc.Store.Episodes(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	out := ""
	for _, e := range eps {
		if e.Monitored {
			out += fmt.Sprintf(" %dx%d", e.Season, e.Episode)
		}
	}
	return out
}

// runningShow has a special, season 1 (first episode on disk), season 2
// halfway and season 3 announced. Today is 2026-12-21 in newService.
func runningShow(t *testing.T, svc *Service) store.Media {
	t.Helper()
	ctx := context.Background()
	m := store.Media{Type: "tv", TMDBID: 7, Title: "Running"}
	if err := svc.Store.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	day := func(n int) string { return svc.Now().UTC().AddDate(0, 0, n).Format("2006-01-02") }
	for _, e := range []store.Episode{
		{Season: 0, Episode: 1, AirDate: day(5)},
		{Season: 1, Episode: 1, AirDate: day(-400), HasFile: true}, {Season: 1, Episode: 2, AirDate: day(-393)},
		{Season: 2, Episode: 1, AirDate: day(-7)}, {Season: 2, Episode: 2, AirDate: day(0)}, {Season: 2, Episode: 3, AirDate: day(7)},
		{Season: 3, Episode: 1},
	} {
		e.MediaID = m.ID
		if err := svc.Store.UpsertEpisode(ctx, &e); err != nil {
			t.Fatal(err)
		}
	}
	return m
}

func TestMonitorChoices(t *testing.T) {
	for choice, want := range map[string]struct{ eps, follow string }{
		MonitorAll:     {" 1x1 1x2 2x1 2x2 2x3 3x1", store.NewEpisodes},
		MonitorFuture:  {" 2x2 2x3 3x1", store.NewEpisodes},
		MonitorMissing: {" 1x2 2x1 2x2 2x3 3x1", store.NewEpisodes},
		MonitorFirst:   {" 1x1 1x2", store.NewNone},
		MonitorLatest:  {" 2x1 2x2 2x3 3x1", store.NewEpisodes},
	} {
		t.Run(choice, func(t *testing.T) {
			svc, _ := newService(t, nil)
			ctx := context.Background()
			m := runningShow(t, svc)
			// What was monitored before doesn't matter.
			_ = svc.Store.MonitorSeasons(ctx, m.ID, []int{0, 1})
			who := Requester{ID: "u1", Name: "ann"}
			for range 2 { // twice, for one request
				if err := svc.MonitorSeries(ctx, m.ID, choice, who); err != nil {
					t.Fatal(err)
				}
			}
			got, _ := svc.Store.Media(ctx, m.ID)
			if eps := chosen(t, svc, m.ID); eps != want.eps || got.NewEpisodes != want.follow || !got.Monitored {
				t.Errorf("monitored %v:%s, new: %s", got.Monitored, eps, got.NewEpisodes)
			}
			reqs, _ := svc.Store.Requests(ctx, "u1", "", 0)
			if len(reqs) != 1 || reqs[0].Monitor != choice {
				t.Errorf("requests = %+v", reqs)
			}
			// Taking it back leaves nothing to look for.
			if _, err := svc.WithdrawRequest(ctx, reqs[0].ID, false, "ann"); err != nil {
				t.Fatal(err)
			}
			if got, _ = svc.Store.Media(ctx, m.ID); got.Monitored || chosen(t, svc, m.ID) != "" || got.NewEpisodes != store.NewNone {
				t.Errorf("after withdrawing: monitored %v:%s, new: %s", got.Monitored, chosen(t, svc, m.ID), got.NewEpisodes)
			}
		})
	}
}

func TestNewEpisodesFollowTheChoice(t *testing.T) {
	svc, _ := newService(t, nil)
	recent := svc.Now().UTC().AddDate(0, 0, -2).Format("2006-01-02")
	for _, c := range []struct {
		follow          string
		season          int
		airDate         string
		seasonMonitored bool
		want            bool
	}{
		{store.NewEpisodes, 2, recent, false, true},        // the running season, listed late
		{store.NewEpisodes, 2, "2010-01-01", false, false}, // an old one that was missing from TMDB
		{store.NewEpisodes, 1, recent, false, false},
		{store.NewEpisodes, 3, "", false, true},
		{store.NewSeasons, 2, recent, false, false},
		{store.NewSeasons, 3, recent, false, true},
		{store.NewNone, 3, recent, false, false},
		{store.NewNone, 1, recent, true, true}, // a season you monitor stays complete
		{store.NewEpisodes, 0, recent, true, false},
	} {
		got := svc.monitorsNew(store.Media{NewEpisodes: c.follow}, store.Episode{Season: c.season, AirDate: c.airDate}, c.seasonMonitored, 2)
		if got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

func TestUnmonitoringTheLatestSeasonStopsItsNewEpisodes(t *testing.T) {
	svc, _ := newService(t, nil)
	ctx := context.Background()
	m := runningShow(t, svc)
	if err := svc.MonitorSeries(ctx, m.ID, MonitorFuture, Requester{ID: "u1"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		season int
		want   string
	}{{2, store.NewEpisodes}, {3, store.NewSeasons}} {
		if err := svc.Store.SetSeasonMonitored(ctx, m.ID, c.season, false); err != nil {
			t.Fatal(err)
		}
		if got, _ := svc.Store.Media(ctx, m.ID); got.NewEpisodes != c.want {
			t.Errorf("without season %d: %s, want %s", c.season, got.NewEpisodes, c.want)
		}
	}
}

func TestRequestSeriesByChoice(t *testing.T) {
	svc, _, _, _ := arrSetup(t, nil)
	ctx := context.Background()
	ann := Requester{ID: "a", Name: "ann", Approved: true}
	m, err := svc.Request(ctx, "tv", 95396, nil, MonitorFuture, ann)
	if err != nil {
		t.Fatal(err)
	}
	if got := chosen(t, svc, m.ID); got != " 2x1 2x2" {
		t.Errorf("future:%s", got)
	}
	// Someone else's request adds to that.
	if m, err = svc.Request(ctx, "tv", 95396, nil, MonitorFirst, Requester{ID: "b", Name: "bob", Approved: true}); err != nil {
		t.Fatal(err)
	}
	if got := chosen(t, svc, m.ID); got != " 1x1 1x2 1x3 1x4 2x1 2x2" || m.NewEpisodes != store.NewEpisodes {
		t.Errorf("future and first:%s, new: %s", got, m.NewEpisodes)
	}
	// Once the series is off, a request doesn't wake what was monitored.
	if err := svc.Store.SetMonitored(ctx, m.ID, false); err != nil {
		t.Fatal(err)
	}
	if m, err = svc.Request(ctx, "tv", 95396, []int{2}, "", ann); err != nil {
		t.Fatal(err)
	}
	if got := chosen(t, svc, m.ID); got != " 2x1 2x2" || !m.Monitored {
		t.Errorf("season 2 only:%s", got)
	}
	// A request that waits is carried out as asked once approved.
	if _, err := svc.Request(ctx, "tv", 1399, nil, MonitorFirst, Requester{ID: "c", Name: "cas"}); err != nil {
		t.Fatal(err)
	}
	reqs, _ := svc.Store.Requests(ctx, "c", "", 0)
	if len(reqs) != 1 || reqs[0].Status != store.RequestPending || chosen(t, svc, reqs[0].MediaID) != "" {
		t.Fatalf("pending: %+v", reqs)
	}
	if _, err := svc.DecideRequest(ctx, reqs[0].ID, true, "harmen"); err != nil {
		t.Fatal(err)
	}
	if got := chosen(t, svc, reqs[0].MediaID); got != " 1x1" {
		t.Errorf("approved:%s", got)
	}
}
