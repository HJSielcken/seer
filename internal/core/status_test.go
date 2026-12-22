package core

import (
	"context"
	"testing"

	"github.com/HJSielcken/seer/internal/store"
)

// A title that was only asked for is not in the library until that is approved.
func TestStatusFollowsRequest(t *testing.T) {
	svc, _ := newService(t, nil)
	ctx := context.Background()
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Moana"}
	if err := svc.Store.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	check := func(step, want string, inLibrary bool) {
		t.Helper()
		sum, err := svc.Summarize(ctx, mustMedia(t, svc, m.ID))
		if err != nil || sum.Status != want {
			t.Errorf("%s: status %q, %v, want %q", step, sum.Status, err, want)
		}
		lib, err := svc.Library(ctx)
		if err != nil || (len(lib) == 1) != inLibrary {
			t.Errorf("%s: %d titles in the library, %v", step, len(lib), err)
		}
	}
	ask := func(status string) store.Request {
		t.Helper()
		r := store.Request{MediaID: m.ID, UserID: "u", Status: status}
		if err := svc.Store.AddRequest(ctx, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	set := func(r store.Request, status string) {
		t.Helper()
		if err := svc.Store.SetRequestStatus(ctx, r.ID, status, "admin"); err != nil {
			t.Fatal(err)
		}
	}

	check("added by hand", StatusUnmonitored, true)
	first := ask(store.RequestPending)
	check("waiting", StatusPending, false)
	set(first, store.RequestDeclined)
	check("declined", StatusDeclined, false)
	second := ask(store.RequestPending)
	check("asked again", StatusPending, false)
	set(second, store.RequestWithdrawn)
	check("withdrawn again", StatusDeclined, false)
	ask(store.RequestApproved)
	check("approved, then no longer monitored", StatusUnmonitored, true)

	ask(store.RequestPending)
	if err := svc.Store.SetMonitored(ctx, m.ID, true); err != nil {
		t.Fatal(err)
	}
	check("monitored", StatusWanted, true)
}

// What isn't out yet is waited for, not searched.
func TestStatusOfWhatIsNotOut(t *testing.T) {
	svc, _ := newService(t, nil)
	ctx := context.Background()
	day := func(n int) string { return svc.Now().UTC().AddDate(0, 0, n).Format("2006-01-02") }
	status := func(name, want string, id int64) {
		t.Helper()
		if sum, err := svc.Summarize(ctx, mustMedia(t, svc, id)); err != nil || sum.Status != want {
			t.Errorf("%s: %q, %v, want %q", name, sum.Status, err, want)
		}
	}
	for i, c := range []struct{ name, date, want string }{
		{"announced", day(30), StatusWaiting},
		{"in cinemas", day(-10), StatusWaiting},
		{"cinema release long ago", day(-200), StatusWanted},
		{"no date", "", StatusWanted},
	} {
		m := store.Media{Type: "movie", TMDBID: int64(i + 1), Title: c.name, ReleaseDate: c.date, Monitored: true}
		if err := svc.Store.UpsertMedia(ctx, &m); err != nil {
			t.Fatal(err)
		}
		status(c.name, c.want, m.ID)
	}
	m := runningShow(t, svc)
	if err := svc.Store.MonitorEpisodes(ctx, m.ID, nil, store.NewSeasons, true); err != nil {
		t.Fatal(err)
	}
	// It has a file of season 1, so that is all there is to have.
	status("only new seasons", StatusAvailable, m.ID)
	if err := svc.Store.SetEpisodeFile(ctx, m.ID, 1, 1, false); err != nil {
		t.Fatal(err)
	}
	status("only new seasons, nothing here", StatusWaiting, m.ID)
	if err := svc.Store.SetNewEpisodes(ctx, m.ID, store.NewNone); err != nil {
		t.Fatal(err)
	}
	status("nothing to get", StatusUnmonitored, m.ID)
	if err := svc.Store.MonitorSeasons(ctx, m.ID, []int{3}); err != nil {
		t.Fatal(err)
	}
	status("a season that still has to come", StatusWaiting, m.ID)
	if err := svc.Store.MonitorSeasons(ctx, m.ID, []int{2}); err != nil {
		t.Fatal(err)
	}
	status("episodes that are out", StatusWanted, m.ID)
}
