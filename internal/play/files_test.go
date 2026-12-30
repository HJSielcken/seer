package play

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/subs"
)

// fakeFiles is what seer knows of the one file there is.
type fakeFiles struct {
	list []subs.Playing
	text string
	gone []string // paths that were deleted
	// inside is the text of the tracks that seer can read by itself.
	inside map[string]string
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
func (f *fakeFiles) PlayingText(_ context.Context, _ int64, key string) ([]subs.Cue, error) {
	if strings.HasPrefix(key, "track:") {
		text, ok := f.inside[key]
		if !ok {
			return nil, errors.New("too slow")
		}
		return subs.ParseSRT([]byte(text)), nil
	}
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

// Somebody edits the text of a subtitle, such as Claude, while others watch.
func TestSubtitleEditedWhilePlaying(t *testing.T) {
	l, ctx := newLab(t, nil), context.Background()
	inside := []subs.Playing{{Key: "track:3", Lang: "en", Embedded: true}, {Key: "track:4", Lang: "nl", Embedded: true}}
	files := &fakeFiles{list: inside}
	l.Files = files
	p, err := l.Start(ctx, kid, Request{MediaID: l.film})
	if err != nil {
		t.Fatal(err)
	}
	asks := func(want bool) {
		t.Helper()
		if edited, err := l.Seen(ctx, kid, p.ID, Report{Position: 5}); err != nil || edited.Subtitles != want {
			t.Fatalf("edited = %v, %v", edited, err)
		}
	}
	asks(false)
	l.SubtitleEdited(8, "track:3", "other.en.srt")
	asks(false)

	// A track becomes a file, which is edited again before the browser asks.
	files.list = append([]subs.Playing{{Key: "film.en.srt", Lang: "en", Version: 5}}, inside...)
	files.text = "1\n00:00:01,000 --> 00:00:02,500\nMcNulty\n"
	l.SubtitleEdited(7, "track:3", "film.en.srt")
	l.SubtitleEdited(7, "film.en.srt", "film.en.srt")
	asks(true)
	asks(true) // the answer may have been lost
	now, err := l.SubtitlesChanged(ctx, kid, p.ID, Changed{Subtitle: 3})
	if err != nil || now.Subtitle != ownIndex("film.en.srt") {
		t.Fatalf("now %+v, %v", now, err)
	}
	asks(false)

	// Another one than the one that is on.
	l.SubtitleEdited(7, "film.en.srt", "film.en.srt")
	if other, err := l.SubtitlesChanged(ctx, kid, p.ID, Changed{Subtitle: 4}); err != nil || other.Subtitle != 4 {
		t.Errorf("other %+v, %v", other, err)
	}

	// The original comes back.
	files.list = inside
	l.SubtitleEdited(7, "film.en.srt", "")
	if back, err := l.SubtitlesChanged(ctx, kid, p.ID, Changed{Subtitle: now.Subtitle}); err != nil || back.Subtitle != 3 {
		t.Errorf("back %+v, %v", back, err)
	}
}

func TestSubtitleEditedOnTV(t *testing.T) {
	was := settle
	settle = 10 * time.Millisecond
	defer func() { settle = was }()
	for _, own := range []bool{true, false} {
		l, ctx := newLab(t, nil), context.Background()
		files := &fakeFiles{text: "1\n00:00:01,000 --> 00:00:02,500\nmcnulty\n", list: []subs.Playing{{Key: "film.en.srt", Lang: "en", Version: 5}, {Key: "film.nl.srt", Lang: "nl", Version: 5}}}
		l.Files = files
		tv, id := l.newTV(t)
		if own {
			l.castApp, l.settings.Notify.SeerURL = ownID, "https://seer.example.com"
			tv.Opens = []string{ownID}
		}
		on, other := ownIndex("film.en.srt"), ownIndex("film.nl.srt")
		if err := l.Cast(ctx, kid, id, Request{MediaID: l.film, Subtitle: &on}); err != nil {
			t.Fatal(err)
		}
		until(t, "playing", func() bool { return l.cast().State == "playing" })
		address := func(index int) string {
			l.mu.Lock()
			c := l.casts[id]
			l.mu.Unlock()
			t, _ := byIndex(c.current().subtitles(), index)
			return t.URL
		}
		before := address(on)
		files.list[0].Version = 6
		l.SubtitleEdited(7, "film.en.srt", "film.en.srt")
		until(t, "the new text", func() bool {
			c := l.cast()
			return c.State == "playing" && address(on) != before && c.Playback.Subtitle == on
		})
		loads := map[bool]int{true: 1, false: 2}[own]
		if own {
			until(t, "the TV to hear it", func() bool { return len(tv.Said()) == 1 })
		}
		if n := len(tv.Loads()); n != loads {
			t.Errorf("own %v: %d loads", own, n)
		}

		// One that is not on doesn't stop the video, until somebody picks it.
		before = address(other)
		files.list[1].Version = 7
		l.SubtitleEdited(7, "film.nl.srt", "film.nl.srt")
		if own {
			until(t, "the other", func() bool { return address(other) != before })
		} else {
			time.Sleep(100 * time.Millisecond)
		}
		if n := len(tv.Loads()); n != loads {
			t.Errorf("own %v: %d loads for one that is not on", own, n)
		}
		if err := l.Control(ctx, id, "tracks", Control{Subtitle: &other}); err != nil {
			t.Fatal(err)
		}
		until(t, "the other one on", func() bool {
			c := l.cast()
			return c.State == "playing" && c.Playback.Subtitle == other && address(other) != before
		})
	}
}

// A subtitle in the video comes from Jellyfin only when seer can't read it quickly.
func TestSubtitleInsideTheVideo(t *testing.T) {
	l, ctx := newLab(t, nil), context.Background()
	files := &fakeFiles{list: []subs.Playing{{Key: "track:3", Lang: "en", Embedded: true}, {Key: "track:4", Lang: "nl", Embedded: true}}}
	l.Files = files
	text := func() string {
		t.Helper()
		p, err := l.Start(ctx, kid, Request{MediaID: l.film})
		if err != nil {
			t.Fatal(err)
		}
		return l.get(kid, p.ID, "subtitles/3.vtt", "").Body.String()
	}
	slow := text()
	if !strings.Contains(slow, "-->") {
		t.Errorf("from Jellyfin: %q", slow)
	}
	files.inside = map[string]string{"track:3": "1\n00:00:01,000 --> 00:00:02,500\nBy seer\n"}
	if got := text(); got != "WEBVTT\n\n00:00:01.000 --> 00:00:02.500\nBy seer\n" {
		t.Errorf("from seer: %q", got)
	}
	files.inside["track:3"] = ""
	if got := text(); strings.Contains(got, "-->") {
		t.Errorf("an empty one: %q", got)
	}
}
