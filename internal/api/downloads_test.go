package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/core"
	"github.com/HJSielcken/seer/internal/qbit"
	"github.com/HJSielcken/seer/internal/store"
)

// lateTorrent tells the new state only on the third time it is asked, as
// qBittorrent does until it looks again.
type lateTorrent struct {
	mcpTorrent
	state map[string]string
	next  map[string]string
	calls []string // what was asked of it, with the hashes
	asked int
}

func (f *lateTorrent) Torrents(_ context.Context, _ string, hashes ...string) ([]qbit.Torrent, error) {
	if f.asked++; f.asked == 3 {
		for h, s := range f.next {
			f.state[h] = s
		}
	}
	var out []qbit.Torrent
	for h, s := range f.state {
		if len(hashes) == 0 || slices.Contains(hashes, h) {
			out = append(out, qbit.Torrent{Hash: h, State: s})
		}
	}
	return out, nil
}

func (f *lateTorrent) set(action, state string, hashes []string) error {
	f.calls, f.asked, f.next = append(f.calls, action+" "+strings.Join(hashes, " ")), 0, map[string]string{}
	for _, h := range hashes {
		f.next[h] = state
	}
	return nil
}
func (f *lateTorrent) Pause(_ context.Context, h ...string) error {
	return f.set("pause", "stoppedDL", h)
}
func (f *lateTorrent) Resume(_ context.Context, h ...string) error {
	return f.set("resume", "downloading", h)
}
func (f *lateTorrent) ForceStart(context.Context, bool, ...string) error { return nil }
func (f *lateTorrent) Recheck(context.Context, ...string) error          { return nil }
func (f *lateTorrent) Reannounce(context.Context, ...string) error       { return nil }
func (f *lateTorrent) TopPriority(context.Context, ...string) error      { return nil }
func (f *lateTorrent) Transfer(context.Context) (qbit.TransferInfo, error) {
	return qbit.TransferInfo{}, nil
}

// The first look at the downloads after an action has to show what it did.
func TestPauseShowsAtOnce(t *testing.T) {
	srv := newTestServer(t)
	svc, ctx := svcOf(t, srv), context.Background()
	qb := &lateTorrent{state: map[string]string{"aa": "downloading", "bb": "downloading", "cc": "downloading", "other": "downloading"}}
	svc.NewTorrent = func(config.Settings) core.TorrentClient { return qb }
	if err := svc.SaveSettings(ctx, svc.Settings()); err != nil {
		t.Fatal(err)
	}
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Heat"}
	if err := svc.Store.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	for _, d := range []store.Download{{InfoHash: "aa", Status: store.DownloadDownloading}, {InfoHash: "bb", Status: store.DownloadQueued}, {InfoHash: "cc", Status: store.DownloadCompleted}} {
		d.MediaID = m.ID
		if err := svc.Store.AddDownload(ctx, &d); err != nil {
			t.Fatal(err)
		}
	}
	admin := client()
	do(t, admin, "POST", srv.URL+"/api/auth/login", `{"username":"harmen","password":"admin-pw"}`)
	states := func() string {
		t.Helper()
		var list []downloadView
		get(t, admin, srv.URL+"/api/downloads", &list)
		var out []string
		for _, d := range list {
			out = append(out, d.InfoHash+" "+d.Live.State)
		}
		slices.Sort(out)
		return strings.Join(out, ", ")
	}
	for _, c := range []struct {
		path, body string
		code       int
		want       string
	}{
		{"/1/pause", "", http.StatusNoContent, "aa stoppedDL, bb downloading, cc downloading"},
		{"/1/resume", "", http.StatusNoContent, "aa downloading, bb downloading, cc downloading"},
		{"/pause", `{"ids":[2]}`, http.StatusOK, "aa downloading, bb stoppedDL, cc downloading"},
		{"/pause", `{"ids":[99]}`, http.StatusOK, "aa downloading, bb stoppedDL, cc downloading"},
		{"/pause", `{}`, http.StatusOK, "aa stoppedDL, bb stoppedDL, cc downloading"},
		{"/resume", `{}`, http.StatusOK, "aa downloading, bb downloading, cc downloading"},
	} {
		if code := do(t, admin, "POST", srv.URL+"/api/downloads"+c.path, c.body); code != c.code {
			t.Errorf("%s %s = %d", c.path, c.body, code)
		}
		if got := states(); got != c.want {
			t.Errorf("after %s %s: %s, want %s", c.path, c.body, got, c.want)
		}
	}
	// All at once, and never without a hash: that is everything in qBittorrent.
	if len(qb.calls) != 5 || slices.ContainsFunc(qb.calls, func(c string) bool { return strings.HasSuffix(c, " ") || strings.Contains(c, "other") }) {
		t.Error(qb.calls)
	}
}

// What never gets to the new state doesn't keep the page waiting for long.
func TestUntilShownGivesUp(t *testing.T) {
	qb := &lateTorrent{state: map[string]string{"aa": "error"}}
	start := time.Now()
	untilShown(context.Background(), qb, qbit.Torrent.Paused, "aa")
	if took := time.Since(start); took < showTimeout || took > showTimeout+2*time.Second {
		t.Error(took)
	}
}
