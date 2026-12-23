package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

// SyncJellyfin marks what Jellyfin already has. Items that seer does not
// know yet are added to the library unmonitored, so a request for something
// you own shows up as available. Files seer didn't know are added too, so they
// can be managed. It returns the number of matched items.
func (s *Service) SyncJellyfin(ctx context.Context) (int, error) {
	j := s.Jellyfin()
	if !j.Configured() {
		return 0, errors.New("jellyfin is not configured")
	}
	matched := 0
	owners, err := s.Store.FileOwners(ctx)
	if err != nil {
		return 0, err
	}

	movies, err := j.Items(ctx, "Movie")
	if err != nil {
		return 0, err
	}
	for _, it := range movies {
		id, _ := strconv.ParseInt(it.Provider("Tmdb"), 10, 64)
		if id == 0 {
			continue
		}
		m, err := s.Store.MediaByTMDB(ctx, "movie", id)
		if errors.Is(err, store.ErrNotFound) {
			mv, err := s.TMDB().Movie(ctx, id)
			if err != nil {
				s.Log.Warn("jellyfin import: tmdb lookup", "title", it.Name, "err", err)
				continue
			}
			m = store.Media{Type: "movie", TMDBID: id, IMDBID: mv.IMDBID, Title: mv.Title, OriginalTitle: mv.OriginalTitle, OriginalLanguage: mv.OriginalLang, Runtime: mv.Runtime,
				Year: mv.Year(), Overview: mv.Overview, PosterPath: mv.PosterPath, BackdropPath: mv.BackdropPath,
				ReleaseDate: mv.ReleaseDate, Monitored: false, HasFile: true, JellyfinID: it.ID}
			if err := s.Store.UpsertMedia(ctx, &m); err != nil {
				return matched, err
			}
		} else if err != nil {
			return matched, err
		}
		if err := s.Store.SetMediaFile(ctx, m.ID, true, it.ID); err != nil {
			return matched, err
		}
		if err := s.addFound(ctx, store.File{MediaID: m.ID}, it.Paths(), owners); err != nil {
			return matched, err
		}
		matched++
	}

	series, err := j.Items(ctx, "Series")
	if err != nil {
		return matched, err
	}
	seriesMedia := map[string]int64{} // jellyfin series id -> media id
	for _, it := range series {
		id, _ := strconv.ParseInt(it.Provider("Tmdb"), 10, 64)
		if id == 0 {
			continue
		}
		m, err := s.Store.MediaByTMDB(ctx, "tv", id)
		if errors.Is(err, store.ErrNotFound) {
			m, _, err = s.refreshShow(ctx, id)
			if err != nil {
				s.Log.Warn("jellyfin import: tmdb lookup", "title", it.Name, "err", err)
				continue
			}
		} else if err != nil {
			return matched, err
		}
		if err := s.Store.SetMediaFile(ctx, m.ID, false, it.ID); err != nil {
			return matched, err
		}
		seriesMedia[it.ID] = m.ID
		matched++
	}

	episodes, err := j.Items(ctx, "Episode")
	if err != nil {
		return matched, err
	}
	for _, it := range episodes {
		mid, ok := seriesMedia[it.SeriesID]
		if !ok || it.IndexNumber == 0 {
			continue
		}
		last := max(it.IndexNumberEnd, it.IndexNumber)
		for e := it.IndexNumber; e <= last; e++ {
			if err := s.Store.SetEpisodeFile(ctx, mid, it.ParentIndexNumber, e, true); err != nil {
				return matched, err
			}
		}
		sn, ep := it.ParentIndexNumber, it.IndexNumber
		if err := s.addFound(ctx, store.File{MediaID: mid, Season: &sn, Episode: &ep}, it.Paths(), owners); err != nil {
			return matched, err
		}
	}
	return matched, nil
}

// addFound records files that seer knows only from Jellyfin, when it can reach
// them. One that belongs to a title already stays there, also when Jellyfin
// has it under another.
func (s *Service) addFound(ctx context.Context, f store.File, paths []string, owners map[string]int64) error {
	back := s.Settings().Paths.JellyfinMap.Back()
	for _, p := range paths {
		p = filepath.Clean(back.Apply(p))
		if owners[p] != 0 || !videoExts[strings.ToLower(filepath.Ext(p))] {
			continue
		}
		fi, err := os.Stat(p)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		f := f
		f.Path, f.Size, f.Release = p, fi.Size(), trimExt(filepath.Base(p))
		f.Resolution = release.Parse(f.Release).Resolution
		if err := s.Store.AddFoundFile(ctx, f); err != nil {
			return err
		}
		owners[p] = f.MediaID
	}
	return nil
}

// Elsewhere is the title that has a file in seer which Jellyfin has under
// another.
type Elsewhere struct {
	MediaID int64  `json:"mediaId"`
	Title   string `json:"title"`
	Year    int    `json:"year"`
}

// elsewhere looks for the file of a movie that Jellyfin has and seer doesn't,
// or nil.
func (s *Service) elsewhere(ctx context.Context, m store.Media) *Elsewhere {
	j := s.Jellyfin()
	if m.Type != "movie" || m.JellyfinID == "" || !j.Configured() {
		return nil
	}
	paths, err := j.ItemPaths(ctx, m.JellyfinID)
	if err != nil {
		s.Log.Warn("manage files: jellyfin", "err", err)
		return nil
	}
	owners, err := s.Store.FileOwners(ctx)
	if err != nil {
		return nil
	}
	back := s.Settings().Paths.JellyfinMap.Back()
	for _, p := range paths {
		if o, err := s.Store.Media(ctx, owners[filepath.Clean(back.Apply(p))]); err == nil {
			return &Elsewhere{o.ID, o.Title, o.Year}
		}
	}
	return nil
}
