package core

import (
	"context"
	"errors"
	"strconv"

	"github.com/HJSielcken/seer/internal/store"
)

// SyncJellyfin marks what Jellyfin already has. Items that seer does not
// know yet are added to the library unmonitored, so a request for something
// you own shows up as available. It returns the number of matched items.
func (s *Service) SyncJellyfin(ctx context.Context) (int, error) {
	j := s.Jellyfin()
	if !j.Configured() {
		return 0, errors.New("jellyfin is not configured")
	}
	matched := 0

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
	}
	return matched, nil
}
