package core

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/store"
)

// Why a title is suggested for clean-up.
const (
	CleanupWatched = "watched" // everyone who started it has watched all of it
	CleanupUnused  = "unused"  // nobody watched it in a year
)

const (
	unusedAfter = 365 * 24 * time.Hour
	// A title that was watched yesterday may still be talked about, or be
	// watched again with somebody else.
	watchedAfter = 30 * 24 * time.Hour
	watchTTL     = time.Hour
)

// Suggestion is a title that could go. seer only suggests: deleting is done by
// hand under Manage files.
type Suggestion struct {
	Media       Summary    `json:"media"`
	Reason      string     `json:"reason"`
	Files       int        `json:"files"` // 0 when seer doesn't know where they are
	Size        int64      `json:"size"`
	LastWatched *time.Time `json:"lastWatched"`
	Since       *time.Time `json:"since"`     // when its last file came, for unused ones
	WatchedBy   []string   `json:"watchedBy"` // who watched all of it
	Waiting     []string   `json:"waiting"`   // who asked for it and hasn't started
	KeptBy      string     `json:"keptBy"`    // set for a title that isn't suggested any more
}

// viewing is what one person watched of one title.
type viewing struct {
	done    map[[2]int]bool // episodes; a movie is {0, 0}
	halfway bool            // stopped somewhere in the middle
	last    time.Time
}

// watching is what Jellyfin knows about everything, by media id.
type watching struct {
	people map[string]string // user id -> name
	views  map[int64]map[string]*viewing
	added  map[int64]time.Time // when the last file came
}

type watchCache struct {
	mu sync.Mutex // also keeps two pages from asking Jellyfin at once
	v  *watching
	at time.Time
}

// Cleanup suggests titles to delete, largest first. Kept ones come along,
// marked, so they can be suggested again.
func (s *Service) Cleanup(ctx context.Context, refresh bool) ([]Suggestion, error) {
	w, err := s.watching(ctx, refresh)
	if err != nil {
		return nil, err
	}
	library, err := s.Store.ListMedia(ctx)
	if err != nil {
		return nil, err
	}
	use, err := s.Store.DiskUse(ctx)
	if err != nil {
		return nil, err
	}
	kept, err := s.Store.KeptTitles(ctx)
	if err != nil {
		return nil, err
	}
	out := []Suggestion{}
	for _, m := range library {
		have, err := s.onDisk(ctx, m)
		if err != nil {
			return nil, err
		}
		sug, ok := judge(m, have, w, s.Now())
		if !ok {
			continue
		}
		if sug.Media, err = s.Summarize(ctx, m); err != nil {
			return nil, err
		}
		if sug.Media.Downloading > 0 {
			continue
		}
		sug.Files, sug.Size, sug.KeptBy = use[m.ID].Files, use[m.ID].Size, kept[m.ID]
		by, err := s.Store.Requesters(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		for id := range by {
			if name := w.people[id]; name != "" && w.views[m.ID][id] == nil {
				sug.Waiting = append(sug.Waiting, name)
			}
		}
		sort.Strings(sug.Waiting)
		out = append(out, sug)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Size > out[j].Size })
	return out, nil
}

// onDisk lists the episodes you have, without specials; {0, 0} for a movie.
func (s *Service) onDisk(ctx context.Context, m store.Media) ([][2]int, error) {
	if m.Type == "movie" {
		if m.HasFile {
			return [][2]int{{0, 0}}, nil
		}
		return nil, nil
	}
	eps, err := s.Store.Episodes(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	var have [][2]int
	for _, e := range eps {
		if e.HasFile && e.Season > 0 {
			have = append(have, [2]int{e.Season, e.Episode})
		}
	}
	return have, nil
}

func judge(m store.Media, have [][2]int, w *watching, now time.Time) (Suggestion, bool) {
	sug := Suggestion{WatchedBy: []string{}, Waiting: []string{}}
	if len(have) == 0 {
		return sug, false
	}
	var last time.Time
	started, all := 0, true
	for id, v := range w.views[m.ID] {
		if v.last.After(last) {
			last = v.last
		}
		done := !v.halfway
		for _, e := range have {
			done = done && v.done[e]
		}
		started++
		if done {
			sug.WatchedBy = append(sug.WatchedBy, w.people[id])
		}
		all = all && done
	}
	sort.Strings(sug.WatchedBy)
	if !last.IsZero() {
		sug.LastWatched = &last
	}
	if started > 0 && all && now.Sub(last) > watchedAfter {
		sug.Reason = CleanupWatched
		return sug, true
	}
	// Without a date from Jellyfin nothing says how long it has been here.
	since, ok := w.added[m.ID]
	if !ok || now.Sub(since) < unusedAfter || now.Sub(last) < unusedAfter {
		return sug, false
	}
	sug.Reason, sug.Since = CleanupUnused, &since
	return sug, true
}

// watching asks Jellyfin what everybody watched. One person missing could
// make a title look finished, so any failure is an error.
func (s *Service) watching(ctx context.Context, refresh bool) (*watching, error) {
	j := s.Jellyfin()
	if !j.Configured() {
		return nil, errors.New("connect Jellyfin first. It knows who watched what")
	}
	s.watched.mu.Lock()
	defer s.watched.mu.Unlock()
	if s.watched.v != nil && !refresh && s.Now().Sub(s.watched.at) < watchTTL {
		return s.watched.v, nil
	}
	w := &watching{people: map[string]string{}, views: map[int64]map[string]*viewing{}, added: map[int64]time.Time{}}
	titles := map[string]int64{} // Jellyfin's item id -> media id
	for typ, kind := range map[string]string{"Movie": "movie", "Series": "tv"} {
		items, err := j.Items(ctx, typ)
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			id, _ := strconv.ParseInt(it.Provider("Tmdb"), 10, 64)
			if id == 0 {
				continue
			}
			m, err := s.Store.MediaByTMDB(ctx, kind, id)
			if errors.Is(err, store.ErrNotFound) {
				continue
			} else if err != nil {
				return nil, err
			}
			titles[it.ID] = m.ID
			if kind == "movie" && it.DateCreated.After(w.added[m.ID]) {
				w.added[m.ID] = it.DateCreated.Time
			}
		}
	}
	episodes, err := j.Items(ctx, "Episode")
	if err != nil {
		return nil, err
	}
	for _, it := range episodes {
		if id, ok := titles[it.SeriesID]; ok && it.DateCreated.After(w.added[id]) {
			w.added[id] = it.DateCreated.Time
		}
	}
	users, disabled, err := j.Users(ctx)
	if err != nil {
		return nil, err
	}
	for i, u := range users {
		if disabled[i] {
			continue
		}
		w.people[u.ID] = u.Name
		items, err := j.Watched(ctx, u.ID)
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			item := it.ID
			if it.Type == "Episode" {
				item = it.SeriesID
			}
			id, ok := titles[item]
			// Specials don't count: hardly anybody watches them all.
			if !ok || (it.Type == "Episode" && it.ParentIndexNumber == 0) {
				continue
			}
			if w.views[id] == nil {
				w.views[id] = map[string]*viewing{}
			}
			v := w.views[id][u.ID]
			if v == nil {
				v = &viewing{done: map[[2]int]bool{}}
				w.views[id][u.ID] = v
			}
			if it.UserData.LastPlayedDate.After(v.last) {
				v.last = it.UserData.LastPlayedDate.Time
			}
			switch {
			case !it.UserData.Played:
				v.halfway = true
			case it.Type == "Episode":
				for e := it.IndexNumber; e <= max(it.IndexNumberEnd, it.IndexNumber); e++ {
					v.done[[2]int{it.ParentIndexNumber, e}] = true
				}
			default:
				v.done[[2]int{}] = true
			}
		}
	}
	s.watched.v, s.watched.at = w, s.Now()
	return w, nil
}
