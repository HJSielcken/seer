package play

import (
	"context"
	"slices"
	"testing"

	"github.com/HJSielcken/seer/internal/subs"
)

const ownID = "ABCD1234"

func TestOwnPlayer(t *testing.T) {
	l, ctx := newLab(t, nil), context.Background()
	l.castApp = " abcd1234 "
	if got := l.ownApp(); got != "" {
		t.Errorf("without https: %q", got)
	}
	l.settings.Notify.SeerURL = "https://seer.example.com/"
	files := &fakeFiles{}
	l.Files = files
	tv, id := l.newTV(t)
	tv.Opens = []string{ownID}
	english := "eng"
	if err := l.Cast(ctx, kid, id, Request{MediaID: l.shown, Season: 1, Episode: 2, SubtitleLang: &english}); err != nil {
		t.Fatal(err)
	}
	until(t, "playing", func() bool { return l.cast().State == "playing" })
	media := tv.Loads()[0]["media"].(map[string]any)
	own, _ := media["customData"].(map[string]any)
	if own == nil || own["subtitle"] != 3.0 || own["next"] == nil || len(own["skips"].([]any)) != 2 || own["backdrop"] != "https://image.tmdb.org/t/p/w1280/wide.jpg" || own["public"] != "https://seer.example.com" || media["tracks"] != nil {
		t.Fatalf("got %v", media)
	}
	do := func(action string, v Control) {
		t.Helper()
		if err := l.Control(ctx, id, action, v); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
	last := func() map[string]any { s := tv.Said(); return s[len(s)-1] }

	// Everything about the subtitles goes without loading the video again.
	three, none, much := 3, -1, 20.0
	do("delay", Control{Subtitle: &three, Delay: &much})
	until(t, "a delay", func() bool {
		return len(tv.Said()) == 1 && slices.ContainsFunc(last()["subtitles"].([]any), func(x any) bool { m := x.(map[string]any); return m["index"] == 3.0 && m["delay"] == 20.0 })
	})
	do("style", Control{Style: &Style{Size: 200, Position: 80}})
	until(t, "a style", func() bool { return len(tv.Said()) == 2 && last()["style"].(map[string]any)["position"] == 80.0 })
	do("tracks", Control{Subtitle: &none})
	until(t, "no subtitle", func() bool { return len(tv.Said()) == 3 && last()["subtitle"] == -1.0 })
	files.list = []subs.Playing{{Key: "film.nl.srt", Lang: "nl", Version: 5}}
	do("subtitles", Control{Key: "film.nl.srt"})
	until(t, "a new subtitle", func() bool {
		return len(tv.Said()) == 4 && last()["subtitle"] == float64(ownIndex("film.nl.srt")) && len(last()["subtitles"].([]any)) == 3
	})
	if n := len(tv.Loads()); n != 1 {
		t.Errorf("%d loads", n)
	}

	// The remote of the TV does the same, but only for what is on.
	tv.Say(map[string]any{"type": "DO", "content": "http://old", "action": "tracks", "subtitle": 4})
	tv.Say(map[string]any{"type": "DO", "content": tv.Content(), "action": "volume", "volume": 1})
	tv.Say(map[string]any{"type": "DO", "content": tv.Content(), "action": "style", "style": map[string]any{"size": 120, "position": 10}})
	until(t, "a style from the TV", func() bool { return len(tv.Said()) == 5 && last()["style"].(map[string]any)["size"] == 120.0 })
	tv.Say(map[string]any{"type": "DO", "content": tv.Content(), "action": "tracks", "subtitle": -1})
	until(t, "no subtitle from the TV", func() bool { return len(tv.Said()) == 6 && last()["subtitle"] == -1.0 })

	// In the credits it counts down, until somebody wants to see them.
	if l.cast().Counting {
		t.Error("counts before the credits")
	}
	credits := 46.0
	do("seek", Control{Position: &credits})
	until(t, "counting", func() bool { return l.cast().Counting })
	do("stay", Control{})
	until(t, "staying", func() bool { return last()["type"] == "STAY" && !l.cast().Counting })

	// What another video said last doesn't count.
	tv.Say(map[string]any{"type": "NEXT", "content": "http://old"})
	tv.Say(map[string]any{"type": "NEXT", "content": tv.Content()})
	until(t, "next episode", func() bool { c := l.cast(); return c.State == "playing" && c.Playback.Episode == 3 })
	if n := len(tv.Loads()); n != 2 || !l.jf.has("POST played kid e2") {
		t.Errorf("%d loads, %v", n, l.jf.calls)
	}

	// Another quality loads it again, and Back on the remote ends it.
	tv.Say(map[string]any{"type": "DO", "content": tv.Content(), "action": "tracks", "quality": "720p"})
	until(t, "another quality", func() bool {
		c := l.cast()
		return len(tv.Loads()) == 3 && c.State == "playing" && c.Playback.Quality == "720p"
	})
	tv.Say(map[string]any{"type": "DO", "content": tv.Content(), "action": "stop"})
	until(t, "the end", func() bool { return !tv.Running() })
}

// A TV that can't open it, such as with an app that isn't published, gets Google's.
func TestGooglePlayerInstead(t *testing.T) {
	t.Parallel()
	l, ctx := newLab(t, nil), context.Background()
	l.castApp, l.settings.Notify.SeerURL = ownID, "https://seer.example.com"
	tv, id := l.newTV(t)
	if err := l.Cast(ctx, kid, id, Request{MediaID: l.film}); err != nil {
		t.Fatal(err)
	}
	until(t, "playing", func() bool { return l.cast().State == "playing" })
	if m := tv.Loads()[0]["media"].(map[string]any); m["customData"] != nil || m["tracks"] == nil {
		t.Errorf("got %v", m)
	}
	if err := l.Control(ctx, id, "stay", Control{}); err == nil {
		t.Error("Google's player can't stay")
	}
}
