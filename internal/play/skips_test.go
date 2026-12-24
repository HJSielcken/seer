package play

import (
	"context"
	"reflect"
	"testing"

	"github.com/HJSielcken/seer/internal/jellyfin"
)

func segment(kind string, from, to float64) jellyfin.Segment {
	return jellyfin.Segment{Type: kind, Start: int64(from * jellyfin.Ticks), End: int64(to * jellyfin.Ticks)}
}

func TestSkips(t *testing.T) {
	for name, c := range map[string]struct {
		found []jellyfin.Segment
		want  []Skip
	}{
		"none":                {nil, nil},
		"in order":            {[]jellyfin.Segment{segment("Outro", 1700, 1795), segment("Intro", 60, 150), segment("Recap", 0, 60)}, []Skip{{"recap", 0, 60, false}, {"intro", 60, 150, false}, {"credits", 1700, 1795, true}}},
		"a scene after":       {[]jellyfin.Segment{segment("Outro", 1600, 1700)}, []Skip{{"credits", 1600, 1700, false}}},
		"a preview after":     {[]jellyfin.Segment{segment("Outro", 1600, 1700), segment("Preview", 1701, 1790)}, []Skip{{"credits", 1600, 1700, true}}},
		"past the end":        {[]jellyfin.Segment{segment("Outro", 1700, 1900)}, []Skip{{"credits", 1700, 1800, true}}},
		"too short, or other": {[]jellyfin.Segment{segment("Intro", 5, 6), segment("Commercial", 100, 200)}, nil},
	} {
		if got := skipsOf(c.found, 1800); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, not %+v", name, got, c.want)
		}
	}
}

// Without credits from Jellyfin the next episode is offered in the last seconds.
func TestNextWithoutCredits(t *testing.T) {
	intro, scene, last := Skip{"intro", 60, 150, false}, Skip{"credits", 1600, 1700, false}, Skip{"credits", 1700, 1795, true}
	end := Skip{"credits", 1785, 1800, true}
	for name, c := range map[string]struct{ skips, want []Skip }{
		"nothing known": {nil, []Skip{end}},
		"only an intro": {[]Skip{intro}, []Skip{intro, end}},
		"a scene after": {[]Skip{scene}, []Skip{scene, end}},
		"credits":       {[]Skip{intro, last}, []Skip{intro, last}},
	} {
		if got := withEnd(c.skips, 1800); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, not %+v", name, got, c.want)
		}
	}
	if got := withEnd(nil, 0); got != nil {
		t.Errorf("without a length: %+v", got)
	}
}

// At the credits an episode is watched, also when they start early.
func TestCreditsAreTheEnd(t *testing.T) {
	ctx := context.Background()
	l := newLab(t, nil)
	p, err := l.Start(ctx, kid, Request{MediaID: l.shown, Season: 1, Episode: 2})
	if err != nil || len(p.Skips) != 2 || p.Skips[0].Type != "intro" || !p.Skips[1].Last {
		t.Fatal(p.Skips, err)
	}
	if err := l.Seen(ctx, kid, p.ID, Report{Position: 40, Paused: true}); err != nil || l.jf.has("POST played") {
		t.Fatal("watched before the credits", err)
	}
	if err := l.Seen(ctx, kid, p.ID, Report{Position: 46}); err != nil || !l.jf.has("POST played kid e2") {
		t.Fatal("not watched at the credits", err, l.jf.calls)
	}
}
