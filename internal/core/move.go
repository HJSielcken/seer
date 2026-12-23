package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

// Move says where files, or a running download, really belong.
type Move struct {
	Type   string     `json:"type"`
	TMDBID int64      `json:"tmdbId"`
	Files  []MoveFile `json:"files"`
	// Replace deletes what the target has. Otherwise both stay.
	Replace bool `json:"replace"`
	// Search looks for another release of the title the files came from.
	Search bool `json:"search"`
	// RemoveTitle takes the title the files came from out of seer, when it has
	// nothing left.
	RemoveTitle bool `json:"removeTitle"`
}

// MoveFile is one file: in the library by its id, in a download by its name.
type MoveFile struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Season   int    `json:"season"`
	Episodes []int  `json:"episodes"` // of a series, more for a double episode
}

// Moved is the outcome of a move.
type Moved struct {
	MediaID  int64    `json:"mediaId"`
	Moved    int      `json:"moved"`
	Removed  bool     `json:"removed"` // the old title is gone from seer
	Problems []string `json:"problems"`
}

// MoveTarget is a title files can be moved to, in the library or not.
type MoveTarget struct {
	MediaID  int64           `json:"mediaId"` // 0 when it isn't in the library
	HasFile  bool            `json:"hasFile"` // of a movie
	Episodes []TargetEpisode `json:"episodes"`
}

// TargetEpisode is an episode files can be moved to.
type TargetEpisode struct {
	EpisodeKey
	Title   string `json:"title"`
	HasFile bool   `json:"hasFile"`
}

// MoveTarget describes a title without adding it to the library.
func (s *Service) MoveTarget(ctx context.Context, typ string, tmdbID int64) (MoveTarget, error) {
	out := MoveTarget{Episodes: []TargetEpisode{}}
	if typ != "movie" && typ != "tv" {
		return out, badInput("type must be movie or tv")
	}
	m, err := s.Store.MediaByTMDB(ctx, typ, tmdbID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return out, err
	}
	out.MediaID = m.ID
	if m.ID != 0 {
		files, err := s.Store.Files(ctx, m.ID)
		if err != nil {
			return out, err
		}
		out.HasFile = len(files) > 0
		eps, err := s.Store.Episodes(ctx, m.ID)
		if err != nil {
			return out, err
		}
		held := episodesOf(files, eps)
		for _, e := range eps {
			k := EpisodeKey{e.Season, e.Episode}
			out.Episodes = append(out.Episodes, TargetEpisode{k, e.Title, held[k]})
		}
	}
	if typ == "movie" || len(out.Episodes) > 0 {
		return out, nil
	}
	show, err := s.TMDB().Show(ctx, tmdbID)
	if err != nil {
		return out, err
	}
	for _, sn := range show.Seasons {
		season, err := s.TMDB().Season(ctx, tmdbID, sn.SeasonNumber)
		if err != nil {
			return out, err
		}
		for _, e := range season.Episodes {
			out.Episodes = append(out.Episodes, TargetEpisode{EpisodeKey{e.SeasonNumber, e.EpisodeNumber}, e.Name, false})
		}
	}
	return out, nil
}

// episodesOf are the episodes these files hold.
func episodesOf(files []store.File, eps []store.Episode) map[EpisodeKey]bool {
	known, held := map[EpisodeKey]bool{}, map[EpisodeKey]bool{}
	for _, e := range eps {
		known[EpisodeKey{e.Season, e.Episode}] = true
	}
	for _, f := range files {
		for _, k := range fileEpisodes(f, known) {
			held[k] = true
		}
	}
	return held
}

// moveTo checks a move and adds its target to the library when it isn't there.
func (s *Service) moveTo(ctx context.Context, req Move) (store.Media, []store.Episode, error) {
	switch {
	case req.Type != "movie" && req.Type != "tv" || req.TMDBID == 0:
		return store.Media{}, nil, badInput("choose a movie or series")
	case len(req.Files) == 0:
		return store.Media{}, nil, badInput("choose the files to move")
	case req.Type == "movie" && len(req.Files) > 1:
		return store.Media{}, nil, badInput("a movie is one file, so move them one by one")
	}
	if req.Type == "tv" {
		used := map[EpisodeKey]bool{}
		for _, f := range req.Files {
			if len(f.Episodes) == 0 {
				return store.Media{}, nil, badInput("choose an episode for every file")
			}
			for i, ep := range f.Episodes {
				k := EpisodeKey{f.Season, ep}
				if used[k] || i > 0 && ep != f.Episodes[i-1]+1 {
					return store.Media{}, nil, badInput("choose a different episode for every file")
				}
				used[k] = true
			}
		}
	}
	m, err := s.AddToLibrary(ctx, req.Type, req.TMDBID)
	if err != nil || req.Type == "movie" {
		return m, nil, err
	}
	eps, err := s.Store.Episodes(ctx, m.ID)
	if err != nil {
		return m, nil, err
	}
	unknown := func() bool {
		return slices.ContainsFunc(req.Files, func(f MoveFile) bool {
			return slices.ContainsFunc(f.Episodes, func(ep int) bool { return episodeAt(eps, f.Season, ep) < 0 })
		})
	}
	if unknown() {
		if _, _, err := s.refreshShow(ctx, m.TMDBID); err != nil {
			return m, nil, err
		}
		if eps, err = s.Store.Episodes(ctx, m.ID); err != nil {
			return m, nil, err
		}
		if unknown() {
			return m, nil, badInput(m.Title + " doesn't have that episode")
		}
	}
	return m, eps, nil
}

func episodeAt(eps []store.Episode, season, episode int) int {
	return slices.IndexFunc(eps, func(e store.Episode) bool { return e.Season == season && e.Episode == episode })
}

// MoveFiles gives files in the library to another movie or to other episodes,
// with the subtitles that belong to them. The release is blocked for the title
// they came from, but torrents stay as they are.
func (s *Service) MoveFiles(ctx context.Context, mediaID int64, req Move, by string) (Moved, error) {
	s.importMu.Lock()
	defer s.importMu.Unlock()
	res := Moved{Problems: []string{}}
	from, err := s.Store.Media(ctx, mediaID)
	if err != nil {
		return res, err
	}
	files, err := s.Store.Files(ctx, from.ID)
	if err != nil {
		return res, err
	}
	fromEps, err := s.Store.Episodes(ctx, from.ID)
	if err != nil {
		return res, err
	}
	moving := map[int64]store.File{}
	for _, mf := range req.Files {
		i := slices.IndexFunc(files, func(f store.File) bool { return f.ID == mf.ID })
		if _, twice := moving[mf.ID]; i < 0 || twice {
			return res, ErrFilesChanged
		}
		if _, err := os.Stat(files[i].Path); err != nil {
			return res, badInput(filepath.Base(files[i].Path) + " is no longer on disk")
		}
		moving[mf.ID] = files[i]
	}
	if from.Type == "movie" && req.Type == "movie" && from.TMDBID == req.TMDBID {
		return res, badInput("this file belongs to " + from.Title + " already")
	}
	to, toEps, err := s.moveTo(ctx, req)
	if err != nil {
		return res, err
	}
	res.MediaID = to.ID
	// From here on it finishes, also when the browser goes away.
	ctx = context.WithoutCancel(ctx)
	there, err := s.Store.Files(ctx, to.ID)
	if err != nil {
		return res, err
	}
	there = slices.DeleteFunc(there, func(f store.File) bool { _, ok := moving[f.ID]; return ok })

	var moved []store.File // as they were
	added := map[string][]EpisodeKey{}
	var dirs []string
	for _, mf := range req.Files {
		f := moving[mf.ID]
		dst := s.moveDestination(ctx, f, to, toEps, mf, there, req.Replace)
		if err := s.moveFile(ctx, f, to, mf, dst); err != nil {
			s.Log.Warn("move file", "file", f.Path, "to", dst, "err", err)
			res.Problems = append(res.Problems, filepath.Base(f.Path)+" was not moved: "+err.Error())
			continue
		}
		s.Log.Info("moved file", "from", f.Path, "to", dst, "by", by)
		moved = append(moved, f)
		added[dst] = []EpisodeKey{}
		for _, ep := range mf.Episodes {
			added[dst] = append(added[dst], EpisodeKey{mf.Season, ep})
		}
		for _, p := range []string{f.Path, dst} {
			if d := filepath.Dir(p); !slices.Contains(dirs, d) {
				dirs = append(dirs, d)
			}
		}
	}
	if len(moved) == 0 {
		return res, errors.New(strings.Join(res.Problems, " "))
	}
	res.Moved = len(moved)

	// What the old title is left with. Both can be one series, so this goes by
	// the files as they are now.
	lost, err := s.lostFiles(ctx, from, fromEps, moved)
	if err != nil {
		return res, err
	}
	if to.Type == "movie" {
		if err := s.Store.SetMediaFile(ctx, to.ID, true, ""); err != nil {
			return res, err
		}
	}
	for _, keys := range added {
		for _, k := range keys {
			if to.Type == "tv" {
				if err := s.Store.SetEpisodeFile(ctx, to.ID, k.Season, k.Episode, true); err != nil {
					return res, err
				}
			}
		}
	}
	if req.Replace {
		d := store.Download{}
		if to.Type == "tv" {
			d.Season = new(int) // tells it is about episodes
		}
		s.replaceFiles(ctx, d, there, toEps, added)
	}
	for _, d := range dirs {
		s.cleanFolder(d)
	}
	for _, f := range moved {
		if f.DownloadID == nil {
			continue
		}
		if d, err := s.Store.Download(ctx, *f.DownloadID); err == nil {
			s.blockMoved(ctx, d.InfoHash, d.Title, from, to)
		}
	}
	left, err := s.Store.Files(ctx, from.ID)
	if err != nil {
		return res, err
	}
	search := req.Search && !req.RemoveTitle
	if search && (from.Type == "tv" && len(lost) > 0 || from.Type == "movie" && len(left) == 0) {
		if err := s.searchAgain(ctx, from, fromEps, lost); err != nil {
			return res, err
		}
	}
	s.noteMove(ctx, from, to, movedWhat(req, len(moved)), by)
	if req.RemoveTitle && from.ID != to.ID {
		if err := s.removeEmpty(ctx, from, by); err != nil {
			res.Problems = append(res.Problems, from.Title+" stays in seer: "+Sentence(err.Error()))
		} else {
			res.Removed = true
		}
	}
	s.kickSubtitles()
	go s.jellyfinMoved(dirs, to)
	return res, nil
}

// removeEmpty takes a title without files out of seer, and stops what is still
// coming in for it. It never deletes a file.
func (s *Service) removeEmpty(ctx context.Context, m store.Media, by string) error {
	files, err := s.Store.Files(ctx, m.ID)
	if err != nil {
		return err
	}
	have, err := s.Store.Media(ctx, m.ID)
	if err != nil {
		return err
	}
	eps, err := s.Store.Episodes(ctx, m.ID)
	if err != nil {
		return err
	}
	if len(files) > 0 || m.Type == "movie" && have.HasFile || slices.ContainsFunc(eps, func(e store.Episode) bool { return e.HasFile }) {
		return errors.New("it has other files")
	}
	if err := s.cancelDownloads(ctx, m.ID, by); err != nil {
		return err
	}
	if err := s.Store.DeleteMedia(ctx, m.ID, by); err != nil {
		return err
	}
	s.Removed(ctx, m, by)
	return nil
}

func movedWhat(req Move, n int) string {
	var keys []EpisodeKey
	for _, f := range req.Files {
		for _, ep := range f.Episodes {
			keys = append(keys, EpisodeKey{f.Season, ep})
		}
	}
	if req.Type == "tv" && n == len(req.Files) {
		return episodeList(keys)
	}
	return fmt.Sprintf("%d %s", n, pluralWord(n, "file"))
}

// noteMove tells both titles in history what happened.
func (s *Service) noteMove(ctx context.Context, from, to store.Media, what, by string) {
	name := func(m store.Media) string {
		if m.Year > 0 {
			return fmt.Sprintf("%s (%d)", m.Title, m.Year)
		}
		return m.Title
	}
	s.note(ctx, EventMoved, to, fmt.Sprintf("%s from %s · by %s", what, name(from), by))
	if from.ID != to.ID {
		s.note(ctx, EventMoved, from, fmt.Sprintf("to %s · by %s", name(to), by))
	}
}

// blockMoved keeps the title a release was moved away from from getting it
// again, and lets the one it belongs to have it.
func (s *Service) blockMoved(ctx context.Context, hash, title string, from, to store.Media) {
	if hash == "" {
		return
	}
	if from.ID != to.ID {
		_ = s.Store.UnblockFor(ctx, hash, to.ID)
	}
	if err := s.Store.BlockFor(ctx, hash, from.ID, title, "moved to "+to.Title); err != nil {
		s.Log.Warn("block moved release", "release", title, "err", err)
	}
}

// lostFiles updates a title after files of it were moved away, and lists the
// episodes that are missing now.
func (s *Service) lostFiles(ctx context.Context, m store.Media, eps []store.Episode, moved []store.File) ([]EpisodeKey, error) {
	left, err := s.Store.Files(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	if m.Type == "movie" {
		if len(left) > 0 {
			return nil, nil
		}
		return nil, s.Store.MovieFileDeleted(ctx, m.ID)
	}
	held := episodesOf(left, eps)
	var lost []EpisodeKey
	for k := range episodesOf(moved, eps) {
		if held[k] {
			continue
		}
		if err := s.Store.EpisodeFileDeleted(ctx, m.ID, k.Season, k.Episode); err != nil {
			return lost, err
		}
		lost = append(lost, k)
	}
	return lost, nil
}

// searchAgain switches auto-download on for a movie or for these episodes, and
// looks for them now.
func (s *Service) searchAgain(ctx context.Context, m store.Media, eps []store.Episode, missing []EpisodeKey) error {
	if m.Type == "movie" {
		if err := s.Store.SetMonitored(ctx, m.ID, true); err != nil {
			return err
		}
	} else {
		var ids []int64
		for _, e := range eps {
			if slices.Contains(missing, EpisodeKey{e.Season, e.Episode}) {
				ids = append(ids, e.ID)
			}
		}
		if len(ids) == 0 {
			return nil
		}
		if err := s.Store.MonitorEpisodes(ctx, m.ID, ids, store.NewNone, !m.Monitored); err != nil {
			return err
		}
	}
	s.Enqueue(m.ID)
	return nil
}

// moveDestination is the path of a file at the title it is moved to. It never
// takes the place of a file that is there.
func (s *Service) moveDestination(ctx context.Context, f store.File, to store.Media, eps []store.Episode, mf MoveFile, there []store.File, replace bool) string {
	st := s.Settings()
	name := filepath.Base(f.Path)
	in, from := release.Parse(name), release.Parse(f.Release)
	var dst string
	if to.Type == "movie" {
		// A name seer gave starts with the title it was for.
		if label, ok := strings.CutPrefix(name, filepath.Base(filepath.Dir(f.Path))+" - "); ok {
			name = versionName(MovieFolder(to), trimExt(label)) + filepath.Ext(name)
		}
		if replace {
			there = nil
		}
		title := f.Release
		if title == "" {
			title = trimExt(name)
		}
		dst = s.movieTarget(ctx, to, store.Download{Title: title}, name, there)
	} else {
		dir := filepath.Join(st.Paths.TVLibrary, CleanName(to.Title), SeasonFolder(mf.Season))
		dst = filepath.Join(dir, name)
		// Players go by the numbers in the name.
		if st.Import.RenameFiles || !slices.Equal(in.Seasons, []int{mf.Season}) || !slices.Equal(in.Episodes, mf.Episodes) {
			q := QualityFull(in)
			if q == "" {
				q = QualityFull(from)
			}
			title := ""
			if i := episodeAt(eps, mf.Season, mf.Episodes[0]); i >= 0 {
				title = eps[i].Title
			}
			dst = filepath.Join(dir, episodeName(to, mf.Season, mf.Episodes, title, q)+strings.ToLower(filepath.Ext(name)))
		}
	}
	if dst == f.Path {
		return dst // two titles with the same name and year share a folder
	}
	base, ext := trimExt(dst), filepath.Ext(dst)
	for n := 2; ; n++ {
		if _, err := os.Lstat(dst); errors.Is(err, os.ErrNotExist) && len(extrasOf(dst)) == 0 {
			return dst
		}
		dst = fmt.Sprintf("%s %d%s", base, n, ext)
	}
}

// moveFile moves a video to dst, with its subtitles. Those that seer found by
// the wrong title are deleted, as is other metadata, so both are made anew.
// Everything is there twice until seer's records are right.
func (s *Service) moveFile(ctx context.Context, f store.File, to store.Media, mf MoveFile, dst string) error {
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	from, base := trimExt(f.Path), trimExt(dst)
	moves, drop := [][2]string{{f.Path, dst}}, []string{}
	langs := map[string]string{}
	for l, source := range f.Subtitles {
		langs[l] = source
	}
	found := map[string]bool{} // paths of subtitles seer downloaded
	for _, it := range s.FileSubtitles(ctx, f) {
		if it.Source == SubEmbedded {
			continue
		}
		c, ok := findSidecar(f, it.Key)
		if !ok {
			continue
		}
		if it.Downloaded {
			found[c.path] = true
			delete(langs, it.Lang)
		} else if it.Loose {
			// It gets the name of the video, so it isn't lost from here on.
			path := base + "." + filepath.Base(c.path)
			if it.Lang != "" {
				path = base + "." + it.Lang + ".srt"
			}
			if slices.ContainsFunc(moves, func(m [2]string) bool { return m[1] == path }) || slices.ContainsFunc(extrasOf(f.Path), func(x ExtraFile) bool { return base+strings.TrimPrefix(x.Path, from) == path }) {
				path = base + "." + trimExt(filepath.Base(c.path)) + ".srt"
			}
			moves = append(moves, [2]string{c.path, path})
		}
	}
	for _, x := range extrasOf(f.Path) {
		if found[x.Path] || artworkExts[strings.ToLower(filepath.Ext(x.Path))] {
			drop = append(drop, x.Path)
			continue
		}
		moves = append(moves, [2]string{x.Path, base + strings.TrimPrefix(x.Path, from)})
	}
	back := func(n int) {
		for _, mv := range moves[:n] {
			if mv[0] != mv[1] {
				_ = os.Remove(mv[1])
			}
		}
	}
	for i, mv := range moves {
		if mv[0] == mv[1] {
			continue
		}
		if err := linkOrCopy(mv[0], mv[1]); err != nil {
			back(i)
			return err
		}
	}
	var season, episode *int
	if to.Type == "tv" {
		season, episode = &mf.Season, &mf.Episodes[0]
	}
	if err := s.Store.MoveFile(ctx, f, to.ID, season, episode, moves, langs); err != nil {
		back(len(moves))
		return err
	}
	for _, mv := range moves {
		if mv[0] != mv[1] {
			drop = append(drop, mv[0])
		}
	}
	for _, p := range drop {
		if err := os.Remove(p); err != nil {
			s.Log.Warn("moved file is still in its old place too", "file", p, "err", err)
		}
	}
	return nil
}

// jellyfinMoved lets Jellyfin look at both places. A title it doesn't know yet
// is only picked up by a scan.
func (s *Service) jellyfinMoved(dirs []string, to store.Media) {
	s.jellyfinChanged(dirs)
	j := s.Jellyfin()
	if to.JellyfinID != "" || !j.Configured() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := j.Refresh(ctx); err != nil {
		s.Log.Warn("jellyfin refresh", "err", err)
	}
}

// MoveDownload makes a running download one of another title. It goes on where
// it was, and lands there once it is in.
func (s *Service) MoveDownload(ctx context.Context, id int64, req Move, by string) (Moved, error) {
	s.importMu.Lock()
	defer s.importMu.Unlock()
	res := Moved{Problems: []string{}}
	d, err := s.Store.Download(ctx, id)
	if err != nil {
		return res, err
	}
	if !slices.Contains(activeStatuses, d.Status) {
		return res, badInput("this download is over. Files in the library are moved in Manage files")
	}
	from, err := s.Store.Media(ctx, d.MediaID)
	if err != nil {
		return res, err
	}
	if from.Type == "movie" && req.Type == "movie" && from.TMDBID == req.TMDBID {
		return res, badInput("this download is for " + from.Title + " already")
	}
	if req.Type == "tv" {
		files, err := s.DownloadFiles(ctx, d)
		if err != nil {
			return res, err
		}
		if len(files) == 0 {
			return res, badInput("qBittorrent doesn't have the file list yet, try again in a moment")
		}
		for _, mf := range req.Files {
			if !slices.ContainsFunc(files, func(f TorrentFile) bool { return f.Name == mf.Name && f.Kind == "video" }) {
				return res, badInput("this download has no video " + mf.Name)
			}
		}
	}
	to, toEps, err := s.moveTo(ctx, req)
	if err != nil {
		return res, err
	}
	res.MediaID, res.Moved = to.ID, len(req.Files)
	ctx = context.WithoutCancel(ctx)
	fromEps, err := s.Store.Episodes(ctx, from.ID)
	if err != nil {
		return res, err
	}
	there, err := s.Store.Files(ctx, to.ID)
	if err != nil {
		return res, err
	}
	was := d
	d.MediaID, d.Season, d.Episodes, d.Files = to.ID, nil, nil, nil
	d.Upgrade = req.Replace && len(there) > 0
	if to.Type == "tv" {
		held := episodesOf(there, toEps)
		d.Upgrade = false
		d.Season = &req.Files[0].Season
		for _, mf := range req.Files {
			d.Files = append(d.Files, store.DownloadFile{Name: mf.Name, Season: mf.Season, Episodes: mf.Episodes})
			if mf.Season == *d.Season {
				d.Episodes = append(d.Episodes, mf.Episodes...)
			}
			for _, ep := range mf.Episodes {
				d.Upgrade = d.Upgrade || req.Replace && held[EpisodeKey{mf.Season, ep}]
			}
		}
		slices.Sort(d.Episodes)
	}
	if err := s.Store.MoveDownload(ctx, &d); err != nil {
		return res, err
	}
	s.Log.Info("moved download", "release", d.Title, "from", from.Title, "to", to.Title, "by", by)
	s.blockMoved(ctx, d.InfoHash, d.Title, from, to)
	// One that would replace a file leaves the old title as it was.
	if !was.Upgrade {
		if !req.Search {
			err = s.stopLookingFor(ctx, from.ID, []store.Download{was})
		} else {
			var missing []EpisodeKey
			for _, e := range fromEps {
				if inDownload(was, e) && !e.HasFile {
					missing = append(missing, EpisodeKey{e.Season, e.Episode})
				}
			}
			err = s.searchAgain(ctx, from, fromEps, missing)
		}
		if err != nil {
			return res, err
		}
	}
	s.noteMove(ctx, from, to, "download of "+movedWhat(req, len(req.Files)), by)
	return res, nil
}
