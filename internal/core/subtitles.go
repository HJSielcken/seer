package core

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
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
	SubCleaned    = "cleaned" // without what is for the hearing-impaired
	SubMissing    = "missing"
)

// SubtitleSearcher finds subtitles on every provider that is switched on (an
// interface for tests).
type SubtitleSearcher interface {
	Configured() bool
	Search(ctx context.Context, q subs.Query) ([]subs.Subtitle, error)
	Download(ctx context.Context, sub subs.Subtitle) ([]byte, error)
}

// sidecarFor returns an existing "<video>.<lang>.srt" style file, if any.
// Complete subtitles go before forced ones, and ordinary ones before those
// named as being for the hearing-impaired.
func sidecarFor(video, lang string) string {
	base := strings.TrimSuffix(video, filepath.Ext(video))
	matches, _ := filepath.Glob(globEscape(base) + ".*.srt")
	best, bestRank := "", 0
	for _, m := range matches {
		parts := strings.Split(strings.ToLower(strings.TrimSuffix(filepath.Base(m), ".srt")), ".")
		parts = parts[max(len(parts)-3, 0):] // e.g. ".en.srt", ".eng.forced.srt", ".en.hi.srt"
		i := slices.IndexFunc(parts, func(p string) bool { return subs.SameLanguage(p, lang) })
		if i < 0 {
			continue
		}
		rank := 3
		if isForced(m) {
			rank = 1
		} else if slices.ContainsFunc(parts[i+1:], func(p string) bool { return p == "hi" || p == "sdh" || p == "cc" }) {
			rank = 2
		}
		if rank > bestRank {
			best, bestRank = m, rank
		}
	}
	return best
}

func isForced(sidecar string) bool {
	return strings.Contains(strings.ToLower(filepath.Base(sidecar)), ".forced.")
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
// takes at least one provider that is switched on.
func (s *Service) CanFindSubtitles() bool {
	os := s.Subtitles()
	return len(s.SubtitleLanguages()) > 0 && os != nil && os.Configured()
}

// ProcessSubtitles makes sure a library file has subtitles in every wanted
// language: a sidecar or embedded track counts; otherwise one is fetched
// from the subtitle providers.
func (s *Service) ProcessSubtitles(ctx context.Context, f store.File) error {
	// f may have waited in a list while its subtitles were changed.
	if now, err := s.Store.File(ctx, f.ID); err == nil {
		f = now
	}
	langs := s.SubtitleLanguages()
	if len(langs) == 0 {
		return nil
	}
	if _, err := os.Stat(f.Path); err != nil {
		return err
	}
	tracks, terr := subtitleTracks(f.Path)
	if terr != nil {
		s.Log.Debug("read subtitle tracks", "file", f.Path, "err", terr)
	}
	m, err := s.Store.Media(ctx, f.MediaID)
	if err != nil {
		return err
	}
	result, hi := map[string]string{}, map[string]bool{}
	for _, lang := range langs {
		side := sidecarFor(f.Path, lang)
		if side == "" {
			_ = s.Store.DeleteSubtitleOriginal(ctx, f.ID, lang)
		}
		track, embedded := pickTrack(tracks, lang)
		// Players prefer the file next to the video.
		if side != "" && (!isForced(side) || !embedded) {
			result[lang] = SubSidecar
			if was := f.Subtitles[lang]; was == SubDownloaded || was == SubCleaned {
				result[lang] = was
			}
			hi[lang] = sidecarHI(side)
			continue
		}
		if embedded {
			result[lang] = SubEmbedded
			hi[lang] = s.trackHI(ctx, f, lang, track)
			continue
		}
		result[lang] = SubMissing
		ok, err := s.downloadSubtitle(ctx, m, f, lang)
		switch {
		case err != nil:
			s.Log.Warn("subtitle download", "file", filepath.Base(f.Path), "lang", lang, "err", err)
		case ok:
			result[lang] = SubDownloaded
			hi[lang] = sidecarHI(sidecarFor(f.Path, lang))
		}
	}
	// Other languages were added by hand; they stay as long as their file does.
	for lang, source := range f.Subtitles {
		if _, checked := result[lang]; checked || source == SubMissing {
			continue
		}
		if side := sidecarFor(f.Path, lang); side != "" {
			result[lang], hi[lang] = source, sidecarHI(side)
		}
	}
	if err := s.Store.SetFileSubtitlesHI(ctx, f.ID, hi); err != nil {
		return err
	}
	return s.Store.SetFileSubtitles(ctx, f.ID, result)
}

func (s *Service) downloadSubtitle(ctx context.Context, m store.Media, f store.File, lang string) (bool, error) {
	os := s.Subtitles()
	if os == nil || !os.Configured() {
		return false, nil
	}
	// One provider failing doesn't keep the others from supplying it.
	cands, err := os.Search(ctx, s.subtitleQuery(ctx, m, f, lang))
	good := subs.Pick(cands, subtitleVideo(f))
	if len(good) == 0 {
		s.Log.Debug("no subtitle matches well enough", "file", filepath.Base(f.Path), "lang", lang, "found", len(cands))
		return false, err
	}
	tried := map[string]bool{}
	for _, sub := range good {
		if tried[sub.Provider] {
			continue // one download per provider, to be gentle on them
		}
		tried[sub.Provider] = true
		data, derr := os.Download(ctx, sub)
		if derr != nil {
			err = errors.Join(err, derr)
			continue
		}
		return true, s.writeSubtitle(ctx, f, lang, data, sub)
	}
	return false, err
}

func (s *Service) subtitleQuery(ctx context.Context, m store.Media, f store.File, lang string) subs.Query {
	q := subs.Query{Language: lang, IMDBID: m.IMDBID, TMDBID: m.TMDBID, TVDBID: m.TVDBID}
	if f.Season != nil && f.Episode != nil {
		q.Season, q.Episode = *f.Season, *f.Episode
		eps, _ := s.Store.Episodes(ctx, m.ID)
		for _, e := range eps {
			if e.Season == q.Season && e.Episode == q.Episode {
				q.EpisodeTitle = e.Title
			}
		}
	}
	if h, err := subs.Hash(f.Path); err == nil {
		q.Hash = h
	}
	return q
}

// subtitleVideo describes a file for comparing subtitles with it.
func subtitleVideo(f store.File) subs.Video {
	return subs.Video{Names: []string{f.Release, filepath.Base(f.Path)}, Resolution: f.Resolution,
		Episode: f.Episode != nil, Special: f.Season != nil && *f.Season == 0}
}

// writeSubtitle puts a downloaded subtitle next to the video, without what is
// for the hearing-impaired if the settings say so. The original is kept then.
func (s *Service) writeSubtitle(ctx context.Context, f store.File, lang string, data []byte, sub subs.Subtitle) error {
	dst := subtitlePath(f, lang)
	original := subs.Clean(data, false)
	data = original
	_ = s.Store.DeleteSubtitleOriginal(ctx, f.ID, lang)
	if s.Settings().Subtitles.PreferNonHI && sub.HearingImpair {
		if data = subs.Clean(original, true); len(data) == 0 {
			data = original
		} else if !bytes.Equal(data, original) {
			o := store.SubtitleOriginal{Source: SubDownloaded, Path: dst, Data: original}
			if err := s.Store.SaveSubtitleOriginal(ctx, f.ID, lang, o); err != nil {
				return err
			}
		}
	}
	if err := writeFileAtomic(dst, data); err != nil {
		return err
	}
	s.Log.Info("subtitle downloaded", "file", filepath.Base(f.Path), "lang", lang, "provider", sub.Provider, "release", sub.Release,
		"score", sub.Score, "hashMatch", sub.HashMatch)
	s.mediaEvent(ctx, EventSubtitle, f.MediaID, lang+" · "+filepath.Base(dst))
	return nil
}

// Errors of choosing a subtitle by hand.
var (
	ErrSubtitleLanguage = errors.New("seer doesn't know this language")
	ErrNoProvider       = errors.New("turn on a subtitle provider in Settings first")
	ErrSubtitleExists   = errors.New("this file already has a subtitle in this language next to it")
)

// subtitleChoice checks that a subtitle in lang can be picked for a file. The
// language ends up in a file name, so only real codes are accepted.
func (s *Service) subtitleChoice(lang string) (SubtitleSearcher, error) {
	if !subs.ValidLanguage(lang) {
		return nil, ErrSubtitleLanguage
	}
	os := s.Subtitles()
	if os == nil || !os.Configured() {
		return nil, ErrNoProvider
	}
	return os, nil
}

// FindSubtitles lists the subtitles the providers have for a file, best match
// first. It fails only when none of them had any.
func (s *Service) FindSubtitles(ctx context.Context, f store.File, lang string) ([]subs.Subtitle, error) {
	os, err := s.subtitleChoice(lang)
	if err != nil {
		return nil, err
	}
	m, err := s.Store.Media(ctx, f.MediaID)
	if err != nil {
		return nil, err
	}
	found, err := os.Search(ctx, s.subtitleQuery(ctx, m, f, lang))
	if err != nil {
		if len(found) == 0 {
			return nil, err
		}
		s.Log.Warn("subtitle search", "file", filepath.Base(f.Path), "lang", lang, "err", err)
	}
	return subs.Rank(found, subtitleVideo(f)), nil
}

// ChooseSubtitle downloads the given subtitle for a file. It never replaces a
// subtitle that is already there.
func (s *Service) ChooseSubtitle(ctx context.Context, f store.File, lang string, sub subs.Subtitle) error {
	os, err := s.subtitleChoice(lang)
	if err != nil {
		return err
	}
	if sidecarFor(f.Path, lang) != "" {
		_ = s.setSubtitle(ctx, f.ID, lang, SubSidecar)
		return ErrSubtitleExists
	}
	data, err := os.Download(ctx, sub)
	if err != nil {
		return err
	}
	if err := s.writeSubtitle(ctx, f, lang, data, sub); err != nil {
		return err
	}
	return s.setSubtitle(ctx, f.ID, lang, SubDownloaded)
}

// setSubtitle records where one language comes from and keeps the others.
func (s *Service) setSubtitle(ctx context.Context, fileID int64, lang, source string) error {
	f, err := s.Store.File(ctx, fileID)
	if err != nil {
		return err
	}
	f.Subtitles[lang] = source
	if side := sidecarFor(f.Path, lang); side != "" {
		f.SubtitlesHI[lang] = sidecarHI(side)
		if err := s.Store.SetFileSubtitlesHI(ctx, fileID, f.SubtitlesHI); err != nil {
			return err
		}
	}
	return s.Store.SetFileSubtitles(ctx, fileID, f.Subtitles)
}

func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".seer-partial"
	if err := os.WriteFile(tmp, data, 0o664); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// SubtitleSweep checks new files and newly added languages, and retries missing subtitles once a day.
func (s *Service) SubtitleSweep(ctx context.Context) {
	files, err := s.Store.FilesMissingSubs(ctx, s.Now().Add(-24*time.Hour), s.SubtitleLanguages())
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
