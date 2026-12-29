package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/subs"
)

// Errors of managing the subtitles of a video.
var (
	ErrNoSubtitle      = errors.New("this subtitle is not there any more")
	ErrSubtitleInVideo = errors.New("this subtitle is inside the video, so it can't be deleted on its own")
	ErrNotSRT          = errors.New("this is not an SRT subtitle")
	ErrAlreadyCleaned  = errors.New("there is already a cleaned version of this subtitle next to the video")
)

// SubtitleItem is one subtitle of a video.
type SubtitleItem struct {
	// Key names it in requests: the path of the file from the folder of the
	// video, or "track:<number>".
	Key    string `json:"key"`
	Lang   string `json:"lang"`   // "" when the name doesn't tell
	Source string `json:"source"` // embedded, sidecar, downloaded, cleaned or edited
	Name   string `json:"name"`   // file name, or title of the track
	HI     bool   `json:"hi"`
	Forced bool   `json:"forced"`
	Text   bool   `json:"text"`  // it can be opened
	Lines  int    `json:"lines"` // how many it has, 0 when unknown
	// Downloaded is true for one seer downloaded, also after cleaning.
	Downloaded bool `json:"downloaded"`
	Loose      bool `json:"loose"` // not named after the video, so players don't find it
}

// sidecar is an .srt of a video.
type sidecar struct {
	path  string
	key   string // see SubtitleItem
	loose bool
	subs.NameInfo
}

// sidecars lists the .srt files named after a video.
func sidecars(video string) []sidecar {
	var out []sidecar
	base := len(trimExt(filepath.Base(video)))
	for _, x := range extrasOf(video) {
		name := filepath.Base(x.Path)
		if strings.EqualFold(filepath.Ext(name), ".srt") {
			out = append(out, sidecar{path: x.Path, key: name, NameInfo: subs.ParseSuffix(trimExt(name)[base:])})
		}
	}
	return out
}

var subtitleFolders = []string{"subs", "sub", "subtitles"}

// looseSubtitles lists the .srt files that came with a release without being
// named after the video: in its folder or in a Subs folder there. With more
// videos in the folder, only those in a Subs folder that name the video count.
func looseSubtitles(video string) []sidecar {
	dir := filepath.Dir(video)
	base := trimExt(filepath.Base(video))
	entries, _ := os.ReadDir(dir)
	videos := 0
	for _, e := range entries {
		if !e.IsDir() && videoExts[strings.ToLower(filepath.Ext(e.Name()))] {
			videos++
		}
	}
	single := videos == 1
	var out []sidecar
	add := func(sub string, all bool) {
		files, _ := os.ReadDir(filepath.Join(dir, sub))
		for _, e := range files {
			name := e.Name()
			named := strings.HasPrefix(name, base+".")
			if !e.Type().IsRegular() || !strings.EqualFold(filepath.Ext(name), ".srt") || !all && !named || sub == "" && named {
				continue
			}
			info := subs.ParseName(trimExt(name))
			if named {
				info = subs.ParseSuffix(trimExt(name)[len(base):])
			}
			out = append(out, sidecar{path: filepath.Join(dir, sub, name), key: filepath.ToSlash(filepath.Join(sub, name)), loose: true, NameInfo: info})
		}
	}
	if single {
		add("", true)
	}
	for _, e := range entries {
		if e.IsDir() && slices.Contains(subtitleFolders, strings.ToLower(e.Name())) {
			add(e.Name(), single)
			add(filepath.Join(e.Name(), base), true)
		}
	}
	return out
}

// rank tells which .srt of a language to use, the highest first. The one seer
// writes itself goes first, complete ones go before forced ones, and ordinary
// ones before those named as being for the hearing-impaired.
func (c sidecar) rank(video, lang string) int {
	switch {
	case c.path == subtitlePath(store.File{Path: video}, lang):
		return 5
	case c.Forced:
		return 2
	case c.HI:
		return 3
	}
	return 4
}

// sidecarFor returns the .srt next to a video in a language, if any.
func sidecarFor(video, lang string) string {
	best, bestRank := "", 0
	for _, c := range sidecars(video) {
		if !subs.SameLanguage(c.Lang, lang) {
			continue
		}
		if rank := c.rank(video, lang); rank > bestRank {
			best, bestRank = c.path, rank
		}
	}
	return best
}

func isForced(video, path string) bool {
	return slices.ContainsFunc(sidecars(video), func(c sidecar) bool { return c.path == path && c.Forced })
}

// originalKey is under what name the original of a cleaned subtitle is kept:
// the language for the file seer writes itself, else the file name.
func originalKey(f store.File, path, lang string) string {
	if lang != "" && path == subtitlePath(f, lang) {
		return lang
	}
	return fileKey(f, path)
}

func fileKey(f store.File, path string) string {
	rel, err := filepath.Rel(filepath.Dir(f.Path), path)
	if err != nil {
		return filepath.Base(path)
	}
	return filepath.ToSlash(rel)
}

func trackKey(t subs.Track) string { return "track:" + strconv.FormatInt(t.Number(), 10) }

// trackLang is the language of a track as in Settings, or else its own code.
func (s *Service) trackLang(t subs.Track) string {
	for _, l := range s.SubtitleLanguages() {
		if subs.SameLanguage(t.Language, l) {
			return l
		}
	}
	return subs.LanguageCode(t.Language)
}

// FileSubtitles lists all subtitles of a file, in any language.
func (s *Service) FileSubtitles(ctx context.Context, f store.File) []SubtitleItem {
	out := []SubtitleItem{}
	for _, c := range append(sidecars(f.Path), looseSubtitles(f.Path)...) {
		read := s.hiFiles.read(c.path)
		it := SubtitleItem{Key: c.key, Lang: c.Lang, Source: SubSidecar, Name: c.key,
			HI: read.hi, Forced: c.Forced, Text: true, Lines: read.lines, Loose: c.loose}
		if o, err := s.Store.SubtitleOriginal(ctx, f.ID, originalKey(f, c.path, c.Lang)); err == nil {
			it.Source = SubEdited
			if !o.Edited {
				it.Source, it.HI = SubCleaned, false // what is left in it was left on purpose
			}
			it.Downloaded = o.Source == SubDownloaded || s.Store.SubtitleDownloaded(ctx, subtitleHash(o.Data))
		} else if f.Subtitles[c.Lang] == SubDownloaded && c.path == subtitlePath(f, c.Lang) || s.Store.SubtitleDownloaded(ctx, read.hash) {
			it.Source, it.Downloaded = SubDownloaded, true
		}
		out = append(out, it)
	}
	tracks, err := subtitleTracks(f.Path)
	if err != nil {
		s.Log.Debug("read subtitle tracks", "file", f.Path, "err", err)
	}
	lines := map[int64]int{}
	if slices.ContainsFunc(tracks, func(t subs.Track) bool { return t.Text() && t.Lines == 0 }) && isMKV(f.Path) {
		if lines, err = subs.MKVLines(f.Path); err != nil {
			s.Log.Debug("count subtitles", "file", f.Path, "err", err)
		}
	}
	for _, t := range tracks {
		hi, known := f.SubtitlesHI[trackKey(t)]
		out = append(out, SubtitleItem{Key: trackKey(t), Lang: s.trackLang(t), Source: SubEmbedded, Name: t.Name,
			HI: hi || !known && t.MarkedHI(), Forced: t.Forced, Text: t.Text(), Lines: max(t.Lines, lines[t.Number()])})
	}
	return out
}

// hiFiles remembers what is known from the text of subtitle files, such as
// whether they are for the hearing-impaired, as long as they don't change.
type hiFiles struct {
	mu   sync.Mutex
	seen map[string]hiFile
}

type hiFile struct {
	size int64
	at   time.Time
	hi   bool
	hash string // see subtitleHash
	// lines is how many cues it has, and tags in how many of them there is
	// something for the hearing-impaired.
	lines, tags int
}

func (h *hiFiles) read(path string) hiFile {
	fi, err := os.Stat(path)
	if err != nil {
		return hiFile{}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if x, ok := h.seen[path]; ok && x.size == fi.Size() && x.at.Equal(fi.ModTime()) {
		return x
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return hiFile{}
	}
	cues := subs.ParseSRT(data)
	tags := subs.CountHI(cues)
	x := hiFile{fi.Size(), fi.ModTime(), subs.IsHI(tags, len(cues)), subtitleHash(data), len(cues), tags}
	if h.seen == nil || len(h.seen) > 20_000 {
		h.seen = map[string]hiFile{}
	}
	h.seen[path] = x
	return x
}

// findSidecar finds a file of a video by its key. Only names that are really
// there pass, so a key can't point elsewhere.
func findSidecar(f store.File, key string) (sidecar, bool) {
	for _, c := range append(sidecars(f.Path), looseSubtitles(f.Path)...) {
		if c.key == key {
			return c, true
		}
	}
	return sidecar{}, false
}

// subtitleHash recognises a subtitle by its text as it was downloaded.
func subtitleHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// DeleteSubtitle deletes a subtitle file next to a video, and what is kept of
// it from before cleaning. With block it is blacklisted too: seer doesn't
// download it by itself again, for any file or from any site.
func (s *Service) DeleteSubtitle(ctx context.Context, f store.File, key string, block bool) error {
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	if strings.HasPrefix(key, "track:") {
		return ErrSubtitleInVideo
	}
	c, ok := findSidecar(f, key)
	if !ok {
		return ErrNoSubtitle
	}
	if block {
		t, err := s.subtitleText(ctx, f, key)
		if err != nil {
			return err
		}
		if err := s.Store.BlockSubtitle(ctx, f, store.BlockedSubtitle{Hash: subtitleHash(t.Data), Lang: c.Lang, Name: key}); err != nil {
			return err
		}
	}
	if err := os.Remove(c.path); err != nil {
		return fmt.Errorf("delete the subtitle: %w", err)
	}
	if err := s.Store.DeleteSubtitleOriginal(ctx, f.ID, originalKey(f, c.path, c.Lang)); err != nil {
		return err
	}
	s.Log.Info("subtitle deleted", "file", c.path, "blacklisted", block)
	go s.jellyfinChanged([]string{filepath.Dir(f.Path)})
	return s.updateSubtitle(ctx, f.ID, c.Lang, "")
}

// AddSubtitle puts someone's own subtitle next to a video. It never replaces
// one that is there: it is called "Added" then.
func (s *Service) AddSubtitle(ctx context.Context, f store.File, lang string, data []byte) (string, error) {
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	if !subs.ValidLanguage(lang) {
		return "", ErrSubtitleLanguage
	}
	if len(subs.ParseSRT(data)) == 0 {
		return "", ErrNotSRT
	}
	if _, err := os.Stat(f.Path); err != nil {
		return "", err
	}
	dst := freeSubtitlePath(f, "Added", lang)
	if err := writeFileAtomic(dst, subs.Clean(data, false)); err != nil {
		return "", fmt.Errorf("write the subtitle: %w", err)
	}
	// A leftover original would belong to an earlier file of this name.
	_ = s.Store.DeleteSubtitleOriginal(ctx, f.ID, originalKey(f, dst, lang))
	s.Log.Info("subtitle added by hand", "file", dst)
	go s.jellyfinChanged([]string{filepath.Dir(f.Path)})
	return filepath.Base(dst), s.updateSubtitle(ctx, f.ID, lang, ownSource(f, dst, lang, SubSidecar))
}

var reNotLabel = regexp.MustCompile(`[^A-Za-z0-9 -]+`)

// freeSubtitlePath is "<video>.en.srt", or "<video>.<label>.en.srt" when there
// is one already. Jellyfin shows the label, so it tells them apart.
func freeSubtitlePath(f store.File, label, lang string) string {
	dst := subtitlePath(f, lang)
	label = reNotLabel.ReplaceAllString(label, "")
	for n := 1; ; n++ {
		if _, err := os.Lstat(dst); errors.Is(err, os.ErrNotExist) {
			return dst
		}
		name := label
		if n > 1 {
			name = fmt.Sprintf("%s %d", label, n)
		}
		dst = fmt.Sprintf("%s.%s.%s.srt", trimExt(f.Path), name, lang)
	}
}

// updateSubtitle records again where the subtitle of one language comes from,
// after its files changed. source is what is known about the file seer writes
// itself ("<video>.<lang>.srt"), "" when that didn't change.
func (s *Service) updateSubtitle(ctx context.Context, fileID int64, lang, source string) error {
	if lang == "" {
		return nil
	}
	f, err := s.Store.File(ctx, fileID)
	if err != nil {
		return err
	}
	// The language as it is in Settings, like "pt" for a file in "pt-br".
	wanted := s.SubtitleLanguages()
	if i := slices.IndexFunc(wanted, func(l string) bool { return subs.SameLanguage(lang, l) }); i >= 0 {
		lang = wanted[i]
	}
	side := sidecarFor(f.Path, lang)
	tracks, _ := subtitleTracks(f.Path)
	_, embedded := pickTrack(tracks, lang)
	switch {
	case side != "" && (!isForced(f.Path, side) || !embedded):
		was := f.Subtitles[lang]
		if side != subtitlePath(f, lang) {
			was = SubSidecar
		} else if source != "" {
			was = source
		} else if was != SubDownloaded && was != SubCleaned && was != SubEdited {
			was = SubSidecar
		}
		f.Subtitles[lang] = was
	case embedded:
		f.Subtitles[lang] = SubEmbedded
	case slices.Contains(wanted, lang):
		f.Subtitles[lang] = SubMissing
	default:
		delete(f.Subtitles, lang)
	}
	return s.Store.SetFileSubtitles(ctx, fileID, f.Subtitles)
}

var reHISuffix = regexp.MustCompile(`(?i)[._ -](hi|sdh|cc)\.srt$`)

// cleanedPath is where the cleaned version of a subtitle file goes: in its
// place, but without "sdh" in the name if that name is free.
func cleanedPath(c sidecar) string {
	if !c.HI {
		return c.path
	}
	plain := reHISuffix.ReplaceAllString(c.path, ".srt")
	if _, err := os.Lstat(plain); errors.Is(err, os.ErrNotExist) {
		return plain
	}
	return c.path
}
