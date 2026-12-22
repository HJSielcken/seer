package core

import (
	"context"
	"errors"
	"testing"

	"github.com/HJSielcken/seer/internal/store"
)

func TestWithdrawMovie(t *testing.T) {
	svc, ft := newService(t, nil)
	ctx, st := context.Background(), svc.Store
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Artificial"}
	if err := st.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	_ = st.SetMonitored(ctx, m.ID, true)
	add := func(user string) store.Request {
		r := store.Request{MediaID: m.ID, UserID: user, RequestedBy: user}
		if err := st.AddRequest(ctx, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	a, again, b := add("ann"), add("ann"), add("bob")
	d := store.Download{MediaID: m.ID, InfoHash: "abc", Status: store.DownloadDownloading}
	if err := st.AddDownload(ctx, &d); err != nil {
		t.Fatal(err)
	}

	// Bob still wants it, so nothing stops.
	w, err := svc.WithdrawRequest(ctx, a.ID, true, "harmen")
	if err != nil || w.Stops || w.Downloads != 0 || len(w.Others) != 1 {
		t.Fatalf("first: %+v, %v", w, err)
	}
	if r, _ := st.Request(ctx, again.ID); r.Status != store.RequestWithdrawn {
		t.Errorf("Ann's second request for the same is %s", r.Status)
	}
	if got, _ := st.Media(ctx, m.ID); !got.Monitored || len(ft.deleted) != 0 {
		t.Errorf("monitored %v, deleted %v", got.Monitored, ft.deleted)
	}
	if by, _ := st.Requesters(ctx, m.ID); by["ann"] || !by["bob"] {
		t.Errorf("requesters = %v", by)
	}

	w, err = svc.WithdrawRequest(ctx, b.ID, true, "harmen")
	if err != nil || !w.Stops || w.Downloads != 1 {
		t.Fatalf("second: %+v, %v", w, err)
	}
	if got, _ := st.Media(ctx, m.ID); got.Monitored || len(ft.deleted) != 1 {
		t.Errorf("monitored %v, deleted %v", got.Monitored, ft.deleted)
	}
	if got, _ := st.Download(ctx, d.ID); got.Status != store.DownloadRemoved {
		t.Errorf("download is %s", got.Status)
	}
	if _, err := svc.WithdrawRequest(ctx, b.ID, false, "harmen"); !errors.Is(err, ErrNotOpen) {
		t.Errorf("twice: %v", err)
	}
}

func TestWithdrawSeasons(t *testing.T) {
	svc, ft := newService(t, nil)
	ctx, st := context.Background(), svc.Store
	m := store.Media{Type: "tv", TMDBID: 1, Title: "The Wire", Monitored: true}
	if err := st.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	_ = st.SetMonitored(ctx, m.ID, true)
	for sn := 1; sn <= 3; sn++ {
		if err := st.UpsertEpisode(ctx, &store.Episode{MediaID: m.ID, Season: sn, Episode: 1, Monitored: true}); err != nil {
			t.Fatal(err)
		}
		s := sn
		if err := st.AddDownload(ctx, &store.Download{MediaID: m.ID, Season: &s, Episodes: []int{1}, InfoHash: string(rune('a' + sn)), Status: store.DownloadDownloading}); err != nil {
			t.Fatal(err)
		}
	}
	monitored := func() (out []int) {
		eps, _ := st.Episodes(ctx, m.ID)
		for _, e := range eps {
			if e.Monitored {
				out = append(out, e.Season)
			}
		}
		return out
	}
	all := store.Request{MediaID: m.ID, UserID: "ann", RequestedBy: "ann"} // no seasons: all of them
	two := store.Request{MediaID: m.ID, UserID: "bob", RequestedBy: "bob", Seasons: []int{2}}
	for _, r := range []*store.Request{&all, &two} {
		if err := st.AddRequest(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	w, err := svc.WithdrawRequest(ctx, all.ID, true, "harmen")
	if err != nil || len(w.Seasons) != 2 || w.Downloads != 2 || len(ft.deleted) != 2 {
		t.Fatalf("%+v, %v, deleted %v", w, err, ft.deleted)
	}
	if got, _ := st.Media(ctx, m.ID); !got.Monitored || len(monitored()) != 1 || monitored()[0] != 2 {
		t.Errorf("series %v, seasons %v", got.Monitored, monitored())
	}
	// Keeping the download leaves it alone; the series has nothing left to look for.
	if _, err := svc.WithdrawRequest(ctx, two.ID, false, "harmen"); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Media(ctx, m.ID); got.Monitored || len(monitored()) != 0 || len(ft.deleted) != 2 {
		t.Errorf("series %v, seasons %v, deleted %v", got.Monitored, monitored(), ft.deleted)
	}
}
