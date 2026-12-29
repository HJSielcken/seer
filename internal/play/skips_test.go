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
	if _, err := l.Seen(ctx, kid, p.ID, Report{Position: 40, Paused: true}); err != nil || l.jf.has("POST played") {
		t.Fatal("watched before the credits", err)
	}
	if _, err := l.Seen(ctx, kid, p.ID, Report{Position: 46}); err != nil || !l.jf.has("POST played kid e2") {
		t.Fatal("not watched at the credits", err, l.jf.calls)
	}
}

// Credits that are longer than those of the rest of the season begin too early.
// These are of the first season of The Wire, where the fourth was 26 seconds off.
func TestCreditsAsLongAsUsual(t *testing.T) {
	usual := usualLength([]float64{70.41, 70.909, 97.645, 71.917, 78.495})
	if usual != 71.917 {
		t.Fatal("usual", usual)
	}
	for name, c := range map[string]struct{ from, to, usual, want float64 }{
		"too early":     {3471.217, 3568.862, usual, 3568.862 - usual},
		"as usual":      {3231.478, 3302.387, usual, 3231.478},
		"nothing usual": {3471.217, 3568.862, 0, 3471.217},
		"shorter":       {3540, 3568, usual, 3540},
	} {
		if got := asUsual([]Skip{{"credits", c.from, c.to, true}}, c.usual); got[0].Start != c.want {
			t.Errorf("%s: %v, not %v", name, got[0].Start, c.want)
		}
	}
	if got := asUsual([]Skip{{"credits", 1500, 1700, false}}, usual); got[0].Start != 1500 {
		t.Errorf("credits before a scene moved to %v", got[0].Start)
	}
	if got := usualLength([]float64{70, 98}); got != 0 {
		t.Errorf("two episodes tell %v", got)
	}
}

// The other episodes of the season are asked, and not those of another one.
func TestLengthsOfTheSeason(t *testing.T) {
	l := newLab(t, nil)
	item := func(id string, season int) jellyfin.Item {
		return jellyfin.Item{ID: id, ParentIndexNumber: season, RunTimeTicks: 60 * jellyfin.Ticks}
	}
	own := []Skip{{"credits", 30, 60, true}}
	if got := l.lengths(context.Background(), []jellyfin.Item{item("e1", 1), item("e2", 1), item("e3", 1)}, 0, own); !reflect.DeepEqual(got, []float64{14, 30}) {
		t.Errorf("lengths %v", got)
	}
	if got := l.lengths(context.Background(), []jellyfin.Item{item("e1", 1), item("e2", 2)}, 0, own); !reflect.DeepEqual(got, []float64{30}) {
		t.Errorf("lengths with another season %v", got)
	}
}

// The credits wait for the last words, as Jellyfin can put them too early.
func TestCreditsAfterTheLastWords(t *testing.T) {
	early, scene := Skip{"credits", 1700, 1795, true}, Skip{"credits", 1600, 1700, false}
	for name, c := range map[string]struct {
		skips  []Skip
		spoken float64
		want   []Skip
	}{
		"no subtitle":        {[]Skip{early}, 0, []Skip{early}},
		"silent since":       {[]Skip{early}, 1650, []Skip{early}},
		"still talking":      {[]Skip{early}, 1730, []Skip{{"credits", 1732, 1795, true}}},
		"talk until the end": {[]Skip{early}, 1794, nil},
		"a scene after":      {[]Skip{scene}, 1650, []Skip{scene}},
	} {
		if got := afterWords(c.skips, c.spoken); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, not %+v", name, got, c.want)
		}
	}
}

func TestLastWords(t *testing.T) {
	l := newLab(t, nil)
	files := &fakeFiles{text: `1
00:00:40,000 --> 00:00:48,000
Goodbye.

2
00:00:49,000 --> 00:00:50,000
♪ music ♪

3
00:00:51,000 --> 00:00:52,000
[door closes]

4
00:00:53,000 --> 00:00:54,000
Subtitles by www.example.com
`}
	l.Files = files
	s := &session{}
	s.File, s.Duration = 7, 60
	s.Subtitles = []Track{{Index: 3, Key: "track:3"}, {Index: 4, Key: "film.en.srt", Delay: 1.5}}
	if got := l.lastWords(context.Background(), s); got != 49.5 {
		t.Errorf("last words at %v", got)
	}
	s.Subtitles = s.Subtitles[:1]
	if got := l.lastWords(context.Background(), s); got != 0 {
		t.Errorf("read a track inside the video: %v", got)
	}
}
