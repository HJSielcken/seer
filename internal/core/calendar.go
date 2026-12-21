package core

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/store"
)

// CalendarEntry is an episode airing or a movie coming out.
type CalendarEntry struct {
	Date       string `json:"date"` // YYYY-MM-DD
	Kind       string `json:"kind"` // episode, cinema, digital
	MediaID    int64  `json:"mediaId"`
	MediaType  string `json:"mediaType"`
	Title      string `json:"title"`
	Season     int    `json:"season,omitempty"`
	Episode    int    `json:"episode,omitempty"`
	Episodes   int    `json:"episodes,omitempty"` // >1 when a whole batch drops the same day
	EpTitle    string `json:"episodeTitle,omitempty"`
	PosterPath string `json:"posterPath"`
	HasFile    bool   `json:"hasFile"`
	Monitored  bool   `json:"monitored"`
}

type digitalCache struct {
	mu sync.Mutex
	m  map[int64]digitalEntry
}

type digitalEntry struct {
	date string
	at   time.Time
}

// digitalDate returns the movie's first digital/physical release, cached
// for a day.
func (s *Service) digitalDate(ctx context.Context, tmdbID int64) string {
	s.digital.mu.Lock()
	if e, ok := s.digital.m[tmdbID]; ok && time.Since(e.at) < 24*time.Hour {
		s.digital.mu.Unlock()
		return e.date
	}
	s.digital.mu.Unlock()
	mv, err := s.TMDB().Movie(ctx, tmdbID)
	if err != nil {
		return ""
	}
	s.digital.mu.Lock()
	if s.digital.m == nil {
		s.digital.m = map[int64]digitalEntry{}
	}
	s.digital.m[tmdbID] = digitalEntry{date: mv.DigitalRelease, at: time.Now()}
	s.digital.mu.Unlock()
	return mv.DigitalRelease
}

// Calendar lists episodes and movie releases of library items between from
// and to (inclusive, YYYY-MM-DD).
func (s *Service) Calendar(ctx context.Context, from, to string) ([]CalendarEntry, error) {
	lib, err := s.Store.ListMedia(ctx)
	if err != nil {
		return nil, err
	}
	in := func(d string) bool { return len(d) >= 10 && d[:10] >= from && d[:10] <= to }
	out := []CalendarEntry{}
	var digital []CalendarEntry // filled concurrently, merged after wg.Wait
	var (
		mu sync.Mutex
		wg sync.WaitGroup
		// Only a few TMDB calls at a time.
		sem = make(chan struct{}, 4)
	)
	for _, m := range lib {
		switch m.Type {
		case "tv":
			eps, err := s.Store.Episodes(ctx, m.ID)
			if err != nil {
				continue
			}
			// Group same-day drops (whole seasons on streaming services).
			type key struct {
				date   string
				season int
			}
			groups := map[key][]store.Episode{}
			var order []key
			for _, e := range eps {
				if !in(e.AirDate) || e.Season == 0 {
					continue
				}
				k := key{e.AirDate[:10], e.Season}
				if _, ok := groups[k]; !ok {
					order = append(order, k)
				}
				groups[k] = append(groups[k], e)
			}
			for _, k := range order {
				g := groups[k]
				first := g[0]
				ce := CalendarEntry{Date: k.date, Kind: "episode", MediaID: m.ID, MediaType: "tv", Title: m.Title,
					Season: first.Season, Episode: first.Episode, EpTitle: first.Title, PosterPath: m.PosterPath,
					HasFile: true, Monitored: false}
				for _, e := range g {
					ce.HasFile = ce.HasFile && e.HasFile
					ce.Monitored = ce.Monitored || e.Monitored
				}
				if len(g) > 1 {
					ce.Episodes, ce.EpTitle = len(g), ""
				}
				out = append(out, ce)
			}
		case "movie":
			base := CalendarEntry{MediaID: m.ID, MediaType: "movie", Title: m.Title, PosterPath: m.PosterPath,
				HasFile: m.HasFile, Monitored: m.Monitored}
			if in(m.ReleaseDate) {
				e := base
				e.Date, e.Kind = m.ReleaseDate[:10], "cinema"
				out = append(out, e)
			}
			// Digital dates are only worth a lookup for recent or upcoming films.
			if m.ReleaseDate == "" || m.ReleaseDate[:min(10, len(m.ReleaseDate))] >= time.Now().AddDate(-1, 0, 0).Format("2006-01-02") {
				wg.Add(1)
				go func(m store.Media) {
					defer wg.Done()
					sem <- struct{}{}
					d := s.digitalDate(ctx, m.TMDBID)
					<-sem
					if in(d) {
						e := base
						e.Date, e.Kind = d, "digital"
						mu.Lock()
						digital = append(digital, e)
						mu.Unlock()
					}
				}(m)
			}
		}
	}
	wg.Wait()
	out = append(out, digital...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].Title < out[j].Title
	})
	return out, nil
}
