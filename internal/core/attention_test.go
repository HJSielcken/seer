package core

import (
	"context"
	"fmt"
	"testing"

	"github.com/HJSielcken/seer/internal/store"
)

func TestAttention(t *testing.T) {
	svc, _, m, ids := cancelSetup(t)
	ctx, st := context.Background(), svc.Store
	want := func(when, want string) {
		t.Helper()
		list, err := svc.Attention(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, a := range list {
			season := 0
			if a.Season != nil {
				season = *a.Season
			}
			got += fmt.Sprintf("%s %d %v %d %s;", a.Title, season, a.Episodes, len(a.Downloads), a.Why)
		}
		if got != want {
			t.Errorf("%s:\n got %s\nwant %s", when, got, want)
		}
	}
	set := func(id int64, status string) {
		t.Helper()
		d, err := st.Download(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		d.Status = status
		if err := st.UpdateDownload(ctx, &d); err != nil {
			t.Fatal(err)
		}
	}
	want("while all run", "")
	set(ids[0], store.DownloadFailed)
	set(ids[1], store.DownloadFailed)
	want("before seer searched again", "")
	_ = st.TouchSearched(ctx, m.ID)
	want("after it found nothing", "Slow Horses 1 [1 2] 2 nothing;")

	// Another download for episode 1 takes over, also once it is cancelled.
	one := 1
	d := store.Download{MediaID: m.ID, Season: &one, Episodes: []int{1}, Title: "y", InfoHash: "again", Status: store.DownloadDownloading}
	if err := st.AddDownload(ctx, &d); err != nil {
		t.Fatal(err)
	}
	want("while another runs", "Slow Horses 1 [2] 1 nothing;")
	set(d.ID, store.DownloadRemoved)
	want("after cancelling that", "Slow Horses 1 [2] 1 nothing;")

	eps, _ := st.Episodes(ctx, m.ID)
	_ = st.UnmonitorEpisodes(ctx, []int64{eps[1].ID})
	want("with auto-download off", "Slow Horses 1 [2] 1 off;")
	if err := st.DismissDownloads(ctx, []int64{ids[1]}); err != nil {
		t.Fatal(err)
	}
	want("after dismissing", "")

	film := store.Media{Type: "movie", TMDBID: 2, Title: "The Odyssey"}
	if err := st.UpsertMedia(ctx, &film); err != nil {
		t.Fatal(err)
	}
	f := store.Download{MediaID: film.ID, InfoHash: "film", Title: "f", Status: store.DownloadFailed}
	if err := st.AddDownload(ctx, &f); err != nil {
		t.Fatal(err)
	}
	want("a movie", "The Odyssey 0 [] 1 off;")
}
