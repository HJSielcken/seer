package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/store"
)

func TestOutages(t *testing.T) {
	svc, _ := newService(t, nil)
	ctx := context.Background()
	now := svc.Now()
	svc.Now = func() time.Time { return now }
	kinds := func() (out []string) {
		ev, _ := svc.Store.Events(ctx, 0, 50, 0)
		for i := range ev {
			out = append(out, ev[len(ev)-1-i].Kind+" "+ev[len(ev)-1-i].Title)
		}
		return out
	}
	check := func(problem string, wait time.Duration, want int) {
		t.Helper()
		now = now.Add(wait)
		svc.checkOutages(ctx, []probe{{"q", "qBittorrent", problem, problemAfter}})
		if got := kinds(); len(got) != want {
			t.Fatalf("%v, want %d", got, want)
		}
	}
	check("", 0, 0)
	check("refused", 0, 0)                // only just
	check("", 5*time.Minute, 0)           // a short one is nobody's business
	check("refused", 5*time.Minute, 0)    // starts again
	check("refused", 10*time.Minute, 0)   //
	check("refused", 10*time.Minute, 1)   // it lasts
	check("refused", 24*time.Hour, 1)     // told once
	check(unknownState, 5*time.Minute, 1) // says nothing
	check("", 5*time.Minute, 2)           // over
	check("", 5*time.Minute, 2)
	if got := kinds(); got[0] != "broken qBittorrent" || got[1] != "solved qBittorrent" {
		t.Fatal(got)
	}
	// Something that isn't set up any more is forgotten.
	check("refused", 0, 2)
	svc.checkOutages(ctx, nil)
	if ps, _ := svc.Store.Outages(ctx); len(ps) != 0 {
		t.Fatal(ps)
	}
}

func TestIndexerProbe(t *testing.T) {
	svc, _ := newService(t, nil)
	state := func() string {
		for _, p := range svc.probes(context.Background()) {
			if p.key == "indexer:fake" {
				return p.problem
			}
		}
		return "none"
	}
	if got := state(); got != unknownState {
		t.Fatal(got)
	}
	for i := range indexerFails {
		if got := state(); got != unknownState {
			t.Fatal(i, got)
		}
		svc.health.record("fake", 0, 0, errors.New("away"), svc.Now())
	}
	if got := state(); got != "away" {
		t.Fatal(got)
	}
	svc.health.record("fake", 0, 0, nil, svc.Now())
	if got := state(); got != "" {
		t.Fatal(got)
	}
}

func TestOutageRecipients(t *testing.T) {
	svc, _ := newService(t, nil)
	ctx := context.Background()
	for _, u := range []struct {
		name, perm string
		events     []string
	}{
		{"boss", store.PermManageSettings, []string{EventBroken}},
		{"quiet", store.PermManageSettings, []string{EventImported}},
		{"kid", store.PermRequest, []string{EventBroken}},
	} {
		if _, err := svc.Store.UpsertUser(ctx, store.User{ID: u.name, Name: u.name, Permissions: []string{u.perm}}, true); err != nil {
			t.Fatal(err)
		}
		if err := svc.Store.SetUserPrefs(ctx, u.name, store.UserPrefs{Email: u.name + "@example.com", NotifyEvents: u.events}); err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range []string{EventBroken, EventSolved} {
		if got := svc.recipients(ctx, kind, 0, telling{}); len(got) != 1 || got[0].Name != "boss" {
			t.Errorf("%s: %+v", kind, got)
		}
	}
}
