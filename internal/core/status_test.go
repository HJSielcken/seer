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
