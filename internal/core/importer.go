package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/subs"
)

var videoExts = map[string]bool{".mkv": true, ".mp4": true, ".avi": true, ".m4v": true, ".ts": true, ".m2ts": true,
	".webm": true, ".mov": true, ".wmv": true, ".mpg": true, ".mpeg": true}

var reSample = regexp.MustCompile(`(?i)(^|[ ._\-\[(/])sample([ ._\-\])/]|$)`)

// isVideo reports whether name is a video that is not a sample.
func isVideo(name string, size int64) bool {
	if !videoExts[strings.ToLower(filepath.Ext(name))] {
		return false
	}
	return !(reSample.MatchString(name) && size < 500<<20)
}

type sourceFile struct {
	path string
	rel  string
	size int64
}

func collect(root string) (videos, subs []sourceFile, err error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, nil, err
	}
	if !info.IsDir() {
		if isVideo(root, info.Size()) {
			videos = append(videos, sourceFile{root, filepath.Base(root), info.Size()})
		}
		return videos, nil, nil
	}
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		switch {
		case isVideo(rel, fi.Size()):
			videos = append(videos, sourceFile{p, rel, fi.Size()})
		case strings.EqualFold(filepath.Ext(p), ".srt"):
			subs = append(subs, sourceFile{p, rel, fi.Size()})
		}
		return nil
	})
	return videos, subs, err
}

var (
	reColonSpace = regexp.MustCompile(`\s*:\s+`)
	reIllegal    = regexp.MustCompile(`[<>"/\\|?*\x00-\x1f]`)
)

// CleanName makes a title safe for a file or folder name, replacing colons
// the way Sonarr/Radarr's "smart" mode does.
func CleanName(s string) string {
	s = reColonSpace.ReplaceAllString(s, " - ")
	s = strings.ReplaceAll(s, ":", "-")
	s = reIllegal.ReplaceAllString(s, "")
	s = strings.Join(strings.Fields(s), " ")
	return strings.TrimRight(s, ". ")
}

// MovieFolder is "{Movie Title} ({Release Year})".
func MovieFolder(m store.Media) string {
	if m.Year > 0 {
		return CleanName(fmt.Sprintf("%s (%d)", m.Title, m.Year))
	}
	return CleanName(m.Title)
}

// SeasonFolder is "Season N", or "Specials" for season 0.
func SeasonFolder(season int) string {
	if season == 0 {
		return "Specials"
	}
	return fmt.Sprintf("Season %d", season)
}

var qualityNames = map[string]string{"remux": "Remux", "bluray": "Bluray", "webdl": "WEBDL", "webrip": "WEBRip",
	"hdtv": "HDTV", "dvd": "DVD"}

// QualityFull mimics Sonarr/Radarr's {Quality Full}, e.g. "WEBDL-1080p".
func QualityFull(in release.Info) string {
	q := qualityNames[in.Source]
	switch {
	case q != "" && in.Resolution != "":
		q += "-" + in.Resolution
	case q == "":
		q = in.Resolution
	}
	if in.Proper && q != "" {
		q += " Proper"
	}
	return q
}

// episodeName is "{Series} - S01E01 - {Episode} {Quality}".
func episodeName(m store.Media, season int, episodes []int, title, quality string) string {
	part := fmt.Sprintf("S%02dE%02d", season, episodes[0])
	if len(episodes) > 1 {
		part += fmt.Sprintf("-E%02d", episodes[len(episodes)-1])
	}
	return CleanName(strings.TrimSpace(fmt.Sprintf("%s - %s - %s %s", m.Title, part, title, quality)))
}

// fileOf finds a video in what someone chose for a download, or -1. name is
// from qBittorrent, or from the folder of the download.
func fileOf(files []store.DownloadFile, name string) int {
	name = filepath.ToSlash(name)
	return slices.IndexFunc(files, func(f store.DownloadFile) bool { return f.Name == name || strings.HasSuffix(f.Name, "/"+name) })
}

// partial is behind the name of a file until it is complete.
const partial = ".seer-partial"

// hardlink links src to dst, replacing an older file. noLink is why that can't
// be done here, as on different filesystems.
func hardlink(src, dst string) (noLink, err error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0o775); err != nil {
		return nil, err
	}
	if si, err := os.Stat(src); err == nil {
		if di, err := os.Stat(dst); err == nil && os.SameFile(si, di) {
			return nil, nil
		}
	}
	// An older file stays until the new one is complete.
	tmp := dst + partial
	_ = os.Remove(tmp)
	if noLink = os.Link(src, tmp); noLink != nil {
		return noLink, nil
	}
	return nil, os.Rename(tmp, dst)
}

// linkOrCopy hardlinks src to dst (replacing an older file), falling back to
// a copy when they are on different filesystems.
func linkOrCopy(src, dst string) (noLink, err error) {
	if noLink, err = hardlink(src, dst); noLink == nil || err != nil {
		return nil, err
	}
	tmp := dst + partial
	in, err := os.Open(src)
	if err != nil {
		return noLink, err
	}
	defer in.Close()
	out, err := os.Create(tmp)
	if err != nil {
		return noLink, err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return noLink, err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return noLink, err
	}
	return noLink, os.Rename(tmp, dst)
}

// subtitleSuffix keeps the language part of a sidecar, e.g. ".en.srt".
func subtitleSuffix(name string) string {
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	if i := strings.LastIndex(base, "."); i >= 0 && len(base)-i <= 8 {
		return base[i:] + ".srt"
	}
	return ".srt"
}

// ImportDownload hardlinks a finished download into the library and returns
// the library paths it created.
func (s *Service) ImportDownload(ctx context.Context, d store.Download) ([]string, error) {
	return s.importFiles(ctx, d, nil)
}

// importFiles is ImportDownload, or with ready it imports only those videos, of
// a season that still downloads. What arrived that way before is left alone.
func (s *Service) importFiles(ctx context.Context, d store.Download, ready []string) ([]string, error) {
	m, err := s.Store.Media(ctx, d.MediaID)
	if err != nil {
		return nil, err
	}
	st := s.Settings()
	src := st.Paths.DownloadMap.Apply(d.ContentPath)
	if src == "" {
		return nil, errors.New("qBittorrent doesn't say where the files are")
	}
	videos, subs, err := collect(src)
	if err != nil {
		return nil, fmt.Errorf("seer can't read the files: %w", err)
	}
	if len(videos) == 0 {
		return nil, errors.New("it has no video")
	}
	relInfo := release.Parse(d.Title)
	var imported []string
	before, err := s.Store.Files(ctx, m.ID) // which this may replace
	if err != nil {
		return nil, err
	}
	var others []store.File // versions that stay
	if !d.Upgrade {
		before, others = nil, otherVersions(before, d)
	}

	if m.Type == "movie" {
		sort.Slice(videos, func(i, j int) bool { return videos[i].size > videos[j].size })
		v := videos[0]
		dst := s.movieTarget(ctx, m, d, filepath.Base(v.path), others)
		if err := s.putFile(v.path, dst); err != nil {
			return nil, err
		}
		imported = append(imported, dst)
		s.importSubs(subs, v, dst, st.Import.RenameFiles, true)
		did := d.ID
		if err := s.Store.AddFile(ctx, &store.File{MediaID: m.ID, Path: dst, Size: v.size, Release: d.Title,
			Resolution: relInfo.Resolution, DownloadID: &did}); err != nil {
			return imported, err
		}
		s.replaceFiles(ctx, d, before, nil, map[string][]EpisodeKey{dst: nil})
		return imported, s.Store.SetMediaFile(ctx, m.ID, true, "")
	}

	eps, err := s.Store.Episodes(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	known := map[[2]int]store.Episode{}
	for _, e := range eps {
		known[[2]int{e.Season, e.Episode}] = e
	}
	added := map[string][]EpisodeKey{}
	showDir := filepath.Join(st.Paths.TVLibrary, CleanName(m.Title))
	early, single := ready != nil, ready == nil && len(videos) == 1
	for _, v := range videos {
		if early != hasFile(d, ready, v.rel) || hasFile(d, d.Arrived, v.rel) {
			continue
		}
		in := release.Parse(filepath.Base(v.path))
		season, chosen := 0, false
		if len(d.Files) > 0 {
			i := fileOf(d.Files, v.rel)
			if i < 0 {
				continue // someone said it isn't used
			}
			f := d.Files[i]
			chosen = !slices.Equal(in.Seasons, []int{f.Season}) || !slices.Equal(in.Episodes, f.Episodes)
			season, in.Episodes = f.Season, f.Episodes
		} else if len(in.Seasons) > 0 {
			season = in.Seasons[0]
		} else if d.Season != nil {
			season = *d.Season
		}
		if len(in.Episodes) == 0 {
			// A single-episode download whose file name has no SxxEyy.
			if single && len(d.Episodes) == 1 && d.Season != nil {
				season, in.Episodes = *d.Season, d.Episodes
			} else {
				s.Log.Warn("import: cannot tell episode", "file", v.rel)
				continue
			}
		}
		first, ok := known[[2]int{season, in.Episodes[0]}]
		if !ok {
			s.Log.Warn("import: episode not known", "file", v.rel, "season", season, "episode", in.Episodes[0])
			continue
		}
		dir := filepath.Join(showDir, SeasonFolder(season))
		dst := filepath.Join(dir, filepath.Base(v.path))
		// A file whose name has other numbers would be another episode in Jellyfin.
		if st.Import.RenameFiles || chosen {
			q := QualityFull(in)
			if q == "" {
				q = QualityFull(relInfo)
			}
			dst = freePath(dir, episodeName(m, season, in.Episodes, first.Title, q), strings.ToLower(filepath.Ext(dst)), relInfo, d, others)
		}
		if early {
			// The end of a copy could still be missing, as qBittorrent may not
			// have written all of it. A link gets that by itself.
			if noLink, err := hardlink(v.path, dst); err != nil {
				return imported, err
			} else if noLink != nil {
				return imported, errNoLink
			}
		} else if err := s.putFile(v.path, dst); err != nil {
			return imported, err
		}
		imported = append(imported, dst)
		s.importSubs(subs, v, dst, st.Import.RenameFiles || chosen, single)
		for _, ep := range in.Episodes {
			if _, ok := known[[2]int{season, ep}]; !ok {
				continue
			}
			added[dst] = append(added[dst], EpisodeKey{season, ep})
			sn, e, did := season, ep, d.ID
			if err := s.Store.AddFile(ctx, &store.File{MediaID: m.ID, Season: &sn, Episode: &e, Path: dst, Size: v.size,
				Release: d.Title, Resolution: in.Resolution, DownloadID: &did}); err != nil {
				// path is unique: a multi-episode file is stored once
				if !strings.Contains(err.Error(), "UNIQUE") {
					return imported, err
				}
			}
			if err := s.Store.SetEpisodeFile(ctx, m.ID, season, ep, true); err != nil {
				return imported, err
			}
		}
	}
	if len(imported) == 0 && len(d.Arrived) == 0 {
		return nil, errors.New("no file matches an episode")
	}
	s.replaceFiles(ctx, d, before, eps, added)
	return imported, nil
}

var reWordStart = regexp.MustCompile(`^[A-Za-z0-9]`)

// importSubs brings along sidecar subtitles that belong to video v: files
// named after the video, and those in English and your languages from a folder
// named after it (Subs/<video>/2_English.srt) or, when the download has one
// video, from anywhere in it.
func (s *Service) importSubs(files []sourceFile, v sourceFile, dst string, rename, single bool) {
	vbase := trimExt(filepath.Base(v.path))
	dstBase := trimExt(dst)
	langs := append(s.SubtitleLanguages(), "en")
	taken := map[string]bool{}
	for _, sub := range files {
		sb := filepath.Base(sub.path)
		rest, named := strings.CutPrefix(sb, vbase)
		named = named && !reWordStart.MatchString(rest) // not E10 for E1
		var target string
		switch {
		case named && rename && strings.HasPrefix(rest, "."):
			target = dstBase + rest
		case named && rename:
			target = dstBase + subtitleSuffix(sb)
		case named:
			target = filepath.Join(filepath.Dir(dst), sb)
		case single || strings.EqualFold(filepath.Base(filepath.Dir(sub.path)), vbase):
			info := subs.ParseName(trimExt(sb))
			i := slices.IndexFunc(langs, func(l string) bool { return subs.SameLanguage(info.Lang, l) })
			if info.Lang == "" || i < 0 {
				continue
			}
			suffix := "." + langs[i]
			if info.Forced {
				suffix += ".forced"
			}
			if info.HI {
				suffix += ".sdh"
			}
			target = dstBase + suffix + ".srt"
			for n := 2; taken[target]; n++ {
				target = fmt.Sprintf("%s.%d%s.srt", dstBase, n, suffix)
			}
		default:
			continue
		}
		taken[target] = true
		if err := s.putFile(sub.path, target); err != nil {
			s.Log.Warn("import subtitle", "file", sub.rel, "err", err)
		}
	}
}
