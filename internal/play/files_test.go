package play

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/subs"
)

// fakeFiles is what seer knows of the one file there is.
type fakeFiles struct {
	list []subs.Playing
	text string
	gone []string // paths that were deleted
}

func (f *fakeFiles) Gone(paths []string) bool {
	return len(paths) > 0 && !slices.ContainsFunc(paths, func(p string) bool { return !slices.Contains(f.gone, p) })
}

func (f *fakeFiles) PlayingFile(_ context.Context, _ int64, path string) (int64, bool) {
	return 7, path == "/media/film.mkv"
}
func (f *fakeFiles) PlayingSubtitles(context.Context, int64) ([]subs.Playing, error) {
	return f.list, nil
}
func (f *fakeFiles) PlayingText(context.Context, int64, string) ([]subs.Cue, error) {
	return subs.ParseSRT([]byte(f.text)), nil
}

func TestSubtitleAddedWhilePlaying(t *testing.T) {
	l, ctx := newLab(t, nil), context.Background()
	inside := []subs.Playing{{Key: "track:3", Lang: "en", Embedded: true, Tags: subs.TagsIn}, {Key: "track:4", Lang: "nl", Embedded: true}}
	files := &fakeFiles{list: inside}
	l.Files = files
	p, err := l.Start(ctx, kid, Request{MediaID: l.film})
	if err != nil {
		t.Fatal(err)
	}
	if p.File != 7 || len(p.Subtitles) != 2 || p.Subtitles[0].Key != "track:3" || p.Subtitles[0].Tags != "in" || p.Subtitles[1].Tags != "" {
		t.Fatalf("file %d with %+v", p.File, p.Subtitles)
	}
	if err := l.SetDelay(ctx, kid, p.ID, Delay{3, 2}); err != nil {
		t.Fatal(err)
	}

	// The track without its tags is a file, which Jellyfin doesn't list yet.
	clean := subs.Playing{Key: "film.en.srt", Lang: "en", Name: "HI tags removed", Tags: subs.TagsOut, Version: 5}
	files.list = append([]subs.Playing{clean}, inside...)
	files.text = "1\n00:00:01,000 --> 00:00:02,500 X1:0\n{\\an8}<font color=\"red\">Hello</font>\n<i>there</i>\n"
	now, err := l.SubtitlesChanged(ctx, kid, p.ID, Changed{Key: "film.en.srt", Same: true, Subtitle: 3})
	if err != nil {
		t.Fatal(err)
	}
	first := now.Subtitles[0]
	if len(now.Subtitles) != 3 || now.Subtitle != first.Index || first.Index < ownFrom || first.Delay != 2 {
		t.Fatalf("now %+v", now)
	}
	part := func(url string) string { return strings.TrimPrefix(url, "/api/play/"+p.ID+"/") }
	if got := l.get(kid, p.ID, part(first.URL), "").Body.String(); got != "WEBVTT\n\n00:00:01.000 --> 00:00:02.500\nHello\n<i>there</i>\n" {
		t.Errorf("text = %q", got)
	}

	// When the file changes the text does too, at another address.
	files.list[0].Version, files.text = 6, "1\n00:00:01,000 --> 00:00:02,500\nBye\n"
	again, err := l.SubtitlesChanged(ctx, kid, p.ID, Changed{Subtitle: first.Index})
	if err != nil || again.Subtitle != first.Index || again.Subtitles[0].URL == first.URL {
		t.Fatalf("again %+v, %v", again, err)
	}
	if got := l.get(kid, p.ID, part(again.Subtitles[0].URL), "").Body.String(); !strings.Contains(got, "Bye") {
		t.Errorf("text = %q", got)
	}

	// The next playback has it under the same number.
	index := first.Index
	next, err := l.Start(ctx, kid, Request{MediaID: l.film, Subtitle: &index})
	if err != nil || next.Subtitle != index || next.Subtitles[0].Delay != 2 {
		t.Errorf("next time %d, %+v, %v", next.Subtitle, next.Subtitles, err)
	}

	// With its tags back the file is gone, and the track is on again.
	files.list = inside
	back, err := l.SubtitlesChanged(ctx, kid, p.ID, Changed{Same: true, Subtitle: index})
	if err != nil || back.Subtitle != 3 || len(back.Subtitles) != 2 {
		t.Errorf("back %+v, %v", back, err)
	}
	// Once deleted nothing comes in its place.
	files.list = append([]subs.Playing{clean}, inside...)
	if _, err := l.SubtitlesChanged(ctx, kid, p.ID, Changed{Subtitle: 3}); err != nil {
		t.Fatal(err)
	}
	files.list = inside
	if off, err := l.SubtitlesChanged(ctx, kid, p.ID, Changed{Subtitle: index}); err != nil || off.Subtitle != -1 {
		t.Errorf("deleted %+v, %v", off, err)
	}
}

// Jellyfin numbers a file itself once it has seen it.
func TestSubtitleJellyfinKnows(t *testing.T) {
	l, s := newLab(t, nil), &session{}
	found := []subs.Playing{{Key: "film.en.srt", Lang: "en", Tags: subs.TagsIn, Version: 5}, {Key: "film.nl.srt", Lang: "nl", Version: 6}}
	l.Files = &fakeFiles{list: found}
	src := jellyfin.Source{Path: "/media/film.mkv", Streams: []jellyfin.Stream{
		{Index: 2, Type: "Subtitle", External: true, Text: true, Path: "/media/film.en.srt"},
		{Index: 3, Type: "Subtitle", External: true, Text: true, Path: "/media/film.fr.srt"},       // deleted since
		{Index: 4, Type: "Subtitle", External: true, Text: true, Path: "/config/meta/film.de.srt"}, // Jellyfin's own
	}}
	list := l.withFiles(context.Background(), s, src, tracks(src, "Subtitle"))
	var got []int
	for _, x := range list {
		got = append(got, x.Index)
	}
	if len(got) != 3 || got[0] != ownIndex("film.nl.srt") || got[1] != 2 || got[2] != 4 || list[1].Tags != "in" {
		t.Fatalf("list = %+v", list)
	}
	if x, ok := byRequest(list, ownIndex("film.en.srt")); !ok || x.Index != 2 {
		t.Errorf("by its old number: %+v, %v", x, ok)
	}
}

func TestSubtitleAddedOnTV(t *testing.T) {
	t.Parallel()
	l, ctx := newLab(t, nil), context.Background()
	files := &fakeFiles{text: "1\n00:00:01,000 --> 00:00:02,500\nHello\n"}
	l.Files = files
	tv, id := l.newTV(t)
	if err := l.Cast(ctx, kid, id, Request{MediaID: l.film}); err != nil {
		t.Fatal(err)
	}
	until(t, "playing", func() bool { return l.cast().State == "playing" })
	files.list = []subs.Playing{{Key: "film.en.srt", Lang: "en", Version: 5}}
	if err := l.Control(ctx, id, "subtitles", Control{Key: "film.en.srt"}); err != nil {
		t.Fatal(err)
	}
	// Google's player gets the files along with the video.
	until(t, "the new subtitle", func() bool {
		c := l.cast()
		return c.State == "playing" && c.Playback.Subtitle == ownIndex("film.en.srt")
	})
	loads := func() int { return len(tv.Loads()) }
	n := loads()
	if err := l.Control(ctx, id, "subtitles", Control{}); err != nil || loads() != n || l.cast().State != "playing" {
		t.Errorf("without a change: %v, %d loads after %d, %s", err, loads(), n, l.cast().State)
	}
}

func TestDeletedFilesDontPlay(t *testing.T) {
	l, ctx := newLab(t, nil), context.Background()
	files := &fakeFiles{gone: []string{"/media/e2.mkv"}}
	l.Files = files
	i, err := l.Info(ctx, kid, l.shown)
	if err != nil || len(i.Items) != 2 || i.Items[1].Episode != 3 || i.Next.Episode != 3 {
		t.Fatalf("one deleted: %+v %v", i, err)
	}
	if _, err := l.Start(ctx, kid, Request{MediaID: l.shown, Season: 1, Episode: 2}); !errors.Is(err, ErrNoFile) {
		t.Errorf("a deleted episode plays: %v", err)
	}
	if list, err := l.Continue(ctx, kid); err != nil || len(list) != 1 || list[0].MediaID != l.film {
		t.Errorf("continue = %+v %v", list, err)
	}

	files.gone = []string{"/media/e1.mkv", "/media/e2.mkv", "/media/e3.mkv"}
	if i, err = l.Info(ctx, kid, l.shown); err != nil || len(i.Items) != 0 || i.Next != nil {
		t.Fatalf("all deleted: %+v %v", i, err)
	}
	if m, _ := l.Store.Media(ctx, l.shown); m.JellyfinID != "show" {
		t.Errorf("Jellyfin has the series still, seer thinks %q", m.JellyfinID)
	}
	// Once Jellyfin noticed, its id of the series leads nowhere.
	l.jf.forget()
	if i, err = l.Info(ctx, kid, l.shown); err != nil || len(i.Items) != 0 {
		t.Fatalf("forgotten: %+v %v", i, err)
	}
	if m, _ := l.Store.Media(ctx, l.shown); m.JellyfinID != "" {
		t.Errorf("seer keeps the old id %q", m.JellyfinID)
	}
}
