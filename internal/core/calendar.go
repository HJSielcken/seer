package core

import (
	"context"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/tmdb"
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
	// BackdropPath is the wide picture, for the cards of Home.
	BackdropPath string `json:"backdropPath"`
	HasFile      bool   `json:"hasFile"`
	// Resolution is what its files have, or empty when that differs or nobody knows.
	Resolution string `json:"resolution,omitempty"`
	Monitored  bool   `json:"monitored"`
}

type digitalCache struct {
	mu sync.Mutex
	m  map[int64]digitalEntry
	at map[int64]time.Time // when knownHomeDate last asked for it
}

type digitalEntry struct {
	movie tmdb.Movie // only its release dates
	at    time.Time
}

// digitalDate returns the movie's first digital/physical release.
func (s *Service) digitalDate(ctx context.Context, tmdbID int64) string {
	return s.homeDates(ctx, tmdbID).HomeRelease()
}

// knownHomeDate is digitalDate without waiting for TMDB: what is known already,
// also when that is a day old. Meanwhile it is looked up in the background, at
// most once a minute.
func (s *Service) knownHomeDate(tmdbID int64) string {
	s.digital.mu.Lock()
	defer s.digital.mu.Unlock()
	e, ok := s.digital.m[tmdbID]
	if (!ok || time.Since(e.at) >= 24*time.Hour) && time.Since(s.digital.at[tmdbID]) >= time.Minute {
		if s.digital.at == nil {
			s.digital.at = map[int64]time.Time{}
		}
		s.digital.at[tmdbID] = time.Now()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			s.homeDates(ctx, tmdbID)
		}()
	}
	return e.movie.HomeRelease()
}

// homeDates returns a movie with its digital and disc dates, cached for a
// day. The dates are empty when TMDB can't be reached.
func (s *Service) homeDates(ctx context.Context, tmdbID int64) tmdb.Movie {
	s.digital.mu.Lock()
	if e, ok := s.digital.m[tmdbID]; ok && time.Since(e.at) < 24*time.Hour {
		s.digital.mu.Unlock()
		return e.movie
	}
	s.digital.mu.Unlock()
	mv, err := s.TMDB().Movie(ctx, tmdbID)
	if err != nil {
		return tmdb.Movie{}
	}
	mv = tmdb.Movie{DigitalRelease: mv.DigitalRelease, PhysicalRelease: mv.PhysicalRelease}
	s.digital.mu.Lock()
	if s.digital.m == nil {
		s.digital.m = map[int64]digitalEntry{}
	}
	s.digital.m[tmdbID] = digitalEntry{movie: mv, at: time.Now()}
	s.digital.mu.Unlock()
	return mv
}

// ReleaseDates are when a movie comes out, and what that means for seer.
type ReleaseDates struct {
	Cinema   string `json:"cinema"`
	Digital  string `json:"digital"`
	Physical string `json:"physical"`
	// SearchFrom is the day seer starts searching; empty means it already
	// may. Estimated is true when it is counted from the cinema release,
	// because no digital or disc date is known.
	SearchFrom string `json:"searchFrom"`
	Estimated  bool   `json:"estimated"`
}

// ReleaseDates looks up the release dates of a movie in the library.
func (s *Service) ReleaseDates(ctx context.Context, m store.Media) ReleaseDates {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out := ReleaseDates{Cinema: m.ReleaseDate}
	if s.TMDB().APIKey != "" {
		mv := s.homeDates(ctx, m.TMDBID)
		out.Digital, out.Physical = mv.DigitalRelease, mv.PhysicalRelease
	}
	if wait, until := s.awaitingDigital(ctx, m); wait {
		out.SearchFrom, out.Estimated = until, out.Digital == "" && out.Physical == ""
	}
	// searchMovie never searches before the release date either.
	if m.ReleaseDate > s.Now().UTC().Format("2006-01-02") && m.ReleaseDate > out.SearchFrom {
		out.SearchFrom, out.Estimated = m.ReleaseDate, false
	}
	return out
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
					Season: first.Season, Episode: first.Episode, EpTitle: first.Title, PosterPath: m.PosterPath, BackdropPath: m.BackdropPath,
					HasFile: true, Monitored: false}
				for _, e := range g {
					ce.HasFile = ce.HasFile && e.HasFile
					ce.Monitored = ce.Monitored || e.Monitored
				}
				if ce.HasFile {
					ce.Resolution = s.haveIn(ctx, m.ID, g)
				}
				if len(g) > 1 {
					ce.Episodes, ce.EpTitle = len(g), ""
				}
				out = append(out, ce)
			}
		case "movie":
			base := CalendarEntry{MediaID: m.ID, MediaType: "movie", Title: m.Title, PosterPath: m.PosterPath, BackdropPath: m.BackdropPath,
				HasFile: m.HasFile, Monitored: m.Monitored}
			if in(m.ReleaseDate) {
				e := base
				if e.HasFile {
					e.Resolution = s.haveIn(ctx, m.ID, nil)
				}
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
						if e.HasFile {
							e.Resolution = s.haveIn(ctx, m.ID, nil)
						}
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

// haveIn returns the resolution of the files of a movie, or of these episodes
// of a series. It is empty when they differ or when nobody knows.
func (s *Service) haveIn(ctx context.Context, mediaID int64, eps []store.Episode) string {
	files, err := s.Store.Files(ctx, mediaID)
	if err != nil {
		return ""
	}
	have, found := "", false
	for _, f := range files {
		if eps != nil && !slices.ContainsFunc(eps, func(e store.Episode) bool {
			return f.Season != nil && f.Episode != nil && *f.Season == e.Season && *f.Episode == e.Episode
		}) {
			continue
		}
		if found && f.Resolution != have {
			return ""
		}
		have, found = f.Resolution, true
	}
	return have
}
