package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

// CurrentFiles lists the files on disk that a release for a movie, a season
// (episode 0) or an episode can replace, or stand beside as another version.
func (s *Service) CurrentFiles(ctx context.Context, m store.Media, season, episode int) ([]store.File, error) {
	files, err := s.Store.Files(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	known := map[EpisodeKey]bool{}
	if m.Type == "tv" {
		eps, err := s.Store.Episodes(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		for _, e := range eps {
			known[EpisodeKey{e.Season, e.Episode}] = true
		}
	}
	return slices.DeleteFunc(files, func(f store.File) bool {
		if m.Type == "tv" && !slices.ContainsFunc(fileEpisodes(f, known), func(k EpisodeKey) bool {
			return k.Season == season && (episode == 0 || k.Episode == episode)
		}) {
			return true
		}
		_, err := os.Stat(f.Path)
		return err != nil
	}), nil
}

// otherVersions are the files on disk of a title that a download doesn't
// replace, so its own come beside them.
func otherVersions(files []store.File, d store.Download) []store.File {
	return slices.DeleteFunc(slices.Clone(files), func(f store.File) bool {
		_, err := os.Stat(f.Path)
		return err != nil || f.DownloadID != nil && *f.DownloadID == d.ID
	})
}

// movieTarget is where the video of a movie goes. Jellyfin shows the files in
// a folder as versions of one movie only when each is named after the folder,
// as in "Heat (1995)/Heat (1995) - WEBDL-1080p.mkv". So with other versions a
// release name goes behind that too, and the ones already there follow.
func (s *Service) movieTarget(ctx context.Context, m store.Media, d store.Download, video string, others []store.File) string {
	st := s.Settings()
	dir, ext := filepath.Join(st.Paths.MoviesLibrary, MovieFolder(m)), strings.ToLower(filepath.Ext(video))
	for _, f := range others {
		if at := filepath.Dir(f.Path); filepath.Dir(at) == filepath.Clean(st.Paths.MoviesLibrary) {
			dir = at
			break
		}
	}
	for i, f := range others {
		if filepath.Dir(f.Path) != dir {
			continue
		}
		if to := filepath.Join(dir, versionName(filepath.Base(dir), trimExt(filepath.Base(f.Path)))+filepath.Ext(f.Path)); to != f.Path {
			if err := s.renameFile(ctx, f, to); err != nil {
				s.Log.Warn("could not rename a version, so Jellyfin may show it as another movie", "file", f.Path, "err", err)
				continue
			}
			others[i].Path = to
		}
	}
	in := release.Parse(d.Title)
	if st.Import.RenameFiles {
		return freePath(dir, versionName(filepath.Base(dir), QualityFull(in)), ext, in, d, others)
	}
	if len(others) == 0 {
		return filepath.Join(dir, filepath.Base(video))
	}
	return filepath.Join(dir, versionName(filepath.Base(dir), trimExt(filepath.Base(video)))+filepath.Ext(video))
}

// versionName puts the name of a movie's folder and " - " before what tells
// its versions apart.
func versionName(folder, label string) string {
	if label == folder || strings.HasPrefix(label, folder+" - ") {
		return label
	}
	if label = strings.TrimLeft(strings.TrimPrefix(label, folder), " -_."); label == "" {
		return folder
	}
	return folder + " - " + label
}

// freePath names a file so that it doesn't take the place of another version
// with the same quality.
func freePath(dir, base, ext string, in release.Info, d store.Download, others []store.File) string {
	taken := func(p string) bool {
		return slices.ContainsFunc(others, func(f store.File) bool { return trimExt(f.Path) == trimExt(p) && f.Release != d.Title })
	}
	p := filepath.Join(dir, base+ext)
	if in.Group != "" && taken(p) {
		base += " " + strings.ToUpper(in.Group)
		p = filepath.Join(dir, base+ext)
	}
	for n := 2; taken(p); n++ {
		p = filepath.Join(dir, fmt.Sprintf("%s %d%s", base, n, ext))
	}
	return p
}

// renameFile gives a video in the library another name in the same folder, and
// its subtitles and metadata with it.
func (s *Service) renameFile(ctx context.Context, f store.File, to string) error {
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	from, base := trimExt(f.Path), trimExt(to)
	moves := [][2]string{{f.Path, to}}
	for _, x := range extrasOf(f.Path) {
		moves = append(moves, [2]string{x.Path, base + strings.TrimPrefix(x.Path, from)})
	}
	for _, mv := range moves {
		if _, err := os.Lstat(mv[1]); err == nil {
			return fmt.Errorf("%s exists already", mv[1])
		}
	}
	back := func(n int) {
		for _, mv := range moves[:n] {
			_ = os.Rename(mv[1], mv[0])
		}
	}
	for i, mv := range moves {
		if err := os.Rename(mv[0], mv[1]); err != nil {
			back(i)
			return err
		}
	}
	if err := s.Store.RenameFile(ctx, f.ID, moves); err != nil {
		back(len(moves))
		return err
	}
	s.Log.Info("renamed file, so Jellyfin sees one movie", "old", f.Path, "new", to)
	return nil
}
