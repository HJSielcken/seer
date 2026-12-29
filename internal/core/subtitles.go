package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/subs"
)

// Subtitle sources recorded per file and language.
const (
	SubEmbedded   = "embedded"
	SubSidecar    = "sidecar"
	SubDownloaded = "downloaded"
	SubCleaned    = "cleaned" // without what is for the hearing-impaired
	SubEdited     = "edited"  // with other changes
	SubMissing    = "missing"
)

// SubtitleSearcher finds subtitles on every provider that is switched on (an
// interface for tests).
type SubtitleSearcher interface {
	Configured() bool
	Search(ctx context.Context, q subs.Query) ([]subs.Subtitle, error)
	SearchEach(ctx context.Context, q subs.Query, on func(subs.Progress))
	Download(ctx context.Context, sub subs.Subtitle) ([]byte, error)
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
	return s.processSubtitles(ctx, f, true)
}

func (s *Service) processSubtitles(ctx context.Context, f store.File, fetch bool) error {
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
	s.forgetOriginals(ctx, f)
	hi := map[string]bool{}
	for _, t := range tracks {
		if t.Text() && slices.ContainsFunc(langs, func(l string) bool { return subs.SameLanguage(t.Language, l) }) {
			hi[trackKey(t)] = s.trackHI(ctx, f, t)
		}
	}
	if err := s.Store.SetFileSubtitlesHI(ctx, f.ID, hi); err != nil {
		return err
	}
	result := map[string]string{}
	for _, lang := range langs {
		side := sidecarFor(f.Path, lang)
		_, embedded := pickTrack(tracks, lang)
		// Players prefer the file next to the video.
		if side != "" && (!isForced(f.Path, side) || !embedded) {
			result[lang] = SubSidecar
			if was := f.Subtitles[lang]; was == SubDownloaded || was == SubCleaned || was == SubEdited {
				result[lang] = was
			}
			continue
		}
		if embedded {
			result[lang] = SubEmbedded
			continue
		}
		result[lang] = SubMissing
		if !fetch {
			continue
		}
		ok, err := s.downloadSubtitle(ctx, m, f, lang)
		switch {
		case err != nil:
			s.Log.Warn("subtitle download", "file", filepath.Base(f.Path), "lang", lang, "err", err)
		case ok:
			result[lang] = SubDownloaded
		}
	}
	// Other languages were added by hand; they stay as long as their file does.
	for lang, source := range f.Subtitles {
		if _, checked := result[lang]; !checked && source != SubMissing && sidecarFor(f.Path, lang) != "" {
			result[lang] = source
		}
	}
	return s.Store.SetFileSubtitles(ctx, f.ID, result)
}

// forgetOriginals drops what is kept from before cleaning for files that are
// gone.
func (s *Service) forgetOriginals(ctx context.Context, f store.File) {
	keys, err := s.Store.SubtitleOriginalKeys(ctx, f.ID)
	if err != nil {
		return
	}
	for _, c := range append(sidecars(f.Path), looseSubtitles(f.Path)...) {
		keys = slices.DeleteFunc(keys, func(k string) bool { return k == originalKey(f, c.path, c.Lang) })
	}
	for _, k := range keys {
		_ = s.Store.DeleteSubtitleOriginal(ctx, f.ID, k)
	}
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
		s.Log.Info("no subtitle matches well enough", "file", filepath.Base(f.Path), "lang", lang, "found", len(cands))
		return false, err
	}
	tried := map[string]bool{}
	for _, sub := range good {
		if tried[sub.Provider] {
			continue // one download per provider, to be gentle on them
		}
		data, hash, derr := s.fetchSubtitle(ctx, os, sub)
		if derr != nil {
			tried[sub.Provider] = true
			err = errors.Join(err, derr)
			continue
		}
		if hash == "" {
			continue
		}
		if err := s.writeSubtitle(ctx, f, lang, subtitlePath(f, lang), data, sub); err != nil {
			return true, err
		}
		s.rememberScore(ctx, f, lang, subtitlePath(f, lang), sub, s.Now())
		return true, nil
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
func (s *Service) writeSubtitle(ctx context.Context, f store.File, lang, dst string, data []byte, sub subs.Subtitle) error {
	key := originalKey(f, dst, lang)
	original := subs.Clean(data, false)
	data = original
	_ = s.Store.DeleteSubtitleOriginal(ctx, f.ID, key)
	_ = s.Store.DeleteSubtitleScore(ctx, f.ID, lang) // one chosen by hand stays
	if s.Settings().Subtitles.PreferNonHI && (sub.HearingImpair || textHI(original)) {
		if data = subs.Clean(original, true); len(data) == 0 {
			data = original
		} else if !bytes.Equal(data, original) {
			o := store.SubtitleOriginal{Source: SubDownloaded, Path: dst, Data: original}
			if err := s.Store.SaveSubtitleOriginal(ctx, f.ID, key, o); err != nil {
				return err
			}
		}
	}
	if err := writeFileAtomic(dst, data); err != nil {
		return err
	}
	s.Log.Info("subtitle downloaded", "file", filepath.Base(f.Path), "lang", lang, "provider", sub.Provider, "release", sub.Release,
		"score", sub.Score, "hashMatch", sub.HashMatch)
	text := languageName(lang)
	if f.Season != nil {
		var eps []int
		if f.Episode != nil {
			eps = []int{*f.Episode}
		}
		part := partName(f.Season, eps)
		text += ", for " + strings.ToLower(part[:1]) + part[1:]
	}
	s.mediaEvent(ctx, EventSubtitle, f.MediaID, lang+" · "+filepath.Base(dst), text)
	return nil
}

// textHI tells from its text whether a subtitle is for the hearing-impaired:
// the sites don't always say so.
func textHI(data []byte) bool {
	cues := subs.ParseSRT(data)
	return subs.IsHI(subs.CountHI(cues), len(cues))
}

// Errors of choosing a subtitle by hand.
var (
	ErrSubtitleLanguage = errors.New("seer doesn't know this language")
	ErrNoProvider       = errors.New("turn on a subtitle site in Settings first")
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

// FoundSubtitle is a subtitle on one of the sites, with what its name says.
type FoundSubtitle struct {
	subs.Subtitle
	Source string `json:"source"` // like "webdl", see release.Info
	Group  string `json:"group"`  // who made the release, when it names one
}

// SubtitleSearch is what a search for subtitles has found so far.
type SubtitleSearch struct {
	Subtitles []FoundSubtitle `json:"subtitles"`
	Errors    []string        `json:"errors"`
	Sites     int             `json:"sites"`   // how many are asked
	Waiting   []string        `json:"waiting"` // those that haven't answered yet; empty when it is done
}

// FindSubtitles lists the subtitles the providers have for a file, best match
// first. With words it looks for those instead (see subs.Query). on (which may
// be nil) gets what there is each time a provider is done, the last one
// included.
func (s *Service) FindSubtitles(ctx context.Context, f store.File, lang, words string, on func(SubtitleSearch)) (SubtitleSearch, error) {
	var st SubtitleSearch
	sites, err := s.subtitleChoice(lang)
	if err != nil {
		return st, err
	}
	m, err := s.Store.Media(ctx, f.MediaID)
	if err != nil {
		return st, err
	}
	q := s.subtitleQuery(ctx, m, f, lang)
	q.Words, q.Titles = strings.TrimSpace(words), append([]string{m.Title, m.OriginalTitle}, m.AltTitles...)
	if m.Year > 0 {
		q.Titles = append(q.Titles, strconv.Itoa(m.Year))
	}
	sites.SearchEach(ctx, q, func(p subs.Progress) {
		st = SubtitleSearch{Subtitles: []FoundSubtitle{}, Errors: errStrings(p.Errors), Sites: p.Sites, Waiting: p.Waiting}
		for _, sub := range subs.Rank(p.Found, subtitleVideo(f)) {
			blocked, berr := s.Store.SubtitleIDBlocked(ctx, sub.Provider, sub.ID)
			if berr != nil {
				err = berr
			}
			sub.Blocked = blocked
			found := FoundSubtitle{Subtitle: sub}
			found.Source, found.Group = describeSubtitle(sub.Release)
			st.Subtitles = append(st.Subtitles, found)
		}
		if on != nil && err == nil {
			on(st)
		}
	})
	for _, e := range st.Errors {
		s.Log.Warn("subtitle search", "file", filepath.Base(f.Path), "lang", lang, "err", e)
	}
	return st, err
}

// describeSubtitle reads the source and the group from the names of the
// releases a subtitle is for. With several there is no single group.
func describeSubtitle(names string) (source, group string) {
	list := strings.Split(names, "\n")
	for _, name := range list {
		info := release.Parse(name)
		if source == "" {
			source = info.Source
		}
		if i := strings.LastIndex(strings.ToLower(name), info.Group); len(list) == 1 && info.Group != "" && i >= 0 && i+len(info.Group) <= len(name) {
			group = name[i : i+len(info.Group)]
		}
	}
	if n := len(group) - len("forced"); n > 0 && strings.EqualFold(group[n:], "forced") {
		group = group[:n] // stuck to the name, see subs.Subtitle.Forced
	}
	return source, group
}

// ChooseSubtitle downloads the given subtitle for a file. It never replaces a
// subtitle that is already there. A blacklisted one is no longer so when it is
// chosen by hand. It returns the key of the new one.
func (s *Service) ChooseSubtitle(ctx context.Context, f store.File, lang string, sub subs.Subtitle) (string, error) {
	os, err := s.subtitleChoice(lang)
	if err != nil {
		return "", err
	}
	data, err := os.Download(ctx, sub)
	if err != nil {
		return "", err
	}
	hash := subtitleHash(subs.Clean(data, false))
	if err := errors.Join(s.Store.SaveSubtitleID(ctx, sub.Provider, sub.ID, hash, sub.Release), s.Store.UnblockSubtitle(ctx, hash)); err != nil {
		return "", err
	}
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	dst := freeSubtitlePath(f, sub.Provider, lang)
	if err := s.writeSubtitle(ctx, f, lang, dst, data, sub); err != nil {
		return "", err
	}
	go s.jellyfinChanged([]string{filepath.Dir(f.Path)})
	return filepath.Base(dst), s.updateSubtitle(ctx, f.ID, lang, ownSource(f, dst, lang, SubDownloaded))
}

func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".seer-partial"
	if err := os.WriteFile(tmp, data, 0o664); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// SubtitleSweep checks new files and newly added languages, and retries missing
// subtitles once a day. For files seer only found it just looks what is there.
func (s *Service) SubtitleSweep(ctx context.Context) {
	files, err := s.Store.FilesMissingSubs(ctx, s.Now().Add(-24*time.Hour), s.SubtitleLanguages())
	if err != nil {
		s.Log.Warn("subtitle sweep", "err", err)
		return
	}
	start, failed := time.Now(), 0
	var last error
	for _, f := range files {
		if ctx.Err() != nil {
			return
		}
		if err := s.processSubtitles(ctx, f, !f.Found); err != nil {
			s.Log.Debug("subtitles", "file", f.Path, "err", err)
			failed++
			last = fmt.Errorf("%s: %w", filepath.Base(f.Path), err)
		}
	}
	if failed > 0 {
		s.Log.Warn("looked for subtitles", "files", len(files), "failed", failed, "seconds", inSeconds(time.Since(start)), "last", last)
	} else if len(files) > 0 {
		s.Log.Info("looked for subtitles", "files", len(files), "seconds", inSeconds(time.Since(start)))
	}
}
