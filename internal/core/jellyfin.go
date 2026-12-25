package core

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/HJSielcken/seer/internal/jellyfin"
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
		if id == 0 || s.Gone(it.Paths()) {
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
	episodes, err := j.Items(ctx, "Episode")
	if err != nil {
		return matched, err
	}
	// Jellyfin lists what was deleted until it looks at the folder again.
	deleted := map[string]bool{} // jellyfin series id -> none of its episodes is left
	episodes = slices.DeleteFunc(episodes, func(it jellyfin.Item) bool {
		gone := s.Gone(it.Paths())
		before, seen := deleted[it.SeriesID]
		deleted[it.SeriesID] = gone && (before || !seen)
		return gone
	})
	seriesMedia := map[string]int64{} // jellyfin series id -> media id
	for _, it := range series {
		id, _ := strconv.ParseInt(it.Provider("Tmdb"), 10, 64)
		if id == 0 || deleted[it.ID] || s.Gone(it.Paths()) {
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

// Gone tells whether files that Jellyfin lists were deleted: Jellyfin only
// notices that a while later. What seer can't look at counts as still there.
func (s *Service) Gone(paths []string) bool {
	back := s.Settings().Paths.JellyfinMap.Back()
	for _, p := range paths {
		p = filepath.Clean(back.Apply(p))
		root := s.libraryRoot(p)
		if root == "" {
			return false
		}
		if _, err := os.Stat(p); !errors.Is(err, fs.ErrNotExist) {
			return false
		}
		if _, err := os.Stat(root); err != nil {
			return false
		}
	}
	return len(paths) > 0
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

// JellyfinFile is a movie file that Jellyfin has, while the movie has none in
// seer.
type JellyfinFile struct {
	Path string `json:"path"` // as seer should see it
	// The file as it is listed in seer, under another title.
	ID      int64  `json:"id"`
	Size    int64  `json:"size"`
	TMDBID  int64  `json:"tmdbId"`
	MediaID int64  `json:"mediaId"` // 0 when seer can't reach the file
	Title   string `json:"title"`
	Year    int    `json:"year"`
	Only    bool   `json:"only"` // that title has no other file
}

// jellyfinFile looks up where Jellyfin has a movie that seer has no file of.
// One that seer can reach and nothing else has is added; then it is nil.
func (s *Service) jellyfinFile(ctx context.Context, m store.Media) *JellyfinFile {
	j := s.Jellyfin()
	if m.Type != "movie" || m.JellyfinID == "" || !j.Configured() {
		return nil
	}
	paths, err := j.ItemPaths(ctx, m.JellyfinID)
	if err != nil || len(paths) == 0 {
		s.Log.Warn("manage files: jellyfin has no path", "title", m.Title, "err", err)
		return nil
	}
	owners, err := s.Store.FileOwners(ctx)
	if err != nil {
		return nil
	}
	if err := s.addFound(ctx, store.File{MediaID: m.ID}, paths, owners); err != nil {
		s.Log.Warn("manage files", "err", err)
		return nil
	}
	back := s.Settings().Paths.JellyfinMap.Back()
	out := &JellyfinFile{Path: filepath.Clean(back.Apply(paths[0]))}
	for _, p := range paths {
		p = filepath.Clean(back.Apply(p))
		switch owner := owners[p]; owner {
		case 0:
			continue
		case m.ID:
			return nil
		default:
			o, err := s.Store.Media(ctx, owner)
			if err != nil {
				continue
			}
			files, err := s.Store.Files(ctx, owner)
			if err != nil {
				continue
			}
			for _, f := range files {
				if f.Path == p {
					out = &JellyfinFile{Path: p, ID: f.ID, Size: f.Size, MediaID: o.ID, TMDBID: o.TMDBID, Title: o.Title, Year: o.Year, Only: len(files) == 1}
				}
			}
		}
	}
	return out
}
