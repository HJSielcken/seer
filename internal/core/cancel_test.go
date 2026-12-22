package core

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/qbit"
	"github.com/HJSielcken/seer/internal/store"
)

// cancelSetup is a monitored series with two seasons of three episodes: the
// first downloads one by one, the second as a pack.
func cancelSetup(t *testing.T) (*Service, *fakeTorrent, store.Media, []int64) {
	t.Helper()
	svc, ft := newService(t, nil)
	ctx, st := context.Background(), svc.Store
	m := store.Media{Type: "tv", TMDBID: 1, Title: "Slow Horses"}
	if err := st.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	_ = st.SetMonitored(ctx, m.ID, true)
	_ = st.SetNewEpisodes(ctx, m.ID, store.NewNone)
	var ids []int64
	add := func(season int, eps ...int) {
		d := store.Download{MediaID: m.ID, Season: &season, Episodes: eps, Title: "x", InfoHash: fmt.Sprintf("h%d%d", season, eps[0]), Status: store.DownloadDownloading}
		if err := st.AddDownload(ctx, &d); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, d.ID)
	}
	for sn := 1; sn <= 2; sn++ {
		for ep := 1; ep <= 3; ep++ {
			if err := st.UpsertEpisode(ctx, &store.Episode{MediaID: m.ID, Season: sn, Episode: ep, Monitored: true}); err != nil {
				t.Fatal(err)
			}
			if sn == 1 {
				add(1, ep)
			}
		}
	}
	add(2, 1, 2, 3)
	return svc, ft, m, ids
}

func monitoredEpisodes(t *testing.T, svc *Service, mediaID int64) string {
	t.Helper()
	eps, err := svc.Store.Episodes(context.Background(), mediaID)
	if err != nil {
		t.Fatal(err)
	}
	out := ""
	for _, e := range eps {
		if e.Monitored {
			out += fmt.Sprintf("%d/%d ", e.Season, e.Episode)
		}
	}
	return out
}

func TestCancelStopsLookingForOnlyThose(t *testing.T) {
	svc, ft, m, ids := cancelSetup(t)
	ctx := context.Background()
	n, err := svc.CancelDownloads(ctx, []int64{ids[0], ids[1], ids[1], 999}, false, "harmen")
	if err != nil || n != 2 || len(ft.deleted) != 2 {
		t.Fatalf("cancelled %d, %v, deleted %v", n, err, ft.deleted)
	}
	if got := monitoredEpisodes(t, svc, m.ID); got != "1/3 2/1 2/2 2/3 " {
		t.Errorf("monitored %q", got)
	}
	if got, _ := svc.Store.Media(ctx, m.ID); !got.Monitored {
		t.Error("the series is off while other episodes are wanted")
	}
	if b, _ := svc.Store.Blocked(ctx, "h11"); b {
		t.Error("the release is blocked")
	}
	// A pack takes all its episodes along, and nothing is left after it.
	if n, err := svc.CancelDownloads(ctx, ids, false, "harmen"); err != nil || n != 2 {
		t.Fatalf("the rest: %d, %v", n, err)
	}
	if got := monitoredEpisodes(t, svc, m.ID); got != "" {
		t.Errorf("monitored %q", got)
	}
	if got, _ := svc.Store.Media(ctx, m.ID); got.Monitored {
		t.Error("the series is on with nothing to look for")
	}
}

func TestCancelKeepsNewEpisodes(t *testing.T) {
	svc, _, m, ids := cancelSetup(t)
	ctx := context.Background()
	_ = svc.Store.SetNewEpisodes(ctx, m.ID, store.NewEpisodes)
	if _, err := svc.CancelDownloads(ctx, ids, false, "harmen"); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.Store.Media(ctx, m.ID); !got.Monitored || got.NewEpisodes != store.NewEpisodes {
		t.Errorf("monitored %v, new episodes %q", got.Monitored, got.NewEpisodes)
	}
}

func TestCancelAndFindAnother(t *testing.T) {
	svc, _, m, ids := cancelSetup(t)
	ctx := context.Background()
	if n, err := svc.CancelDownloads(ctx, ids[3:], true, "harmen"); err != nil || n != 1 {
		t.Fatalf("%d, %v", n, err)
	}
	if b, _ := svc.Store.Blocked(ctx, "h21"); !b {
		t.Error("the release is not blocked")
	}
	if got := monitoredEpisodes(t, svc, m.ID); got != "1/1 1/2 1/3 2/1 2/2 2/3 " {
		t.Errorf("monitored %q", got)
	}
	select {
	case id := <-svc.queue:
		if id != m.ID {
			t.Errorf("searches %d", id)
		}
	default:
		t.Error("no search")
	}
}

func TestCancelMovieAndAuto(t *testing.T) {
	svc, _, m, ids := cancelSetup(t)
	ctx, st := context.Background(), svc.Store
	svc.Now = time.Now // as the store does
	film := store.Media{Type: "movie", TMDBID: 2, Title: "The Odyssey"}
	if err := st.UpsertMedia(ctx, &film); err != nil {
		t.Fatal(err)
	}
	_ = st.SetMonitored(ctx, film.ID, true)
	d := store.Download{MediaID: film.ID, InfoHash: "film", Title: "The.Odyssey.2026", Status: store.DownloadQueued}
	done := store.Download{MediaID: film.ID, InfoHash: "done", Status: store.DownloadImported}
	for _, x := range []*store.Download{&d, &done} {
		if err := st.AddDownload(ctx, x); err != nil {
			t.Fatal(err)
		}
	}
	eps, _ := st.Episodes(ctx, m.ID)
	if err := st.UnmonitorEpisodes(ctx, []int64{eps[0].ID}); err != nil {
		t.Fatal(err)
	}
	all, _ := st.Downloads(ctx, 0)
	auto := svc.AutoDownload(ctx, all)
	if !auto[d.ID] || auto[done.ID] || auto[ids[0]] || !auto[ids[1]] || !auto[ids[3]] {
		t.Errorf("auto = %v", auto)
	}
	if n, err := svc.CancelDownloads(ctx, []int64{d.ID, done.ID}, false, "harmen"); err != nil || n != 1 {
		t.Fatalf("%d, %v", n, err)
	}
	if got, _ := st.Media(ctx, film.ID); got.Monitored {
		t.Error("seer still looks for the movie")
	}
	if got, _ := st.Download(ctx, done.ID); got.Status != store.DownloadImported {
		t.Errorf("the finished one is %s", got.Status)
	}
	lines, err := svc.History(ctx, true, film.ID, 0, 0, EventCancelled)
	if err != nil || len(lines) != 1 || lines[0].Release.Name != "The.Odyssey.2026" || lines[0].Release.Note != "by harmen" || lines[0].Download == nil || lines[0].Download.ID != d.ID {
		t.Errorf("history %+v, %v", lines, err)
	}
	if lines, _ := svc.History(ctx, false, film.ID, 0, 0); lines[0].Download != nil {
		t.Error("the download is for who manages them")
	}
}

func TestDownloadFilesTellTheEpisodes(t *testing.T) {
	svc, ft, _, ids := cancelSetup(t)
	ctx := context.Background()
	d, err := svc.Store.Download(ctx, ids[3])
	if err != nil {
		t.Fatal(err)
	}
	const gb = 1 << 30
	ft.files = map[string][]qbit.File{d.InfoHash: {
		{Name: "Show.S02/Show.S02E01.mkv", Size: gb},
		{Name: "Show.S02/Show.S02E02E03.mkv", Size: gb},
		{Name: "Show.S02/Show.S01E09.mkv", Size: gb}, // another season
		{Name: "Show.S02/Show.S02E01.srt", Size: 9},
	}}
	files, err := svc.DownloadFiles(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for _, f := range files {
		got += fmt.Sprint(f.Episodes)
	}
	if got != "[1][2 3][][]" {
		t.Errorf("episodes %s", got)
	}
}
