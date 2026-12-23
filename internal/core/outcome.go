package core

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

// MissingSearch tells where the search for a title stands, for its page.
type MissingSearch struct {
	Busy  bool       `json:"busy"`  // it is searched now, or next in line
	Space bool       `json:"space"` // it waits for disk space
	Next  *time.Time `json:"next"`  // when everything missing is searched again
	// Outcomes are what the last search came to: one for a movie, and for a
	// series one for each season with episodes that weren't found.
	Outcomes []Outcome `json:"outcomes"`
}

// Outcome is a search that ended without a download.
type Outcome struct {
	Season   int        `json:"season"`
	Episodes []int      `json:"episodes"` // those not found
	Found    int        `json:"found"`    // releases of the title itself
	Reasons  []WhyCount `json:"reasons"`  // why those weren't taken, most first
	Failed   []string   `json:"failed"`   // indexers that gave an error
}

// WhyCount is how many releases were turned down for a reason. Each release
// counts once, for what is most wrong with it.
type WhyCount struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

const (
	reasonWholeSeason = "whole season"          // and only some episodes are missing
	reasonHaveSome    = "has episodes you have" // next to those that are missing
)

// Releases with one of these are of something else, and don't count as found.
var otherTitle = []string{"different IMDb id", "title does not match", "wrong year", "wrong season", "wrong episode",
	"no season or episode in name", "looks like an episode"}

// What says most about a release comes first. Reasons that aren't here, such
// as a language, come after the first.
var reasonOrder = []string{"cam/telesync", "", "blocklisted", "blocklisted by name", "moved to another title before",
	"movie collection", "contains other seasons", "not enough seeders", "resolution", "unknown resolution", "too small", "too big",
	"no year in name", "no info hash"}

func reasonPlace(why string) int {
	if strings.HasPrefix(why, "resolution ") {
		why = "resolution"
	}
	if i := slices.Index(reasonOrder, why); i >= 0 {
		return i
	}
	return slices.Index(reasonOrder, "")
}

// outcomeOf sums up why none of these releases was taken.
func outcomeOf(scored []release.Scored, errs []error) Outcome {
	out := Outcome{Episodes: []int{}, Reasons: []WhyCount{}, Failed: []string{}}
	for _, sc := range scored {
		if len(sc.Rejected) == 0 || slices.ContainsFunc(sc.Rejected, func(why string) bool { return slices.Contains(otherTitle, why) }) {
			continue
		}
		out.Found++
		var worst string
		for i, why := range sc.Rejected {
			why, _, _ = strings.Cut(why, " (") // too big (12.3 GB per hour)
			if i == 0 || reasonPlace(why) < reasonPlace(worst) {
				worst = why
			}
		}
		i := slices.IndexFunc(out.Reasons, func(w WhyCount) bool { return w.Reason == worst })
		if i < 0 {
			i = len(out.Reasons)
			out.Reasons = append(out.Reasons, WhyCount{Reason: worst})
		}
		out.Reasons[i].Count++
	}
	slices.SortStableFunc(out.Reasons, func(a, b WhyCount) int { return cmp.Compare(b.Count, a.Count) })
	for _, err := range errs {
		// SearchReleases puts the name of the indexer in front.
		if name, _, ok := strings.Cut(err.Error(), ": "); ok && !slices.Contains(out.Failed, name) {
			out.Failed = append(out.Failed, name)
		}
	}
	return out
}

// seasonOutcome is outcomeOf for the episodes of a season that weren't found.
// A release is judged for the episode it has, and a pack for the season.
func (s *Service) seasonOutcome(ctx context.Context, m store.Media, season int, episodes []int, rs []release.Release, errs []error) Outcome {
	var judged []release.Scored
	for _, sc := range s.evaluate(ctx, dedupe(rs), m.ID, s.target(m, season, 0)) {
		if has := sc.Info.Episodes; len(has) > 0 {
			i := slices.IndexFunc(has, func(e int) bool { return slices.Contains(episodes, e) })
			if i < 0 {
				continue // of an episode that isn't missing
			}
			sc = s.evaluate(ctx, []release.Release{sc.Release}, m.ID, s.target(m, season, has[i]))[0]
		}
		if sc.Accepted() {
			why := reasonWholeSeason
			if sc.InfoHash == "" {
				why = "no info hash"
			} else if len(sc.Info.Episodes) > 0 {
				why = reasonHaveSome
			}
			sc.Rejected = []string{why}
		}
		judged = append(judged, sc)
	}
	out := outcomeOf(judged, errs)
	out.Season, out.Episodes = season, episodes
	return out
}

// outcomeBook remembers which titles are being searched, and what the last
// search of each came to. After a restart everything is searched again within
// minutes, so it isn't stored.
type outcomeBook struct {
	mu   sync.Mutex
	busy map[int64]int
	m    map[int64][]Outcome
	next time.Time
}

func (b *outcomeBook) begin(mediaID int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.busy == nil {
		b.busy = map[int64]int{}
	}
	b.busy[mediaID]++
}

func (b *outcomeBook) end(mediaID int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.busy[mediaID]--; b.busy[mediaID] <= 0 {
		delete(b.busy, mediaID)
	}
}

// add notes an outcome in place of an earlier one for the same season.
func (b *outcomeBook) add(mediaID int64, o Outcome) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.m == nil {
		b.m = map[int64][]Outcome{}
	}
	kept := slices.DeleteFunc(slices.Clone(b.m[mediaID]), func(x Outcome) bool { return x.Season == o.Season })
	b.m[mediaID] = append(kept, o)
}

// forget drops the outcome of a season, or of a movie with season 0.
func (b *outcomeBook) forget(mediaID int64, season int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	kept := slices.DeleteFunc(slices.Clone(b.m[mediaID]), func(x Outcome) bool { return x.Season == season })
	if len(kept) == 0 {
		delete(b.m, mediaID)
		return
	}
	b.m[mediaID] = kept
}

// keep drops the outcomes of seasons that aren't looked for any more.
func (b *outcomeBook) keep(mediaID int64, seasons []int) {
	b.mu.Lock()
	outcomes := slices.Clone(b.m[mediaID])
	b.mu.Unlock()
	for _, o := range outcomes {
		if !slices.Contains(seasons, o.Season) {
			b.forget(mediaID, o.Season)
		}
	}
}

func (b *outcomeBook) setNext(t time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.next = t
}

// MissingSearch tells where the search for a title stands.
func (s *Service) MissingSearch(mediaID int64) MissingSearch {
	out := MissingSearch{Space: s.space.waits(mediaID)}
	b := &s.outcomes
	b.mu.Lock()
	defer b.mu.Unlock()
	out.Busy = b.busy[mediaID] > 0
	out.Outcomes = append([]Outcome{}, b.m[mediaID]...)
	if b.next.After(s.Now()) {
		next := b.next.UTC()
		out.Next = &next
	}
	return out
}

// wantedStatus is the status of a title that is out, missing and looked for.
func (s *Service) wantedStatus(mediaID int64) string {
	st := s.MissingSearch(mediaID)
	switch {
	case st.Busy:
		return StatusWanted
	case st.Space:
		return StatusSpace
	case len(st.Outcomes) > 0:
		return StatusNotFound
	}
	return StatusWanted
}
