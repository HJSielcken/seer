package core

import (
	"context"
	"slices"

	"github.com/HJSielcken/seer/internal/store"
)

// tvQuality knows the resolutions that the episodes of a series are wanted in.
// An episode follows its season, a season the series and a series Settings,
// unless it has a quality of its own.
type tvQuality struct {
	series   []string // never empty, unless Settings has none
	seasons  map[int][]string
	episodes map[EpisodeKey][]string // only those with their own
}

func (s *Service) tvQuality(m store.Media, eps []store.Episode) tvQuality {
	q := tvQuality{series: m.Resolutions, episodes: map[EpisodeKey][]string{}}
	if len(q.series) == 0 {
		q.series = s.DefaultResolutions("tv")
	}
	q.seasons, _ = s.Store.SeasonResolutions(context.Background(), m.ID)
	for _, e := range eps {
		if len(e.Resolutions) > 0 {
			q.episodes[EpisodeKey{e.Season, e.Episode}] = e.Resolutions
		}
	}
	return q
}

// of is the quality of an episode, or with episode 0 of its season, best first.
func (q tvQuality) of(season, episode int) []string {
	if own := q.episodes[EpisodeKey{season, episode}]; episode > 0 && len(own) > 0 {
		return own
	}
	if own := q.seasons[season]; len(own) > 0 {
		return own
	}
	return q.series
}

// same reports whether these episodes of a season all want the same.
func (q tvQuality) same(season int, episodes []int) bool {
	return !slices.ContainsFunc(episodes, func(e int) bool { return !slices.Equal(q.of(season, e), q.of(season, episodes[0])) })
}

// common are the resolutions that are good for every one of these episodes, in
// the order of the season unless they all have the same one.
func (q tvQuality) common(season int, episodes []int) []string {
	if len(episodes) == 0 {
		return q.of(season, 0)
	}
	if q.same(season, episodes) {
		return q.of(season, episodes[0])
	}
	out := slices.Clone(q.of(season, 0))
	for _, e := range episodes { // the season itself may not have what they share
		for _, r := range q.of(season, e) {
			if !slices.Contains(out, r) {
				out = append(out, r)
			}
		}
	}
	return slices.DeleteFunc(out, func(r string) bool {
		return slices.ContainsFunc(episodes, func(e int) bool { return !slices.Contains(q.of(season, e), r) })
	})
}
