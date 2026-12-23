package core

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

func TestOutcomeCountsEachReleaseOnce(t *testing.T) {
	no := func(why ...string) release.Scored { return release.Scored{Rejected: why} }
	got := outcomeOf([]release.Scored{
		no("unknown resolution", "cam/telesync", "too small (0.5 GB per hour)"),
		no("cam/telesync"),
		no("resolution 720p not allowed", "dubbed in Ukrainian"),
		no("title does not match", "cam/telesync"),
	}, []error{errors.New("EZTV: down"), errors.New("EZTV: down"), errors.New("1337x: 503: busy")})
	if want := "3 [{cam/telesync 2} {dubbed in Ukrainian 1}] [EZTV 1337x]"; fmt.Sprint(got.Found, got.Reasons, got.Failed) != want {
		t.Errorf("%v %v %v, want %s", got.Found, got.Reasons, got.Failed, want)
	}
}

func TestMovieNotFound(t *testing.T) {
	svc, _ := newService(t, []release.Release{rel("Dune.2021.HDCAM.1080p", 9, 900)})
	ctx := context.Background()
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Dune", Year: 2021, ReleaseDate: "2021-09-15", Monitored: true}
	if err := svc.Store.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	status := func(want string) {
		t.Helper()
		if sum, err := svc.Summarize(ctx, mustMedia(t, svc, m.ID)); err != nil || sum.Status != want {
			t.Errorf("status %q, %v, want %q", sum.Status, err, want)
		}
	}
	status(StatusWanted)
	if err := svc.SearchMedia(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	status(StatusNotFound)
	st := svc.MissingSearch(m.ID)
	if st.Busy || len(st.Outcomes) != 1 || st.Outcomes[0].Found != 1 || st.Outcomes[0].Reasons[0].Reason != "cam/telesync" {
		t.Errorf("%+v", st)
	}
	// In the queue it is searched again.
	svc.Enqueue(m.ID)
	if !svc.MissingSearch(m.ID).Busy {
		t.Error("not busy while it is queued")
	}
	status(StatusWanted)
	svc.outcomes.end(<-svc.queue)
	status(StatusNotFound)

	svc.DiskSpace = func(string) (uint64, uint64, error) { return 0, 1 << 46, nil }
	st2 := svc.Settings()
	st2.Paths.MoviesLibrary = t.TempDir()
	if err := svc.SaveSettings(ctx, st2); err != nil {
		t.Fatal(err)
	}
	if err := svc.SearchMedia(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	status(StatusSpace)
}

func TestSeasonNotFound(t *testing.T) {
	svc, ft := newService(t, []release.Release{
		rel("Show.S01E01.1080p.WEB-DL.x264", 2, 50),
		rel("Show.S01E02.480p.WEB-DL.x264", 1, 50),
		rel("Show.S01.1080p.WEB-DL.x264", 9, 50),
		rel("Other.S01E02.1080p.WEB-DL.x264", 2, 50),
	})
	ctx := context.Background()
	m := store.Media{Type: "tv", TMDBID: 2, Title: "Show", Year: 2020, Monitored: true}
	if err := svc.Store.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	// The third isn't out, so there is no complete season to take.
	for i, date := range []string{"2026-12-01", "2026-12-08", "2027-01-08"} {
		if err := svc.Store.UpsertEpisode(ctx, &store.Episode{MediaID: m.ID, Season: 1, Episode: i + 1, AirDate: date, Monitored: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.Store.MonitorSeasons(ctx, m.ID, []int{1}); err != nil {
		t.Fatal(err)
	}
	if err := svc.SearchMedia(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	// The pack fits, but the season isn't complete yet.
	want := "[{1 [2] 2 [{whole season 1} {resolution 480p not allowed 1}] []}]"
	if got := fmt.Sprint(svc.MissingSearch(m.ID).Outcomes); got != want || len(ft.added) != 1 {
		t.Errorf("%s, added %v, want %s", got, ft.added, want)
	}
	// What isn't looked for any more is forgotten.
	if err := svc.Store.SetSeasonMonitored(ctx, m.ID, 1, false); err != nil {
		t.Fatal(err)
	}
	if err := svc.SearchMedia(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if got := svc.MissingSearch(m.ID).Outcomes; len(got) != 0 {
		t.Errorf("still has %+v", got)
	}
}
