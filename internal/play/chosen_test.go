package play

import (
	"context"
	"testing"

	"github.com/HJSielcken/seer/internal/subs"
)

// Two subtitles in one language aren't the same: the next time, on any screen,
// the one somebody chose is on.
func TestRemembersTheSubtitle(t *testing.T) {
	l, ctx := newLab(t, nil), context.Background()
	l.Files = &fakeFiles{list: []subs.Playing{{Key: "film.en.srt", Lang: "eng"}}}
	tv, id := l.newTV(t)
	english, file, track, none := "eng", ownIndex("film.en.srt"), 3, -1
	cast := func(want int) {
		t.Helper()
		n := len(tv.Loads())
		if err := l.Cast(ctx, kid, id, Request{MediaID: l.shown, Season: 1, Episode: 2, SubtitleLang: &english}); err != nil {
			t.Fatal(err)
		}
		until(t, "playing", func() bool { return len(tv.Loads()) > n && l.cast().State == "playing" })
		if got := l.cast().Playback.Subtitle; got != want {
			t.Errorf("subtitle %d, want %d", got, want)
		}
	}
	cast(file) // the first of the language
	if err := l.Control(ctx, id, "tracks", Control{Subtitle: &track}); err != nil {
		t.Fatal(err)
	}
	cast(track)

	// The next episode has the same one too, whatever its number is.
	if err := l.Control(ctx, id, "next", Control{}); err != nil {
		t.Fatal(err)
	}
	until(t, "the next episode", func() bool { c := l.cast(); return c.State == "playing" && c.Playback.Episode == 3 })
	if got := l.cast().Playback.Subtitle; got != track {
		t.Errorf("the next episode has %d", got)
	}

	// What is chosen in a browser or the app counts on the TV.
	p, err := l.Start(ctx, kid, Request{MediaID: l.shown, Season: 1, Episode: 2, SubtitleLang: &english})
	if err != nil || p.Subtitle != track {
		t.Fatalf("here it is %d, %v", p.Subtitle, err)
	}
	if _, err := l.Seen(ctx, kid, p.ID, Report{Subtitle: &none}); err != nil {
		t.Fatal(err)
	}
	cast(none)

	// A file that is gone leaves the language.
	if _, err := l.Seen(ctx, kid, p.ID, Report{Subtitle: &file}); err != nil {
		t.Fatal(err)
	}
	l.Files = &fakeFiles{}
	cast(track)
}

// Without a choice the file seer writes itself is on, whatever the order. What
// was on by itself isn't taken along to the next episode, what was chosen is.
func TestUsualSubtitle(t *testing.T) {
	l, ctx := newLab(t, nil), context.Background()
	first, main := subs.Playing{Key: "film.1.en.srt", Name: "1", Lang: "eng", Rank: 4}, subs.Playing{Key: "film.en.srt", Name: "main", Lang: "eng", Rank: 5}
	files := &fakeFiles{list: []subs.Playing{first}}
	l.Files = files
	tv, id := l.newTV(t)
	english := "eng"
	cast := func(want string) {
		t.Helper()
		n := len(tv.Loads())
		if err := l.Cast(ctx, kid, id, Request{MediaID: l.shown, Season: 1, Episode: 2, SubtitleLang: &english}); err != nil {
			t.Fatal(err)
		}
		until(t, "playing", func() bool { return len(tv.Loads()) > n && l.cast().State == "playing" })
		if got := l.cast().Playback.Subtitle; got != ownIndex(want) {
			t.Errorf("subtitle %d, want %s", got, want)
		}
	}
	next := func(want string) {
		t.Helper()
		if err := l.Control(ctx, id, "next", Control{}); err != nil {
			t.Fatal(err)
		}
		until(t, "the next episode", func() bool { c := l.cast(); return c.State == "playing" && c.Playback.Episode == 3 })
		if got := l.cast().Playback.Subtitle; got != ownIndex(want) {
			t.Errorf("the next episode has %d, want %s", got, want)
		}
	}
	cast(first.Key) // the only one
	files.list = []subs.Playing{first, main}
	next(main.Key)
	cast(main.Key)

	index := ownIndex(first.Key)
	if err := l.Control(ctx, id, "tracks", Control{Subtitle: &index}); err != nil {
		t.Fatal(err)
	}
	cast(first.Key)
	next(first.Key)
}
