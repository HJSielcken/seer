package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/subs"
)

// Subtitle sources recorded per file and language.
const (
	SubEmbedded   = "embedded"
	SubSidecar    = "sidecar"
	SubDownloaded = "downloaded"
	SubMissing    = "missing"
)

// SubtitleSearcher is the OpenSubtitles part seer uses (an interface for tests).
type SubtitleSearcher interface {
	Configured() bool
	Search(ctx context.Context, q subs.Query) ([]subs.Subtitle, error)
	Download(ctx context.Context, fileID int64) ([]byte, error)
}

// sidecarFor returns an existing "<video>.<lang>.srt" style file, if any.
func sidecarFor(video, lang string) string {
	base := strings.TrimSuffix(video, filepath.Ext(video))
	matches, _ := filepath.Glob(globEscape(base) + ".*.srt")
	for _, m := range matches {
		parts := strings.Split(strings.TrimSuffix(filepath.Base(m), ".srt"), ".")
		for _, p := range parts[max(len(parts)-3, 0):] { // e.g. ".en.srt", ".eng.forced.srt", ".en.hi.srt"
			if subs.SameLanguage(p, lang) {
				return m
			}
		}
	}
	return ""
}

func globEscape(s string) string {
	return strings.NewReplacer(`[`, `\[`, `]`, `\]`, `*`, `\*`, `?`, `\?`).Replace(s)
}

// SubtitleLanguages lists the languages every file should have subtitles in.
// It is empty when subtitles are switched off.
func (s *Service) SubtitleLanguages() []string {
	st := s.Settings().Subtitles
	langs := []string{}
	if !st.Enabled {
		return langs
	}
	for _, l := range st.Languages {
		if l = strings.ToLower(strings.TrimSpace(l)); l != "" {
			langs = append(langs, l)
		}
	}
	return langs
}

// CanFindSubtitles reports whether missing subtitles can be downloaded, which
// takes an OpenSubtitles API key.
func (s *Service) CanFindSubtitles() bool {
	os := s.Subtitles()
	return len(s.SubtitleLanguages()) > 0 && os != nil && os.Configured()
}

// ProcessSubtitles makes sure a library file has subtitles in every wanted
// language: an embedded track or sidecar counts; otherwise one is fetched
// from OpenSubtitles.
func (s *Service) ProcessSubtitles(ctx context.Context, f store.File) error {
	langs := s.SubtitleLanguages()
	if len(langs) == 0 {
		return nil
	}
	if _, err := os.Stat(f.Path); err != nil {
		return err
	}
	var tracks []subs.Track
	var terr error
	switch strings.ToLower(filepath.Ext(f.Path)) {
	case ".mkv", ".webm":
		tracks, terr = subs.MKVSubtitleTracks(f.Path)
	case ".mp4", ".m4v", ".mov":
		tracks, terr = subs.MP4SubtitleTracks(f.Path)
	}
	if terr != nil {
		s.Log.Debug("read subtitle tracks", "file", f.Path, "err", terr)
	}
	m, err := s.Store.Media(ctx, f.MediaID)
	if err != nil {
		return err
	}
	result := map[string]string{}
	var quotaErr error
	for _, lang := range langs {
		if hasTrack(tracks, lang) {
			result[lang] = SubEmbedded
			continue
		}
		if sidecarFor(f.Path, lang) != "" {
			result[lang] = SubSidecar
			continue
		}
		result[lang] = SubMissing
		if quotaErr != nil {
			continue
		}
		ok, err := s.downloadSubtitle(ctx, m, f, lang)
		switch {
		case errors.Is(err, subs.ErrQuota):
			quotaErr = err
		case err != nil:
			s.Log.Warn("subtitle download", "file", filepath.Base(f.Path), "lang", lang, "err", err)
		case ok:
			result[lang] = SubDownloaded
		}
	}
	return s.Store.SetFileSubtitles(ctx, f.ID, result)
}

func hasTrack(tracks []subs.Track, lang string) bool {
	for _, t := range tracks {
		if !t.Forced && subs.SameLanguage(t.Language, lang) {
			return true
		}
	}
	return false
}

func (s *Service) downloadSubtitle(ctx context.Context, m store.Media, f store.File, lang string) (bool, error) {
	os := s.Subtitles()
	if os == nil || !os.Configured() {
		return false, nil
	}
	q := subs.Query{Language: lang, IMDBID: m.IMDBID, TMDBID: m.TMDBID, Release: f.Release}
	if f.Season != nil && f.Episode != nil {
		q.Season, q.Episode = *f.Season, *f.Episode
	}
	if h, err := subs.Hash(f.Path); err == nil {
		q.Hash = h
	}
	cands, err := os.Search(ctx, q)
	if err != nil {
		return false, err
	}
	release := f.Release
	if release == "" {
		release = filepath.Base(f.Path)
	}
	preferNonHI := s.Settings().Subtitles.PreferNonHI
	best, ok := subs.Pick(cands, release+" "+filepath.Base(f.Path), preferNonHI)
	if !ok {
		return false, nil
	}
	data, err := os.Download(ctx, best.FileID)
	if err != nil {
		return false, err
	}
	data = subs.Clean(data, preferNonHI && best.HearingImpair)
	dst := strings.TrimSuffix(f.Path, filepath.Ext(f.Path)) + "." + lang + ".srt"
	if err := writeFileAtomic(dst, data); err != nil {
		return false, err
	}
	s.Log.Info("subtitle downloaded", "file", filepath.Base(f.Path), "lang", lang, "release", best.Release,
		"hashMatch", best.HashMatch)
	s.mediaEvent(ctx, EventSubtitle, f.MediaID, lang+" · "+filepath.Base(dst))
	return true, nil
}

func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".seer-partial"
	if err := os.WriteFile(tmp, data, 0o664); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// SubtitleSweep checks new files and retries missing subtitles once a day.
func (s *Service) SubtitleSweep(ctx context.Context) {
	files, err := s.Store.FilesMissingSubs(ctx, s.Now().Add(-24*time.Hour))
	if err != nil {
		s.Log.Warn("subtitle sweep", "err", err)
		return
	}
	for _, f := range files {
		if ctx.Err() != nil {
			return
		}
		if err := s.ProcessSubtitles(ctx, f); err != nil {
			s.Log.Debug("subtitles", "file", f.Path, "err", err)
		}
	}
}
