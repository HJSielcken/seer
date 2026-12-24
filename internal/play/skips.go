package play

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/HJSielcken/seer/internal/jellyfin"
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

// skips asks Jellyfin for the intro and the credits. A video plays without them too.
func (p *Player) skips(ctx context.Context, s *session) []Skip {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	found, err := p.Jellyfin().Segments(ctx, s.Item)
	if err != nil {
		p.Log.Warn("Jellyfin did not tell where the intro and the credits are", "title", s.Title, "err", err)
	}
	out := skipsOf(found, s.Duration)
	if s.Next != nil {
		out = withEnd(out, s.Duration)
	}
	return out
}

// withEnd takes the last seconds for the credits when there are none at the end.
func withEnd(skips []Skip, duration float64) []Skip {
	if duration < 4*lastBit || slices.ContainsFunc(skips, func(x Skip) bool { return x.Last }) {
		return skips
	}
	return append(skips, Skip{Type: "credits", Start: duration - lastBit, End: duration, Last: true})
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
