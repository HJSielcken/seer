package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

// This file is for looking into what seer does and why (internal/mcp). Nothing
// in it changes the library.

// Title is a title of the library, by id or by TMDB id. One that isn't in it
// is read from TMDB, with id 0.
func (s *Service) Title(ctx context.Context, id int64, typ string, tmdbID int64) (store.Media, error) {
	if id > 0 {
		return s.Store.Media(ctx, id)
	}
	if typ != "movie" && typ != "tv" || tmdbID <= 0 {
		return store.Media{}, badInput("give a mediaId, or a type (movie or tv) with a tmdbId")
	}
	m, err := s.Store.MediaByTMDB(ctx, typ, tmdbID)
	if !errors.Is(err, store.ErrNotFound) {
		return m, err
	}
	if typ == "tv" {
		sh, err := s.TMDB().Show(ctx, tmdbID)
		return store.Media{Type: typ, TMDBID: tmdbID, IMDBID: sh.ExternalIDs.IMDBID, TVDBID: sh.ExternalIDs.TVDBID, Title: sh.Name,
			OriginalTitle: sh.OriginalName, OriginalLanguage: sh.OriginalLang, Year: sh.Year(), ReleaseDate: sh.FirstAirDate, PosterPath: sh.PosterPath, BackdropPath: sh.BackdropPath}, err
	}
	mv, err := s.TMDB().Movie(ctx, tmdbID)
	return store.Media{Type: typ, TMDBID: tmdbID, IMDBID: mv.IMDBID, Title: mv.Title, OriginalTitle: mv.OriginalTitle,
		OriginalLanguage: mv.OriginalLang, Runtime: mv.Runtime, Year: mv.Year(), ReleaseDate: mv.ReleaseDate, PosterPath: mv.PosterPath, BackdropPath: mv.BackdropPath}, err
}

// ReleaseSearch is a search of Pick download, told step by step.
type ReleaseSearch struct {
	Season, Episode int
	Text            string // in place of the title
	AltTitle        string // one of the other titles
	Indexer         string // only this one
}

// InspectSearch is ManualSearch with what each indexer did. m may be a title
// that isn't in the library.
func (s *Service) InspectSearch(ctx context.Context, m store.Media, q ReleaseSearch) ([]IndexerSearch, []release.Scored) {
	m = s.withDetails(ctx, m)
	each := s.searchEach(ctx, s.manualQuery(m, q.Season, q.Episode, q.Text, q.AltTitle), q.Indexer, nil)
	var all []release.Release
	for _, e := range each {
		all = append(all, e.Releases...)
	}
	return each, s.evaluate(ctx, dedupe(all), m.ID, s.target(m, q.Season, q.Episode))
}

// MatchTitles are the names by which seer recognises releases of m: its own,
// and the other ones that no other title in the library has.
func (s *Service) MatchTitles(ctx context.Context, m store.Media) (own, other []string) {
	t := s.target(s.withDetails(ctx, m), 0, 0)
	return t.Titles, t.AltTitles
}

// Judge evaluates one release for m, as a search would.
func (s *Service) Judge(ctx context.Context, m store.Media, r release.Release, season, episode int) release.Scored {
	return s.evaluate(ctx, []release.Release{r}, m.ID, s.target(s.withDetails(ctx, m), season, episode))[0]
}

// TitlesFor are the titles in the library that a release could be of, going by
// its name.
func (s *Service) TitlesFor(ctx context.Context, r release.Release) ([]store.Media, error) {
	all, err := s.Store.ListMedia(ctx)
	if err != nil {
		return nil, err
	}
	p := s.Settings().Profile
	var out []store.Media
	for _, m := range all {
		// Without the check for other titles that has to read the library again.
		t := release.Target{Type: m.Type, Titles: []string{m.Title, m.OriginalTitle}, AltTitles: m.AltTitles, Year: m.Year}
		if !slices.Contains(release.Evaluate(r, t, p).Rejected, "title does not match") {
			out = append(out, m)
		}
	}
	return out, nil
}

// JellyfinTitle is a title as Jellyfin has it.
type JellyfinTitle struct {
	ID     string            `json:"id"`
	Type   string            `json:"type"` // movie or tv
	Name   string            `json:"name"`
	Year   int               `json:"year"`
	IDs    map[string]string `json:"providerIds"`
	Folder string            `json:"folder,omitempty"`
	Files  []JellyfinPath    `json:"files"`
}

// JellyfinPath is a file of Jellyfin, and whether seer can reach it.
type JellyfinPath struct {
	Season       int    `json:"season,omitempty"`
	Episode      int    `json:"episode,omitempty"`
	InJellyfin   string `json:"inJellyfin"`
	InSeer       string `json:"inSeer"`
	Reachable    bool   `json:"reachable"`
	Problem      string `json:"problem,omitempty"`
	Size         int64  `json:"size,omitempty"`
	ListedUnder  int64  `json:"listedUnderMediaId,omitempty"` // the title seer has the file under
	ListedTitle  string `json:"listedUnderTitle,omitempty"`
	NotInLibrary bool   `json:"notListedInSeer,omitempty"`
}

// InspectJellyfin finds a title in Jellyfin by its TMDB id and by its name,
// which can differ, with its files. Without a type it looks for movies and
// series, or only for series when a season is given. season limits the files of
// a series.
func (s *Service) InspectJellyfin(ctx context.Context, typ string, tmdbID int64, name string, season int) ([]JellyfinTitle, error) {
	j := s.Jellyfin()
	if !j.Configured() {
		return nil, errors.New("jellyfin is not configured")
	}
	if typ == "" && season > 0 {
		typ = "tv"
	}
	if typ == "" {
		movies, err := s.inspectJellyfin(ctx, j, "movie", tmdbID, name, season)
		if err != nil {
			return nil, err
		}
		series, err := s.inspectJellyfin(ctx, j, "tv", tmdbID, name, season)
		return append(movies, series...), err
	}
	return s.inspectJellyfin(ctx, j, typ, tmdbID, name, season)
}

func (s *Service) inspectJellyfin(ctx context.Context, j *jellyfin.Client, typ string, tmdbID int64, name string, season int) ([]JellyfinTitle, error) {
	var found []jellyfin.Item
	add := func(id int64, name string) error {
		items, err := j.Find(ctx, typ, id, name)
		for _, it := range items {
			if !slices.ContainsFunc(found, func(o jellyfin.Item) bool { return o.ID == it.ID }) {
				found = append(found, it)
			}
		}
		return err
	}
	if tmdbID > 0 {
		if err := add(tmdbID, ""); err != nil {
			return nil, err
		}
	}
	if name != "" {
		if err := add(0, name); err != nil {
			return nil, err
		}
	}
	owners, err := s.Store.FileOwners(ctx)
	if err != nil {
		return nil, err
	}
	out := []JellyfinTitle{}
	for _, it := range found[:min(len(found), 10)] {
		t := JellyfinTitle{ID: it.ID, Type: typ, Name: it.Name, Year: it.ProductionYear, IDs: it.ProviderIDs, Files: []JellyfinPath{}}
		if typ != "tv" {
			for _, p := range it.Paths() {
				t.Files = append(t.Files, s.jellyfinPath(ctx, p, owners))
			}
			out = append(out, t)
			continue
		}
		t.Folder = it.Path
		eps, err := j.EpisodesOf(ctx, it.ID)
		if err != nil {
			return nil, err
		}
		for _, e := range eps {
			if season > 0 && e.ParentIndexNumber != season {
				continue
			}
			for _, p := range e.Paths() {
				f := s.jellyfinPath(ctx, p, owners)
				f.Season, f.Episode = e.ParentIndexNumber, e.IndexNumber
				t.Files = append(t.Files, f)
			}
		}
		out = append(out, t)
	}
	return out, nil
}

func (s *Service) jellyfinPath(ctx context.Context, p string, owners map[string]int64) JellyfinPath {
	out := JellyfinPath{InJellyfin: p, InSeer: filepath.Clean(s.Settings().Paths.JellyfinMap.Back().Apply(p))}
	if fi, err := os.Stat(out.InSeer); err != nil {
		out.Problem = err.Error()
	} else if !fi.Mode().IsRegular() {
		out.Problem = "not a file"
	} else {
		out.Reachable, out.Size = true, fi.Size()
	}
	if owner := owners[out.InSeer]; owner == 0 {
		out.NotInLibrary = true
	} else if m, err := s.Store.Media(ctx, owner); err == nil {
		out.ListedUnder, out.ListedTitle = m.ID, titleYear(m.Title, m.Year)
	}
	return out
}

// DiskEntry is a file or folder as seer sees it.
type DiskEntry struct {
	Name     string    `json:"name"`
	Folder   bool      `json:"folder,omitempty"`
	Size     int64     `json:"size,omitempty"`
	Links    uint64    `json:"links,omitempty"` // names of this file on the disk: 2 or more is a hardlink
	Modified time.Time `json:"modified"`
}

// mediaRoots are the library and download folders, as seer sees them.
func (s *Service) mediaRoots(ctx context.Context) []string {
	st := s.Settings()
	list := []string{st.Paths.MoviesLibrary, st.Paths.TVLibrary, st.Paths.DownloadMap.Apply(st.Paths.MoviesSavePath), st.Paths.DownloadMap.Apply(st.Paths.TVSavePath)}
	if c, ok := s.Torrent().(interface {
		CategoryPaths(context.Context) (map[string]string, string, error)
	}); ok {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if paths, _, err := c.CategoryPaths(ctx); err == nil {
			for _, name := range []string{st.QBittorrent.MovieCategory, st.QBittorrent.TVCategory} {
				list = append(list, st.Paths.DownloadMap.Apply(paths[name]))
			}
		}
	}
	var out []string
	for _, r := range list {
		// Of a disk that is all media, that would be everything.
		if r = filepath.Clean(r); filepath.IsAbs(r) && r != "/" && !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out
}

// LookOnDisk lists a folder, or tells about one file, in the library or
// download folders. Links that lead out of those aren't followed. Without a
// path it only returns these folders.
func (s *Service) LookOnDisk(ctx context.Context, path string) (roots []string, entries []DiskEntry, err error) {
	roots = s.mediaRoots(ctx)
	if path == "" {
		return roots, nil, nil
	}
	path = filepath.Clean(path)
	inside := func(p string, roots []string) bool {
		return slices.ContainsFunc(roots, func(r string) bool { return p == r || below(r, p) })
	}
	if !inside(path, roots) {
		return roots, nil, badInput(fmt.Sprintf("only the library and download folders can be looked at: %s", strings.Join(roots, ", ")))
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return roots, nil, err
	}
	var realRoots []string
	for _, r := range roots {
		if r, err := filepath.EvalSymlinks(r); err == nil {
			realRoots = append(realRoots, r)
		}
	}
	if !inside(real, realRoots) {
		return roots, nil, badInput("this is a link to somewhere else")
	}
	fi, err := os.Stat(real)
	if err != nil {
		return roots, nil, err
	}
	if !fi.IsDir() {
		return roots, []DiskEntry{diskEntry(fi)}, nil
	}
	list, err := os.ReadDir(real)
	if err != nil {
		return roots, nil, err
	}
	entries = []DiskEntry{}
	for _, e := range list {
		if fi, err := e.Info(); err == nil {
			entries = append(entries, diskEntry(fi))
		}
	}
	return roots, entries, nil
}

func diskEntry(fi os.FileInfo) DiskEntry {
	e := DiskEntry{Name: fi.Name(), Folder: fi.IsDir(), Modified: fi.ModTime().UTC()}
	if !e.Folder {
		e.Size = fi.Size()
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			e.Links = uint64(st.Nlink)
		}
	}
	return e
}
