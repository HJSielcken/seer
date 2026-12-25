package play

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/subs"
)

// Skip is a part of the video most people don't watch again.
type Skip struct {
	Type  string  `json:"type"` // "intro", "recap" or "credits"
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	// Last are credits with nothing after them, so the next episode can start.
	Last bool `json:"last,omitempty"`
}

var skipTypes = map[string]string{"Intro": "intro", "Recap": "recap", "Outro": "credits"}

// lastBit is how many seconds before the end the next episode is offered when
// Jellyfin doesn't know the credits. The countdown takes ten of them, so next to
// nothing is lost.
const lastBit = 15

// afterCredits is how many seconds after the credits are still nothing to watch.
const afterCredits = 20

// skips asks Jellyfin for the intro and the credits of items[i]. A video plays
// without them too.
func (p *Player) skips(ctx context.Context, s *session, items []jellyfin.Item, i int) []Skip {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	found, err := p.Jellyfin().Segments(ctx, s.Item)
	if err != nil {
		p.Log.Warn("Jellyfin did not tell where the intro and the credits are", "title", s.Title, "err", err)
	}
	out := skipsOf(found, s.Duration)
	if s.Next == nil {
		return out
	}
	marked, usual := lastStart(out), 0.0
	if marked > 0 {
		usual = usualLength(p.lengths(ctx, items, i, out))
	}
	spoken := p.lastWords(ctx, s)
	out = afterWords(withEnd(asUsual(out, usual), s.Duration), spoken)
	// Whoever finds the next episode too early or too late can see why here.
	p.Log.Info("next episode", "title", s.Title, "episode", s.Line, "length", s.Duration, "marked", marked, "usual", usual, "spoken", spoken, "offered", lastStart(out))
	return out
}

// withEnd takes the last seconds for the credits when there are none at the end.
func withEnd(skips []Skip, duration float64) []Skip {
	if duration < 4*lastBit || slices.ContainsFunc(skips, func(x Skip) bool { return x.Last }) {
		return skips
	}
	return append(skips, Skip{Type: "credits", Start: duration - lastBit, End: duration, Last: true})
}

// breath is how many seconds after the last words the credits can begin.
const breath = 2

// sameLength is how many seconds the credits of the episodes of a season differ
// without one of them being wrong.
const sameLength = 5

// neighbours is how many other episodes tell how long the credits are.
const neighbours = 8

// usualLength is how long the credits of a season are, or 0 when too few
// episodes tell.
func usualLength(lengths []float64) float64 {
	if len(lengths) < 3 {
		return 0
	}
	l := slices.Sorted(slices.Values(lengths))
	return l[(len(l)-1)/2]
}

// asUsual starts the last credits later when they are longer than usual.
// Jellyfin's plugin joins what it finds close together, so a dark shot before
// the credits can make them begin too early.
func asUsual(skips []Skip, usual float64) []Skip {
	out := slices.Clone(skips)
	for i, x := range out {
		if x.Last && usual > 0 && x.End-x.Start > usual+sameLength {
			out[i].Start = x.End - usual
		}
	}
	return out
}

// lengths are how long the last credits are of the episodes nearest to items[i]
// in its season, and of itself.
func (p *Player) lengths(ctx context.Context, items []jellyfin.Item, i int, own []Skip) []float64 {
	var near []int
	for n, it := range items {
		if n != i && it.ParentIndexNumber == items[i].ParentIndexNumber && it.RunTimeTicks > 0 {
			near = append(near, n)
		}
	}
	slices.SortStableFunc(near, func(a, b int) int { return cmp.Compare(max(a-i, i-a), max(b-i, i-b)) })
	near = near[:min(len(near), neighbours)]
	all := make([][]Skip, len(near)+1)
	all[len(near)] = own
	var wg sync.WaitGroup
	for k, n := range near {
		wg.Go(func() {
			if found, err := p.Jellyfin().Segments(ctx, items[n].ID); err == nil {
				all[k] = skipsOf(found, float64(items[n].RunTimeTicks)/jellyfin.Ticks)
			}
		})
	}
	wg.Wait()
	var out []float64
	for _, skips := range all {
		if j := slices.IndexFunc(skips, func(x Skip) bool { return x.Last }); j >= 0 {
			out = append(out, skips[j].End-skips[j].Start)
		}
	}
	return out
}

// afterWords has the last credits wait until nobody speaks any more. When there
// is talk until the end, the next episode is offered after it.
func afterWords(skips []Skip, spoken float64) []Skip {
	var out []Skip
	for _, x := range skips {
		if x.Last && spoken > x.Start {
			if x.Start = spoken + breath; x.End-x.Start < 3 {
				continue
			}
		}
		out = append(out, x)
	}
	return out
}

// lastStart is where the next episode is offered, or 0 when that is at the end.
func lastStart(skips []Skip) float64 {
	if i := slices.IndexFunc(skips, func(x Skip) bool { return x.Last }); i >= 0 {
		return skips[i].Start
	}
	return 0
}

// notSpoken are the lines of who made a subtitle, which often stand at the end.
var notSpoken = regexp.MustCompile(`(?i)https?:|www\.|\.(com|org|net|nl|tv)\b|subtitle|\bsubs?\b|\bsync|\bcorrected by|ondertitel|vertaling|\brip(ped)? by`)

// lastWords is when somebody speaks for the last time, according to a subtitle
// next to the video: the one that is on, or else the first. It is 0 when there
// is none. A track inside the video would take reading all of it.
func (p *Player) lastWords(ctx context.Context, s *session) float64 {
	if p.Files == nil || s.File == 0 {
		return 0
	}
	use := func(t Track) bool { return t.isFile() && !t.Image && !t.Forced }
	t, ok := byIndex(s.Subtitles, s.Subtitle)
	if !ok || !use(t) {
		i := slices.IndexFunc(s.Subtitles, use)
		if i < 0 {
			return 0
		}
		t = s.Subtitles[i]
	}
	list, err := p.Files.PlayingText(ctx, s.File, t.Key)
	if err != nil {
		p.Log.Warn("read the last words of a subtitle", "title", s.Title, "err", err)
		return 0
	}
	cues := readCues(list)
	for i := len(cues) - 1; i >= 0; i-- {
		words, _ := subs.StripHI(cues[i].text) // no music, and no sounds
		if to := cues[i].to.Seconds() + t.Delay; strings.TrimSpace(words) != "" && !notSpoken.MatchString(words) && to < s.Duration {
			return max(to, 0)
		}
	}
	return 0
}

func skipsOf(found []jellyfin.Segment, duration float64) []Skip {
	var out []Skip
	for _, f := range found {
		x := Skip{Type: skipTypes[f.Type], Start: max(float64(f.Start)/jellyfin.Ticks, 0), End: float64(f.End) / jellyfin.Ticks}
		if duration > 0 {
			x.End = min(x.End, duration)
		}
		if x.Type == "" || x.End-x.Start < 3 {
			continue
		}
		if x.Type == "credits" && duration > 0 {
			end := x.End
			for _, a := range found { // what comes next time belongs to the end
				if from, to := float64(a.Start)/jellyfin.Ticks, float64(a.End)/jellyfin.Ticks; a.Type == "Preview" && from >= x.Start && from <= x.End+5 {
					end = max(end, to)
				}
			}
			x.Last = duration-end <= afterCredits
		}
		out = append(out, x)
	}
	slices.SortStableFunc(out, func(a, b Skip) int { return cmp.Compare(a.Start, b.Start) })
	return out
}

// seenAt tells whether somebody at this position has seen it: with only the
// credits left it is done. Without credits that is the same part as Jellyfin's own.
func (s *session) seenAt(position float64) bool {
	return position/max(s.Duration, 1) >= .9 || slices.ContainsFunc(s.Skips, func(x Skip) bool { return x.Last && position >= x.Start })
}
