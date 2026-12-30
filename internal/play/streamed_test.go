package play

import (
	"context"
	"errors"
	"os/exec"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/stream"
)

var streamer = store.User{ID: "kid", Name: "kid", Permissions: []string{store.PermWatch, store.PermCast, store.PermStream}}

func (l *lab) streams(t *testing.T) []Going {
	t.Helper()
	list, err := l.Continue(context.Background(), streamer)
	if err != nil {
		t.Fatal(err)
	}
	out := []Going{}
	for _, g := range list {
		if g.Streamed {
			out = append(out, g)
		}
	}
	return out
}

func TestContinueStream(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	l, ctx := newLab(t, nil), context.Background()
	l.settings.Play.Stream.Enabled = true
	airs := "2026-01-01"
	l.NextStream = func(_ context.Context, x stream.Title, kept []byte) (stream.Title, string, string, error) {
		x.Episode++
		x.Line = "S01E03 Third"
		return x, airs, "pack-3", nil
	}
	id, _ := l.torrent(t, "A.Show.S01E02.mp4")
	st, _ := l.Streams.Get(id)
	st.Source.ID, st.Source.Kept = "release-2", []byte(`{"title":"A Show S01"}`)
	wish := Request{Stream: id, Device: Device{Name: "Firefox", Containers: []string{"mp4"}, Video: []string{"h264"}, Audio: []string{"aac"}}}
	p, err := l.Start(ctx, streamer, wish)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.streams(t)) != 0 {
		t.Error("nothing was watched yet")
	}
	at := 30.0
	if err := l.Stop(ctx, streamer, p.ID, &at, false); err != nil {
		t.Fatal(err)
	}
	list, err := l.Continue(ctx, streamer)
	if err != nil || len(list) != 3 {
		t.Fatalf("%+v %v", list, err)
	}
	if g := list[0]; !g.Streamed || g.Stream != "release-2" || g.TMDBID != 9 || g.MediaID != 0 || g.Position != 30 || g.Duration < 59 || g.Line != "S01E02 Second" {
		t.Errorf("the last comes first: %+v", g)
	}
	if list, _ := l.Continue(ctx, store.User{ID: "local", Permissions: []string{store.PermStream}}); len(list) != 0 {
		t.Errorf("somebody else: %+v", list)
	}
	title, kept, ok := l.StreamedWith(ctx, streamer, "release-2")
	if !ok || title.Episode != 2 || string(kept) != `{"title":"A Show S01"}` {
		t.Error(title, string(kept), ok)
	}
	if _, _, ok := l.StreamedWith(ctx, kid, ""); ok {
		t.Error("nothing is no release")
	}

	// Also another torrent goes on there.
	if p, err = l.Start(ctx, streamer, wish); err != nil || p.Position != 30 {
		t.Fatal(p.Position, err)
	}
	if _, err := l.Seen(ctx, streamer, p.ID, Report{Position: p.Duration - 1, Plays: true}); err != nil {
		t.Fatal(err)
	}
	if x := l.streams(t); len(x) != 1 || x[0].Stream != "pack-3" || x[0].Episode != 3 || x[0].Position != 0 {
		t.Errorf("the next episode: %+v", x)
	}
	if _, err := l.Seen(ctx, streamer, p.ID, Report{Position: 20, Plays: true}); err != nil {
		t.Fatal(err)
	}
	if x := l.streams(t); len(x) != 1 || x[0].Episode != 2 || x[0].Position != 20 {
		t.Errorf("they went back: %+v", x)
	}

	airs = time.Now().AddDate(0, 0, 3).Format(time.DateOnly)
	if err := l.SetWatched(ctx, streamer, Mark{Type: "tv", TMDBID: 9, Watched: true}); err != nil || len(l.streams(t)) != 0 {
		t.Error("the next one isn't out yet", err)
	}
	if err := l.SetWatched(ctx, streamer, Mark{Type: "tv", TMDBID: 9}); err != nil {
		t.Error(err)
	}
	if _, ok := l.streamedOf(ctx, "kid", title); ok {
		t.Error("it was taken out")
	}
}

func TestStreamAndLibrary(t *testing.T) {
	t.Parallel()
	l, ctx := newLab(t, nil), context.Background()
	l.settings.Play.Stream.Enabled = true
	put := func(typ string, tmdbID int64, episode int, position float64, at time.Time) {
		if err := l.putStreamed(ctx, "kid", streamed{Title: stream.Title{Type: typ, TMDBID: tmdbID, Season: min(episode, 1), Episode: episode}, ID: "x", Position: position, Duration: 100, At: at}); err != nil {
			t.Fatal(err)
		}
	}
	put("movie", 1, 0, 50, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if x := l.streams(t); len(x) != 0 {
		t.Errorf("they went on with the file: %+v", x)
	}
	put("movie", 1, 0, 50, time.Now())
	if x := l.streams(t); len(x) != 1 || x[0].MediaID != l.film {
		t.Errorf("the stream was later: %+v", x)
	}
	if err := l.SetWatched(ctx, streamer, Mark{MediaID: l.film, Watched: true}); err != nil || len(l.streams(t)) != 0 {
		t.Error("it was watched", err)
	}
	put("tv", 2, 2, 0, time.Now())
	if x := l.streams(t); len(x) != 1 {
		t.Errorf("%+v", x)
	}
	if err := l.Store.UpsertEpisode(ctx, &store.Episode{MediaID: l.shown, Season: 1, Episode: 3, HasFile: true}); err != nil {
		t.Fatal(err)
	}
	put("tv", 2, 3, 0, time.Now())
	if list, err := l.Continue(ctx, streamer); err != nil || list[0].Streamed || list[0].Episode != 3 || list[0].MediaID != l.shown {
		t.Errorf("the next one is in the library: %+v %v", list, err)
	}
	l.NextStream = func(context.Context, stream.Title, []byte) (stream.Title, string, string, error) {
		return stream.Title{}, "", "", errors.New("no answer")
	}
	put("movie", 7, 0, 10, time.Now())
	_ = l.SetWatched(ctx, streamer, Mark{Type: "movie", TMDBID: 7, Watched: true})
	if _, ok := l.streamedOf(ctx, "kid", stream.Title{Type: "movie", TMDBID: 7}); ok {
		t.Error("a movie is done")
	}
}
