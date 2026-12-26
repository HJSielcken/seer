package core

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/qbit"
	"github.com/HJSielcken/seer/internal/store"
)

var errNoLink = errors.New("the downloads and the library are on different filesystems")

// inContent is the path of a file of a torrent within the folder of its
// download.
func inContent(d store.Download, name string) string {
	return strings.TrimPrefix(name, path.Base(filepath.ToSlash(d.ContentPath))+"/")
}

// hasFile reports whether names, as qBittorrent has them, include a file in the
// folder of a download.
func hasFile(d store.Download, names []string, rel string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return inContent(d, n) == filepath.ToSlash(rel) })
}

// oneByOne has a season in one torrent come in from its first episode on, and
// puts each episode in the library as soon as it is complete. Files that
// replace others wait for the whole torrent.
func (s *Service) oneByOne(ctx context.Context, d *store.Download, t qbit.Torrent, warn bool) {
	files, err := s.DownloadFiles(ctx, *d)
	if err != nil {
		return // the next poll tries again
	}
	var episodes, subs []TorrentFile
	for _, f := range files {
		switch {
		case f.Priority == 0:
		case len(f.Episodes) > 0:
			episodes = append(episodes, f)
		case strings.EqualFold(filepath.Ext(f.Name), ".srt"):
			subs = append(subs, f)
		}
	}
	if len(episodes) < 2 {
		return
	}
	slices.SortStableFunc(episodes, func(a, b TorrentFile) int { return a.Episodes[0] - b.Episodes[0] })
	s.inOrder(ctx, *d, episodes, subs)
	if d.Upgrade || strings.HasPrefix(t.State, "checking") || t.State == "moving" {
		return
	}
	// Subtitles are small and come first, so an episode has them from the start.
	if slices.ContainsFunc(subs, func(f TorrentFile) bool { return f.Progress < 1 }) {
		return
	}
	s.importArrived(ctx, d, episodes, warn)
}

// inOrder gives the subtitles and the first episode that isn't complete the
// highest priority, and the one after it the next. It only ever raises one, so
// what somebody chose in qBittorrent stays.
func (s *Service) inOrder(ctx context.Context, d store.Download, episodes, subs []TorrentFile) {
	want := map[int][]int{}
	raise := func(f TorrentFile, priority int) {
		if f.Priority < priority {
			want[priority] = append(want[priority], f.at)
		}
	}
	for _, f := range subs {
		if f.Progress < 1 {
			raise(f, qbit.PriorityMax)
		}
	}
	next := []int{qbit.PriorityMax, qbit.PriorityHigh}
	for _, f := range episodes {
		if f.Progress < 1 && len(next) > 0 {
			raise(f, next[0])
			next = next[1:]
		}
	}
	for priority, ids := range want {
		if err := s.Torrent().SetFilePriority(ctx, d.QbitID(), priority, ids...); err != nil {
			s.Log.Debug("set the order of episodes", "release", d.Title, "err", err)
		}
	}
}

// importArrived puts the complete episodes in the library that aren't there yet.
func (s *Service) importArrived(ctx context.Context, d *store.Download, episodes []TorrentFile, warn bool) {
	root := s.Settings().Paths.DownloadMap.Apply(d.ContentPath)
	if root == "" {
		return
	}
	known, err := s.Store.Episodes(ctx, d.MediaID)
	if err != nil {
		return
	}
	var ready []string
	var numbers []int
	for _, f := range episodes {
		if f.Progress < 1 || f.Ready || !slices.ContainsFunc(known, func(e store.Episode) bool { return e.Season == *d.Season && e.Episode == f.Episodes[0] }) {
			continue
		}
		// qBittorrent may still have to give it its own name.
		if fi, err := os.Stat(filepath.Join(root, filepath.FromSlash(inContent(*d, f.Name)))); err != nil || fi.Size() != f.Size {
			continue
		}
		ready, numbers = append(ready, f.Name), append(numbers, f.Episodes...)
	}
	if len(ready) == 0 {
		return
	}
	start := time.Now()
	paths, err := s.importFiles(ctx, *d, ready)
	if err != nil {
		// It isn't lost: the whole torrent is imported at the end.
		if warn {
			s.Log.Warn("episodes wait for the rest of the season", "release", d.Title, "episodes", numbers, "err", err)
		}
		return
	}
	d.Arrived = append(d.Arrived, ready...)
	s.Log.Info("imported episodes while the rest downloads", "release", d.Title, "episodes", numbers, "files", len(paths), "seconds", inSeconds(time.Since(start)))
	s.showInJellyfin(ctx, *d, paths)
	s.kickSubtitles()
}

// takeBack removes the episodes of a running download from the library of the
// title it turns out not to be for. They are links, so the download has them
// still and brings them to the right title.
func (s *Service) takeBack(ctx context.Context, m store.Media, d store.Download) error {
	if len(d.Arrived) == 0 {
		return nil
	}
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	files, err := s.Store.Files(ctx, m.ID)
	if err != nil {
		return err
	}
	eps, err := s.Store.Episodes(ctx, m.ID)
	if err != nil {
		return err
	}
	known := map[EpisodeKey]bool{}
	for _, e := range eps {
		known[EpisodeKey{e.Season, e.Episode}] = true
	}
	var all, back []ManagedFile
	for _, f := range files {
		mf := ManagedFile{ID: f.ID, Path: f.Path, Episodes: fileEpisodes(f, known), Extras: extrasOf(f.Path)}
		all = append(all, mf)
		if f.DownloadID != nil && *f.DownloadID == d.ID {
			back = append(back, mf)
		}
	}
	gone := map[int64]bool{}
	var dirs []string
	for _, f := range back {
		if err := s.deleteFile(f); err != nil {
			return err
		}
		gone[f.ID] = true
		if err := s.forgetFile(ctx, m, f, all, gone); err != nil {
			return err
		}
		if dir := filepath.Dir(f.Path); !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	for _, dir := range dirs {
		s.cleanFolder(dir)
	}
	if len(dirs) > 0 {
		go s.jellyfinChanged(dirs)
	}
	return nil
}
