package mcp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/HJSielcken/seer/internal/core"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/tmdb"
)

// Tools to find something to watch, and to get it.

// card is a title as the posters show it.
type card struct {
	Type       string  `json:"type"`
	TMDBID     int64   `json:"tmdbId"`
	Title      string  `json:"title"`
	Year       int     `json:"year,omitempty"`
	PosterPath string  `json:"posterPath,omitempty"`
	Overview   string  `json:"overview,omitempty"`
	Rating     float64 `json:"rating,omitempty"`
	Note       string  `json:"note,omitempty"`
	MediaID    int64   `json:"mediaId,omitempty"`
	Status     string  `json:"status,omitempty"` // in the library: available, partial, downloading, wanted, waiting, ...
	Episodes   string  `json:"episodes,omitempty"`
}

type titlesOut struct {
	Heading string `json:"heading"`
	Total   int    `json:"total,omitempty"`
	Pages   int    `json:"pages,omitempty"`
	Titles  []card `json:"titles"`
	Done    string `json:"done,omitempty"`
}

func short(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n])) + "…"
	}
	return s
}

func (s *Server) card(ctx context.Context, m store.Media) card {
	c := card{Type: m.Type, TMDBID: m.TMDBID, Title: m.Title, Year: m.Year, PosterPath: m.PosterPath, Overview: short(m.Overview, 280), MediaID: m.ID}
	if m.ID > 0 {
		if sum, err := s.Svc.Summarize(ctx, m); err == nil {
			c.Status = sum.Status
			if m.Type == "tv" && sum.EpisodeCount > 0 {
				c.Episodes = fmt.Sprintf("%d of %d", sum.EpisodeFiles, sum.EpisodeCount)
			}
		}
	}
	return c
}

// cards adds what seer has of each title.
func (s *Server) cards(ctx context.Context, rs []tmdb.Result, most int) []card {
	out := []card{}
	for _, r := range rs[:min(len(rs), most)] {
		c := card{Type: r.Type, TMDBID: r.TMDBID}
		if m, err := s.Svc.Store.MediaByTMDB(ctx, r.Type, r.TMDBID); err == nil {
			c = s.card(ctx, m)
		}
		c.Title, c.Year, c.PosterPath, c.Overview, c.Rating = r.Title, r.Year, r.PosterPath, short(r.Overview, 280), r.VoteAverage
		out = append(out, c)
	}
	return out
}

var lists = map[string]string{
	"trending": "Trending this week", "trending-movies": "Trending movies", "trending-tv": "Trending series",
	"popular-movies": "Popular movies", "popular-tv": "Popular series", "now-playing": "In the cinema now", "upcoming": "Coming to the cinema",
	"top-movies": "Best rated movies", "top-tv": "Best rated series", "airing": "New episodes this week",
	"digital": "New to stream or buy", "soon": "Coming to digital soon", "new-tv": "New series", "for-you": "For you",
}

func validType(typ string) error {
	if typ != "" && typ != "movie" && typ != "tv" {
		return errors.New("type is movie or tv")
	}
	return nil
}

const posters = " Shows the person posters with a button to add each, so don't type the list out again."

func (s *Server) findTools(srv *sdk.Server) {
	type libraryIn struct {
		Text   string `json:"text,omitempty" jsonschema:"in the title, the original title or another title"`
		Type   string `json:"type,omitempty" jsonschema:"movie or tv"`
		Status string `json:"status,omitempty" jsonschema:"available, partial, downloading, wanted (being searched), notfound (searched, nothing fits yet), space (waits for disk space), waiting (not out yet) or unmonitored"`
		Sort   string `json:"sort,omitempty" jsonschema:"added (newest first, the default), title, year or size"`
		Limit  int    `json:"limit,omitempty" jsonschema:"30 by default, at most 200"`
		Offset int    `json:"offset,omitempty"`
	}
	tool(s, srv, "search_library", "Search the library", reads, "Finds titles in seer's library, with their state."+posters, func(ctx context.Context, in libraryIn) (any, error) {
		all, err := s.Svc.Library(ctx)
		if err != nil {
			return nil, err
		}
		text := strings.ToLower(strings.TrimSpace(in.Text))
		all = slices.DeleteFunc(all, func(i core.LibraryItem) bool {
			has := func(t string) bool { return strings.Contains(strings.ToLower(t), text) }
			return in.Type != "" && i.Type != in.Type || in.Status != "" && i.Status != in.Status ||
				text != "" && !has(i.Title) && !has(i.OriginalTitle) && !has(named(i.Media)) && !slices.ContainsFunc(i.AltTitles, has)
		})
		slices.SortStableFunc(all, func(a, b core.LibraryItem) int {
			switch in.Sort {
			case "title":
				return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
			case "year":
				return b.Year - a.Year
			case "size":
				return int(max(min(b.Size-a.Size, 1), -1))
			}
			return b.AddedAt.Compare(a.AddedAt)
		})
		out := titlesOut{Heading: "In the library", Total: len(all), Titles: []card{}}
		from := min(max(in.Offset, 0), len(all))
		for _, i := range all[from:min(from+limit(in.Limit, 30, 200), len(all))] {
			c := s.card(ctx, i.Media)
			c.Overview = ""
			if i.Size > 0 {
				c.Note = sizeText(i.Size)
			}
			out.Titles = append(out.Titles, c)
		}
		return out, nil
	})

	type findIn struct {
		Text string `json:"text" jsonschema:"the title"`
		Type string `json:"type,omitempty" jsonschema:"movie or tv; both when left out"`
		Page int    `json:"page,omitempty"`
	}
	tool(s, srv, "search_titles", "Search movies and series", reads, "Searches TMDB for movies and series, and tells which are in the library."+posters, func(ctx context.Context, in findIn) (any, error) {
		if err := validType(in.Type); err != nil {
			return nil, err
		}
		rs, pages, err := s.Svc.TMDB().Search(ctx, in.Text, in.Type, max(in.Page, 1))
		if err != nil {
			return nil, err
		}
		return titlesOut{Heading: in.Text, Pages: pages, Titles: s.cards(ctx, rs, 20)}, nil
	})

	type discoverIn struct {
		List string `json:"list" jsonschema:"trending, trending-movies, trending-tv, popular-movies, popular-tv, now-playing (cinema), upcoming (cinema), digital (new to stream or buy, so downloadable now), soon (coming to digital), new-tv, airing, top-movies, top-tv, or for-you (based on the library and requests)"`
		Page int    `json:"page,omitempty"`
	}
	tool(s, srv, "discover", "Discover", reads, "Popular, new, coming and recommended movies and series, and which are in the library. For filters such as genre or year use tmdb_get with /discover/movie, then show_titles."+posters,
		func(ctx context.Context, in discoverIn) (any, error) {
			heading := lists[in.List]
			if heading == "" {
				return nil, errors.New("there is no list with that name")
			}
			switch in.List {
			case "for-you":
				rs, personal, err := s.Svc.Recommend(ctx, currentUser(ctx).ID, "")
				if !personal {
					heading = lists["trending"]
				}
				return titlesOut{Heading: heading, Titles: s.cards(ctx, rs, 24)}, err
			case "digital", "soon", "new-tv":
				typ, key := "movie", in.List
				if key == "new-tv" {
					typ, key = "tv", "new"
				}
				rows, err := s.Svc.TMDB().Home(ctx, typ)
				if err != nil {
					return nil, err
				}
				out := titlesOut{Heading: heading, Titles: []card{}}
				for _, r := range rows {
					if r.Key == key {
						out.Titles = s.cards(ctx, r.Results, 24)
					}
				}
				return out, nil
			}
			rs, pages, err := s.Svc.TMDB().List(ctx, in.List, max(in.Page, 1))
			return titlesOut{Heading: heading, Pages: pages, Titles: s.cards(ctx, rs, 20)}, err
		})

	tool(s, srv, "related", "Related titles", reads, "Movies or series that go with one: what TMDB recommends for it, and for a movie the other parts of its collection."+posters, func(ctx context.Context, in titleIn) (any, error) {
		m, err := s.title(ctx, in)
		if err != nil {
			return nil, err
		}
		rs, err := s.Svc.TMDB().Recommendations(ctx, m.Type, m.TMDBID)
		if err != nil {
			return nil, err
		}
		if m.Type == "movie" {
			if c, ok, err := s.Svc.MovieCollection(ctx, m.TMDBID); err == nil && ok {
				var parts []tmdb.Result
				for _, p := range c.Parts {
					if p.TMDBID != m.TMDBID {
						parts = append(parts, p.Result)
					}
				}
				rs = append(parts, slices.DeleteFunc(rs, func(r tmdb.Result) bool {
					return slices.ContainsFunc(parts, func(p tmdb.Result) bool { return p.TMDBID == r.TMDBID })
				})...)
			}
		}
		return titlesOut{Heading: "Like " + named(m), Titles: s.cards(ctx, rs, 24)}, nil
	})

	type shown struct {
		Type   string `json:"type" jsonschema:"movie or tv"`
		TMDBID int64  `json:"tmdbId"`
		Note   string `json:"note,omitempty" jsonschema:"a few words of why, such as: same director"`
	}
	type showIn struct {
		Heading string  `json:"heading,omitempty" jsonschema:"what this list is"`
		Titles  []shown `json:"titles" jsonschema:"in order, at most 24"`
	}
	tool(s, srv, "show_titles", "Show titles", reads, "Shows titles you picked yourself as posters, each with a short note: your own recommendations, or a selection from other tools. Use the ids of other tools, never from memory."+posters,
		func(ctx context.Context, in showIn) (any, error) {
			if len(in.Titles) == 0 || len(in.Titles) > 24 {
				return nil, errors.New("give 1 to 24 titles")
			}
			got := make([]card, len(in.Titles))
			var wg sync.WaitGroup
			for i, t := range in.Titles {
				wg.Go(func() {
					var r tmdb.Result
					switch t.Type {
					case "movie":
						if m, err := s.Svc.TMDB().Movie(ctx, t.TMDBID); err == nil {
							r = tmdb.Result{Type: "movie", TMDBID: m.ID, Title: m.Title, Year: m.Year(), Overview: m.Overview, PosterPath: m.PosterPath, VoteAverage: m.VoteAverage}
						}
					case "tv":
						if m, err := s.Svc.TMDB().Show(ctx, t.TMDBID); err == nil {
							r = tmdb.Result{Type: "tv", TMDBID: m.ID, Title: m.Name, Year: m.Year(), Overview: m.Overview, PosterPath: m.PosterPath, VoteAverage: m.VoteAverage}
						}
					}
					if r.TMDBID > 0 {
						got[i] = s.cards(ctx, []tmdb.Result{r}, 1)[0]
						got[i].Note = short(t.Note, 60)
					}
				})
			}
			wg.Wait()
			got = slices.DeleteFunc(got, func(c card) bool { return c.TMDBID == 0 })
			if len(got) == 0 {
				return nil, errors.New("TMDB has none of these")
			}
			return titlesOut{Heading: in.Heading, Titles: got}, nil
		})
}

func sizeText(n int64) string {
	if n >= 1e9 {
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	}
	return fmt.Sprintf("%d MB", n/1e6)
}

// ---------------------------------------------------------------- changes

// pick is a release someone may choose. Claude only gets a ref to it: the
// magnet link can have a personal key.
type pick struct {
	release         release.Release
	typ             string
	tmdbID          int64
	season, episode int
	until           time.Time
}

// found keeps the releases of the last searches.
type found struct {
	mu    sync.Mutex
	picks map[string]pick
}

const (
	pickTime = 2 * time.Hour
	maxPicks = 2000
)

func (f *found) keep(p pick) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	ref := hex.EncodeToString(b)
	now := time.Now()
	p.until = now.Add(pickTime)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.picks == nil || len(f.picks) >= maxPicks {
		f.picks = map[string]pick{}
	}
	f.picks[ref] = p
	return ref
}

func (f *found) get(ref string) (pick, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.picks[ref]
	return p, ok && time.Now().Before(p.until)
}

func (s *Server) changeTools(srv *sdk.Server) {
	who := func(ctx context.Context) core.Requester {
		u := currentUser(ctx)
		return core.Requester{ID: u.ID, Name: u.Name, Approved: true}
	}
	checkMonitor := func(monitor string, seasons []int) error {
		if monitor != "" && (len(seasons) > 0 || !core.ValidMonitor(monitor)) {
			return errors.New("give seasons, or a monitor of all, future, missing, first or latest")
		}
		return nil
	}

	type addIn struct {
		Type     string `json:"type" jsonschema:"movie or tv"`
		TMDBID   int64  `json:"tmdbId"`
		Download *bool  `json:"download,omitempty" jsonschema:"look for it and download it, now and until it is found; true unless you say false, which only adds it to the library"`
		Seasons  []int  `json:"seasons,omitempty" jsonschema:"of a series: only these seasons"`
		Monitor  string `json:"monitor,omitempty" jsonschema:"of a series, instead of seasons: all (the default), future, missing, first or latest"`
	}
	tool(s, srv, "add_title", "Add to the library", changes, "Adds a movie or series to the library, and has seer look for it and download the best release. Works for titles that are in the library already too, such as for another season.",
		func(ctx context.Context, in addIn) (any, error) {
			if in.Type != "movie" && in.Type != "tv" || in.TMDBID <= 0 {
				return nil, errors.New("need type (movie or tv) and tmdbId")
			}
			if in.Type == "movie" && (in.Monitor != "" || len(in.Seasons) > 0) {
				return nil, errors.New("a movie has no seasons")
			}
			if err := checkMonitor(in.Monitor, in.Seasons); err != nil {
				return nil, err
			}
			var m store.Media
			var err error
			done := "Added. seer looks for it now."
			if in.Download != nil && !*in.Download {
				done = "Added to the library, without looking for it."
				m, err = s.Svc.AddToLibrary(ctx, in.Type, in.TMDBID)
			} else {
				m, err = s.Svc.Request(ctx, in.Type, in.TMDBID, in.Seasons, in.Monitor, who(ctx))
			}
			if err != nil {
				return nil, err
			}
			return titlesOut{Heading: "Added", Titles: []card{s.card(ctx, m)}, Done: done}, nil
		})

	tool(s, srv, "search_now", "Look for it again", changes, "Has seer look now for what is missing of a title in the library, and download the best it finds. It goes on in the background: look at downloads or history after a minute.",
		func(ctx context.Context, in titleIn) (any, error) {
			m, err := s.title(ctx, in)
			if err != nil {
				return nil, err
			}
			if m.ID == 0 {
				return nil, errors.New("this isn't in the library: use add_title")
			}
			sum, err := s.Svc.Summarize(ctx, m)
			if err != nil {
				return nil, err
			}
			if !m.Monitored {
				return nil, errors.New("seer doesn't look for this one by itself: switch that on with set_auto_download")
			}
			go func() {
				if err := s.Svc.SearchMedia(s.Base, m.ID); err != nil {
					s.Log.Warn("search failed", "media", m.Title, "err", err)
				}
			}()
			return map[string]string{"done": "Looking for " + named(m) + ".", "status": sum.Status}, nil
		})

	type startIn struct {
		Ref     string `json:"ref" jsonschema:"the ref of a release from search_downloads"`
		Replace bool   `json:"replace,omitempty" jsonschema:"remove the files there are now once this one is in; otherwise both stay"`
	}
	tool(s, srv, "start_download", "Start a download", removes, "Downloads one release of search_downloads. A title that isn't in the library is added. A release that seer rejects can be downloaded too, if the person wants that one.",
		func(ctx context.Context, in startIn) (any, error) {
			p, ok := s.found.get(in.Ref)
			if !ok {
				return nil, errors.New("this ref is unknown or too old: search again")
			}
			m, err := s.Svc.AddToLibrary(ctx, p.typ, p.tmdbID)
			if err != nil {
				return nil, err
			}
			d, err := s.Svc.GrabRelease(ctx, m.ID, p.release, p.season, p.episode, in.Replace)
			if err != nil {
				return nil, err
			}
			out := s.downloadList(ctx, []store.Download{d}, 1)
			out.Done = "Started."
			return out, nil
		})

	type cancelIn struct {
		IDs     []int64 `json:"ids" jsonschema:"ids of downloads"`
		Another bool    `json:"another,omitempty" jsonschema:"block these releases and look for others; otherwise seer stops looking for what they were for"`
	}
	tool(s, srv, "cancel_download", "Cancel downloads", removes, "Stops running downloads and deletes what came in so far. Files in the library stay.", func(ctx context.Context, in cancelIn) (any, error) {
		if len(in.IDs) == 0 {
			return nil, errors.New("need ids")
		}
		n, err := s.Svc.CancelDownloads(ctx, in.IDs, in.Another, currentUser(ctx).Name)
		if err != nil {
			return nil, err
		}
		return map[string]any{"cancelled": n, "done": fmt.Sprintf("Cancelled %d.", n)}, nil
	})

	type autoIn struct {
		MediaID int64  `json:"mediaId"`
		On      bool   `json:"on" jsonschema:"whether seer looks for it by itself"`
		Seasons []int  `json:"seasons,omitempty" jsonschema:"of a series, when on: these seasons, next to what it looks for already"`
		Monitor string `json:"monitor,omitempty" jsonschema:"of a series, when on: all, future, missing, first or latest, in place of what it looks for now"`
	}
	tool(s, srv, "set_auto_download", "Download by itself", changes, "Switches on or off whether seer looks for a title in the library by itself. On also starts looking now. Off keeps files and running downloads.",
		func(ctx context.Context, in autoIn) (any, error) {
			if err := checkMonitor(in.Monitor, in.Seasons); err != nil {
				return nil, err
			}
			m, err := s.Svc.Store.Media(ctx, in.MediaID)
			if err != nil {
				return nil, err
			}
			switch {
			case m.Type != "tv" && (in.Monitor != "" || len(in.Seasons) > 0):
				return nil, errors.New("a movie has no seasons")
			case !in.On:
				err = s.Svc.Store.SetMonitored(ctx, m.ID, false)
			case len(in.Seasons) > 0:
				err = s.Svc.MonitorSeasons(ctx, m.ID, in.Seasons, who(ctx))
			case in.Monitor != "":
				err = s.Svc.MonitorSeries(ctx, m.ID, in.Monitor, who(ctx))
			default:
				err = s.Svc.MonitorMedia(ctx, m.ID, who(ctx))
			}
			if err != nil {
				return nil, err
			}
			if m, err = s.Svc.Store.Media(ctx, m.ID); err != nil {
				return nil, err
			}
			done := "seer looks for it by itself."
			if !in.On {
				done = "seer no longer looks for it by itself."
			}
			return titlesOut{Heading: "Changed", Titles: []card{s.card(ctx, m)}, Done: done}, nil
		})

	type qualityIn struct {
		MediaIDs    []int64  `json:"mediaIds"`
		Resolutions []string `json:"resolutions,omitempty" jsonschema:"of 2160p, 1080p, 720p, 576p and 480p, best first; leave out to follow the quality settings"`
	}
	type qualityWas struct {
		MediaID     int64    `json:"mediaId"`
		Title       string   `json:"title"`
		Resolutions []string `json:"resolutions"`
	}
	tool(s, srv, "set_quality", "Choose the quality", changes, "Sets in which resolutions titles in the library are wanted, or has them follow the quality settings. Files stay as they are, except of titles that are picked under Titles to upgrade in Settings. Answers what each title had before, to undo it.",
		func(ctx context.Context, in qualityIn) (any, error) {
			if len(in.MediaIDs) == 0 {
				return nil, errors.New("need mediaIds")
			}
			if err := core.CheckResolutions(in.Resolutions); err != nil {
				return nil, err
			}
			// All of them exist, or nothing changes.
			before := []qualityWas{}
			for _, id := range in.MediaIDs {
				m, err := s.Svc.Store.Media(ctx, id)
				if err != nil {
					return nil, fmt.Errorf("title %d: %w", id, err)
				}
				before = append(before, qualityWas{m.ID, m.Title, m.Resolutions})
			}
			for _, b := range before {
				if err := s.Svc.Store.SetResolutions(ctx, b.MediaID, in.Resolutions); err != nil {
					return nil, err
				}
			}
			return map[string]any{"changed": len(before), "before": before, "done": fmt.Sprintf("Changed %d.", len(before))}, nil
		})
}
