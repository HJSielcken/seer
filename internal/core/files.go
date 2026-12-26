package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/qbit"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

// EpisodeKey names an episode of a series.
type EpisodeKey struct {
	Season  int `json:"season"`
	Episode int `json:"episode"`
}

// ExtraFile belongs to a video and is deleted with it, like a subtitle.
type ExtraFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// ManagedFile is a library file with everything deleting it involves.
type ManagedFile struct {
	ID       int64        `json:"id"`
	Path     string       `json:"path"`
	Release  string       `json:"release"`
	Size     int64        `json:"size"`
	Episodes []EpisodeKey `json:"episodes"` // more than one for a double episode
	Extras   []ExtraFile  `json:"extras"`
	Missing  bool         `json:"missing"` // no longer on disk

	info os.FileInfo
}

// ManagedTorrent is a torrent in qBittorrent that holds library files. They
// are hardlinks, so the disk space is only freed when the torrent goes too.
type ManagedTorrent struct {
	Name    string  `json:"name"`
	Size    int64   `json:"size"`
	FileIDs []int64 `json:"fileIds"`
	// Shared means the torrent holds more than these files (or seer can't
	// tell), so it always stays.
	Shared bool `json:"shared"`

	hash string
	ids  []string // every hash it is known by
}

// ManagedFiles is what the Manage files dialog shows.
type ManagedFiles struct {
	Files []ManagedFile `json:"files"`
	// Unknown are episodes that are in Jellyfin or Sonarr, but whose file
	// seer never found.
	Unknown      []EpisodeKey     `json:"unknown"`
	Torrents     []ManagedTorrent `json:"torrents"`
	TorrentError string           `json:"torrentError,omitempty"`
	// Jellyfin is set when Jellyfin has a file for this movie that isn't here:
	// it is listed under another title, or seer can't reach it.
	Jellyfin *JellyfinFile `json:"jellyfin,omitempty"`
}

// DeleteFiles says what to delete.
type DeleteFiles struct {
	Files []int64 `json:"files"`
	// StopSeasons are unmonitored as a whole, not only the deleted episodes.
	StopSeasons []int `json:"stopSeasons"`
	// RemoveTitle also takes the title out of seer.
	RemoveTitle bool `json:"removeTitle"`
}

// DeletedFiles is the outcome of DeleteFiles.
type DeletedFiles struct {
	Deleted  int      `json:"deleted"`
	Torrents int      `json:"torrents"`
	Removed  bool     `json:"removed"` // the title is gone from seer
	Problems []string `json:"problems"`
}

// ErrFilesChanged means the request names files seer no longer has.
var ErrFilesChanged = errors.New("these files have changed. Open Manage files again")

var subtitleExts = map[string]bool{".srt": true, ".ass": true, ".ssa": true, ".sub": true, ".idx": true, ".vtt": true,
	".sup": true, ".smi": true}

var artworkExts = map[string]bool{".nfo": true, ".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".tbn": true}

func trimExt(name string) string { return strings.TrimSuffix(name, filepath.Ext(name)) }

// extrasOf finds the subtitles and metadata named after a video.
func extrasOf(video string) []ExtraFile {
	out := []ExtraFile{}
	dir, name := filepath.Split(video)
	base := trimExt(name)
	entries, err := os.ReadDir(filepath.Clean(dir))
	if err != nil {
		return out
	}
	var others []string // other videos whose name starts the same
	for _, e := range entries {
		if n := e.Name(); n != name && videoExts[strings.ToLower(filepath.Ext(n))] && strings.HasPrefix(trimExt(n), base) {
			others = append(others, trimExt(n))
		}
	}
	for _, e := range entries {
		n := e.Name()
		ext := strings.ToLower(filepath.Ext(n))
		isSub := subtitleExts[ext] && strings.HasPrefix(n, base+".")
		isMeta := n == base+".nfo" || n == base+"-thumb.jpg"
		if !e.Type().IsRegular() || !isSub && !isMeta {
			continue
		}
		if slices.ContainsFunc(others, func(o string) bool { return strings.HasPrefix(n, o+".") || strings.HasPrefix(n, o+"-") }) {
			continue
		}
		x := ExtraFile{Path: filepath.Join(dir, n)}
		if fi, err := e.Info(); err == nil {
			x.Size = fi.Size()
		}
		out = append(out, x)
	}
	return out
}

// fileEpisodes lists the episodes in a file. seer stores a double episode
// under its first one; the name tells the rest.
func fileEpisodes(f store.File, known map[EpisodeKey]bool) []EpisodeKey {
	if f.Season == nil || f.Episode == nil {
		return []EpisodeKey{}
	}
	out := []EpisodeKey{{*f.Season, *f.Episode}}
	in := release.Parse(filepath.Base(f.Path))
	if len(in.Seasons) != 1 || in.Seasons[0] != *f.Season || !slices.Contains(in.Episodes, *f.Episode) {
		return out
	}
	for _, ep := range in.Episodes {
		if k := (EpisodeKey{*f.Season, ep}); known[k] && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// TitleFile is a file on the page of a title, with every episode in it.
type TitleFile struct {
	store.File
	Episodes []EpisodeKey `json:"episodes"`
}

// TitleFiles tells which of a title's episodes are in its files.
func TitleFiles(files []store.File, eps []store.Episode) []TitleFile {
	known := map[EpisodeKey]bool{}
	for _, e := range eps {
		known[EpisodeKey{e.Season, e.Episode}] = true
	}
	out := make([]TitleFile, 0, len(files))
	for _, f := range files {
		out = append(out, TitleFile{f, fileEpisodes(f, known)})
	}
	return out
}

// ManagedFiles lists the files of a title and what hangs on them.
func (s *Service) ManagedFiles(ctx context.Context, mediaID int64) (ManagedFiles, error) {
	out := ManagedFiles{Files: []ManagedFile{}, Unknown: []EpisodeKey{}, Torrents: []ManagedTorrent{}}
	m, err := s.Store.Media(ctx, mediaID)
	if err != nil {
		return out, err
	}
	files, err := s.Store.Files(ctx, mediaID)
	if err == nil && len(files) == 0 && m.HasFile {
		out.Jellyfin = s.jellyfinFile(ctx, m)
		files, err = s.Store.Files(ctx, mediaID)
	}
	if err != nil {
		return out, err
	}
	eps, err := s.Store.Episodes(ctx, mediaID)
	if err != nil {
		return out, err
	}
	known := map[EpisodeKey]bool{}
	for _, e := range eps {
		known[EpisodeKey{e.Season, e.Episode}] = true
	}
	covered := map[EpisodeKey]bool{}
	for _, f := range files {
		mf := ManagedFile{ID: f.ID, Path: f.Path, Release: f.Release, Size: f.Size, Episodes: fileEpisodes(f, known), Extras: extrasOf(f.Path)}
		if fi, err := os.Stat(f.Path); err == nil {
			mf.info, mf.Size = fi, fi.Size()
		} else {
			mf.Missing = errors.Is(err, fs.ErrNotExist)
		}
		for _, k := range mf.Episodes {
			covered[k] = true
		}
		out.Files = append(out.Files, mf)
	}
	for _, e := range eps {
		if k := (EpisodeKey{e.Season, e.Episode}); e.HasFile && !covered[k] {
			out.Unknown = append(out.Unknown, k)
		}
	}
	if len(out.Files) > 0 {
		out.Torrents, err = s.torrentsOf(ctx, mediaID, files, out.Files)
		if err != nil {
			s.Log.Warn("manage files: qbittorrent", "err", err)
			out.Torrents, out.TorrentError = []ManagedTorrent{}, err.Error()
		}
	}
	return out, nil
}

// torrentsOf finds the torrents that hold the given files: by hardlink,
// which also finds torrents seer did not add, or else by seer's own record.
func (s *Service) torrentsOf(ctx context.Context, mediaID int64, files []store.File, managed []ManagedFile) ([]ManagedTorrent, error) {
	ts, err := s.Torrent().Torrents(ctx, "")
	if err != nil {
		return nil, err
	}
	dls, err := s.Store.Downloads(ctx, mediaID)
	if err != nil {
		return nil, err
	}
	hashOf := map[int64]string{}
	for _, d := range dls {
		hashOf[d.ID] = strings.ToLower(d.QbitID())
	}
	downloadMap := s.Settings().Paths.DownloadMap
	out := []ManagedTorrent{}
	for _, t := range ts {
		mt := ManagedTorrent{Name: t.Name, Size: t.Size, FileIDs: []int64{}, hash: t.Hash}
		for h := range qbit.Index([]qbit.Torrent{t}) {
			mt.ids = append(mt.ids, h)
		}
		// In a torrent seer added for this title, a video that is not in the
		// library is an episode deleted before, or one that was never used.
		own := slices.ContainsFunc(dls, func(d store.Download) bool { return slices.Contains(mt.ids, strings.ToLower(d.QbitID())) })
		if src := downloadMap.Apply(t.ContentPath); src != "" {
			videos, _, err := collect(src)
			mt.Shared = err != nil // there may be more in it
			for _, v := range videos {
				vi, err := os.Stat(v.path)
				i := slices.IndexFunc(managed, func(f ManagedFile) bool { return err == nil && f.info != nil && os.SameFile(vi, f.info) })
				if i < 0 {
					mt.Shared = mt.Shared || !own
				} else if !slices.Contains(mt.FileIDs, managed[i].ID) {
					mt.FileIDs = append(mt.FileIDs, managed[i].ID)
				}
			}
		}
		// A season that still downloads has more to come than what is here.
		mt.Shared = mt.Shared || slices.ContainsFunc(dls, func(d store.Download) bool {
			return (d.Status == store.DownloadQueued || d.Status == store.DownloadDownloading) && slices.Contains(mt.ids, strings.ToLower(d.QbitID()))
		})
		if len(mt.FileIDs) == 0 {
			// Copied instead of hardlinked, or a folder seer can't read.
			for _, f := range files {
				if f.DownloadID != nil && slices.Contains(mt.ids, hashOf[*f.DownloadID]) {
					mt.FileIDs, mt.Shared = append(mt.FileIDs, f.ID), true
				}
			}
		}
		if len(mt.FileIDs) > 0 {
			out = append(out, mt)
		}
	}
	return out, nil
}

// DeleteFiles deletes library files with their subtitles, and the torrents
// that hold nothing else. What is gone is no longer monitored, so it is not
// downloaded again.
func (s *Service) DeleteFiles(ctx context.Context, mediaID int64, req DeleteFiles, by string) (DeletedFiles, error) {
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	res := DeletedFiles{Problems: []string{}}
	m, err := s.Store.Media(ctx, mediaID)
	if err != nil {
		return res, err
	}
	plan, err := s.ManagedFiles(ctx, mediaID)
	if err != nil {
		return res, err
	}
	for _, id := range req.Files {
		if !slices.ContainsFunc(plan.Files, func(f ManagedFile) bool { return f.ID == id }) {
			return res, ErrFilesChanged
		}
	}
	// From here on it finishes, also when the browser goes away.
	ctx = context.WithoutCancel(ctx)

	gone := map[int64]bool{}
	var episodes []EpisodeKey
	var dirs []string
	for _, f := range plan.Files {
		if !slices.Contains(req.Files, f.ID) {
			continue
		}
		if err := s.deleteFile(f); err != nil {
			s.Log.Warn("delete file", "file", f.Path, "err", err)
			res.Problems = append(res.Problems, filepath.Base(f.Path)+" was not deleted: "+Sentence(err.Error()))
			continue
		}
		s.Log.Info("deleted file", "file", f.Path, "by", by)
		gone[f.ID] = true
		res.Deleted++
		episodes = append(episodes, f.Episodes...)
		if d := filepath.Dir(f.Path); !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
		if err := s.forgetFile(ctx, m, f, plan.Files, gone); err != nil {
			return res, err
		}
	}
	if m.Type == "tv" && res.Deleted > 0 && len(gone) == len(plan.Files) && len(plan.Unknown) == 0 {
		// Jellyfin forgets a series without files, and its id with it.
		if err := s.Store.SetJellyfinID(ctx, m.ID, ""); err != nil {
			return res, err
		}
	}
	for _, d := range dirs {
		s.cleanFolder(d)
	}
	s.deleteTorrents(ctx, mediaID, plan.Torrents, gone, by, &res)
	if res.Deleted > 0 {
		s.cancelUpgrades(ctx, mediaID, by, &res)
	}
	for _, sn := range req.StopSeasons {
		if err := s.Store.SetSeasonMonitored(ctx, mediaID, sn, false); err != nil && !errors.Is(err, store.ErrNotFound) {
			return res, err
		}
	}
	if len(dirs) > 0 {
		go s.jellyfinChanged(dirs)
	}

	detail, text := "by "+by, "Removed by "+by+"."
	if res.Deleted > 0 {
		text = fmt.Sprintf("%d %s deleted by %s", res.Deleted, pluralWord(res.Deleted, "file"), by)
		if l := episodeList(episodes); l != "" {
			text += ": " + l
		}
		text += "."
		detail = fmt.Sprintf("%d %s deleted · by %s", res.Deleted, pluralWord(res.Deleted, "file"), by)
		if l := episodeList(episodes); l != "" {
			detail = l + " · " + detail
		}
	}
	if req.RemoveTitle && len(res.Problems) == 0 {
		if err := s.cancelDownloads(ctx, mediaID, by); err != nil {
			res.Problems = append(res.Problems, m.Title+" stays in the library, because its download could not be cancelled: "+Sentence(err.Error()))
		} else {
			if err := s.Store.DeleteMedia(ctx, mediaID, by); err != nil {
				return res, err
			}
			res.Removed = true
			m.ID = 0 // gone, so history has nothing to link to
		}
	}
	if res.Deleted > 0 || res.Removed {
		s.event(ctx, EventDeleted, m, detail, text)
	}
	return res, nil
}

// deleteFile removes a video and then its extras from disk. A video that is
// already gone is fine, unless the whole library is out of reach.
func (s *Service) deleteFile(f ManagedFile) error {
	if root := s.libraryRoot(f.Path); root != "" {
		if _, err := os.Stat(root); err != nil {
			return fmt.Errorf("seer can't reach the library folder %s", root)
		}
	}
	if err := os.Remove(f.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, x := range f.Extras {
		if err := os.Remove(x.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			s.Log.Warn("delete file", "file", x.Path, "err", err)
		}
	}
	return nil
}

// forgetFile updates seer's records after a file is deleted. Episodes that
// another file still holds stay as they are.
func (s *Service) forgetFile(ctx context.Context, m store.Media, f ManagedFile, all []ManagedFile, gone map[int64]bool) error {
	if err := s.Store.DeleteFile(ctx, f.ID); err != nil {
		return err
	}
	left := slices.DeleteFunc(slices.Clone(all), func(o ManagedFile) bool { return gone[o.ID] })
	if m.Type == "movie" {
		if len(left) > 0 {
			return nil
		}
		return s.Store.MovieFileDeleted(ctx, m.ID)
	}
	for _, k := range f.Episodes {
		if slices.ContainsFunc(left, func(o ManagedFile) bool { return slices.Contains(o.Episodes, k) }) {
			continue
		}
		if err := s.Store.EpisodeFileDeleted(ctx, m.ID, k.Season, k.Episode); err != nil {
			return err
		}
	}
	return nil
}

// libraryRoot is the library folder a path is in, or "".
func (s *Service) libraryRoot(path string) string {
	p := s.Settings().Paths
	for _, root := range []string{p.MoviesLibrary, p.TVLibrary} {
		if root != "" && below(root, path) {
			return root
		}
	}
	return ""
}

func below(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// cleanFolder removes a folder, and then the ones above it, when only
// subtitles, artwork and system files are left in it. It stays below the
// library folders and stops at anything it does not know.
func (s *Service) cleanFolder(dir string) {
	for root := s.libraryRoot(dir); root != "" && below(root, dir); dir = filepath.Dir(dir) {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || slices.ContainsFunc(entries, func(e os.DirEntry) bool { return !isLeftover(e) }) {
			return
		}
		for _, e := range entries {
			if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
				s.Log.Warn("clean folder", "dir", dir, "err", err)
				return
			}
		}
		if err := os.Remove(dir); err != nil {
			s.Log.Warn("clean folder", "dir", dir, "err", err)
			return
		}
	}
}

// isLeftover reports whether an entry is worthless without a video next to it.
func isLeftover(e os.DirEntry) bool {
	n := strings.ToLower(e.Name())
	if e.IsDir() {
		// Synology thumbnails and Jellyfin preview images.
		return n == "@eadir" || strings.HasSuffix(n, ".trickplay")
	}
	ext := filepath.Ext(n)
	return e.Type().IsRegular() && (subtitleExts[ext] || artworkExts[ext] || n == "thumbs.db" || n == ".ds_store")
}

// deleteTorrents removes torrents of which every video was just deleted.
func (s *Service) deleteTorrents(ctx context.Context, mediaID int64, ts []ManagedTorrent, gone map[int64]bool, by string, res *DeletedFiles) {
	for _, t := range ts {
		if t.Shared || slices.ContainsFunc(t.FileIDs, func(id int64) bool { return !gone[id] }) {
			continue
		}
		if err := s.Torrent().Delete(ctx, true, t.hash); err != nil {
			s.Log.Warn("delete torrent", "torrent", t.Name, "err", err)
			res.Problems = append(res.Problems, "The torrent "+t.Name+" was not removed from qBittorrent: "+err.Error())
			continue
		}
		res.Torrents++
		s.Log.Info("deleted torrent with its files", "torrent", t.Name)
		// An import that was still being retried has nothing left to import.
		dls, err := s.Store.Downloads(ctx, mediaID, activeStatuses...)
		if err != nil {
			continue
		}
		for _, d := range dls {
			if slices.Contains(t.ids, strings.ToLower(d.QbitID())) {
				d.Status, d.Error = store.DownloadRemoved, ""
				_ = s.Store.UpdateDownload(ctx, &d)
				s.noteCancelled(ctx, d, by)
			}
		}
	}
}

// cancelUpgrades stops downloads that would bring back what was just deleted.
func (s *Service) cancelUpgrades(ctx context.Context, mediaID int64, by string, res *DeletedFiles) {
	dls, err := s.Store.Downloads(ctx, mediaID, activeStatuses...)
	if err != nil {
		return
	}
	if err := s.cancel(ctx, slices.DeleteFunc(dls, func(d store.Download) bool { return !d.Upgrade }), by); err != nil {
		res.Problems = append(res.Problems, "The download of a better version was not cancelled: "+Sentence(err.Error()))
	}
}

// cancelDownloads stops what is still coming in for a title.
func (s *Service) cancelDownloads(ctx context.Context, mediaID int64, by string) error {
	dls, err := s.Store.Downloads(ctx, mediaID, activeStatuses...)
	if err != nil {
		return err
	}
	return s.cancel(ctx, dls, by)
}

// cancel removes downloads and their data from qBittorrent.
func (s *Service) cancel(ctx context.Context, dls []store.Download, by string) error {
	for _, d := range dls {
		if err := s.Torrent().Delete(ctx, true, d.QbitID()); err != nil {
			return err
		}
		d.Status = store.DownloadRemoved
		if err := s.Store.UpdateDownload(ctx, &d); err != nil {
			return err
		}
		s.noteCancelled(ctx, d, by)
	}
	return nil
}

// noteCancelled writes a cancelled download in the history.
func (s *Service) noteCancelled(ctx context.Context, d store.Download, by string) {
	m, err := s.Store.Media(ctx, d.MediaID)
	if err != nil {
		return
	}
	detail := epLabel(d.Season, d.Episodes) + d.Title
	if by != "" {
		detail += noteBy + by
	}
	s.note(ctx, EventCancelled, m, detail)
}

// jellyfinChanged lets Jellyfin look at folders whose files changed.
func (s *Service) jellyfinChanged(dirs []string) {
	j := s.Jellyfin()
	if !j.Configured() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	jellyfinMap := s.Settings().Paths.JellyfinMap
	mapped := make([]string, len(dirs))
	for i, d := range dirs {
		mapped[i] = jellyfinMap.Apply(d)
	}
	if err := j.MediaUpdated(ctx, mapped); err != nil {
		s.Log.Warn("jellyfin path refresh failed, scanning all", "err", err)
		if err := j.Refresh(ctx); err != nil {
			s.Log.Warn("jellyfin refresh", "err", err)
		}
	}
}

func pluralWord(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// episodeList is "S01E01, S01E02, S02 (8 episodes)".
func episodeList(eps []EpisodeKey) string {
	bySeason := map[int][]int{}
	var seasons []int
	for _, k := range eps {
		if bySeason[k.Season] == nil {
			seasons = append(seasons, k.Season)
		}
		if !slices.Contains(bySeason[k.Season], k.Episode) {
			bySeason[k.Season] = append(bySeason[k.Season], k.Episode)
		}
	}
	slices.Sort(seasons)
	var parts []string
	for _, sn := range seasons {
		list := bySeason[sn]
		if len(list) > 3 {
			parts = append(parts, fmt.Sprintf("S%02d (%d episodes)", sn, len(list)))
			continue
		}
		for _, ep := range list {
			parts = append(parts, fmt.Sprintf("S%02dE%02d", sn, ep))
		}
	}
	return strings.Join(parts, ", ")
}
