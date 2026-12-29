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

// What somebody picks counts for the rest of the season, on any screen, and also
// for an episode where they once chose another one.
func TestSubtitleForTheSeason(t *testing.T) {
	l, ctx := newLab(t, nil), context.Background()
	one, two, main := subs.Playing{Key: "film.1.en.srt", Lang: "eng", Rank: 4}, subs.Playing{Key: "film.2.en.srt", Lang: "eng", Rank: 4}, subs.Playing{Key: "film.en.srt", Lang: "eng", Rank: 5}
	files := &fakeFiles{list: []subs.Playing{one, two, main}}
	l.Files = files
	english, dutch := "eng", "dut"
	start := func(episode int, lang *string, want int) Playback {
		t.Helper()
		p, err := l.Start(ctx, kid, Request{MediaID: l.shown, Season: 1, Episode: episode, SubtitleLang: lang})
		if err != nil {
			t.Fatal(err)
		}
		if p.Subtitle != want {
			t.Errorf("episode %d starts with %d, want %d", episode, p.Subtitle, want)
		}
		return p
	}
	pick := func(p Playback, index int) {
		t.Helper()
		if _, err := l.Seen(ctx, kid, p.ID, Report{Subtitle: &index}); err != nil {
			t.Fatal(err)
		}
	}
	pick(start(3, &english, ownIndex(main.Key)), ownIndex(one.Key))
	second := start(2, &english, ownIndex(one.Key))
	pick(second, ownIndex(two.Key))
	start(3, &english, ownIndex(two.Key))
	start(3, &dutch, ownIndex(two.Key)) // a screen where they chose another language for something else
	start(3, nil, ownIndex(two.Key))    // or nothing at all

	// An episode without it has the usual one in that language.
	files.list = []subs.Playing{main}
	start(3, &english, ownIndex(main.Key))

	// One downloaded for an episode is of that episode alone.
	found := subs.Playing{Key: "film.SubVault.en.srt", Lang: "eng", Rank: 4}
	files.list = []subs.Playing{one, two, main, found}
	if got, err := l.SubtitlesChanged(ctx, kid, second.ID, Changed{Key: found.Key, Subtitle: ownIndex(two.Key)}); err != nil || got.Subtitle != ownIndex(found.Key) {
		t.Fatalf("downloaded %+v, %v", got, err)
	}
	start(2, &english, ownIndex(found.Key))
	third := start(3, &english, ownIndex(two.Key))

	pick(third, -1)
	start(2, &english, -1)
}

func TestSameSubtitleInAnotherEpisode(t *testing.T) {
	v := seasonPick{Track: Track{Lang: "eng", Name: "2 - English"}, Ending: ".2.en.srt"}
	s := &session{Video: "Show.S01E02"}
	list := []Track{{Index: 1, Key: "Show.S01E02.1.en.srt", Name: "2 - English", Lang: "eng"}, {Index: 2, Key: "Show.S01E02.2.en.srt", Name: "English", Lang: "eng"}}
	if got, ok := v.find(s, list); !ok || got.Index != 2 {
		t.Errorf("found %+v, %v", got, ok)
	}
	if got, ok := v.find(s, list[:1]); ok {
		t.Errorf("found %+v", got)
	}
}
