package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/subs"
)

// Errors of looking at and cleaning a subtitle.
var (
	ErrNothingToClean  = errors.New("this subtitle has no hearing-impaired tags")
	ErrNotCleaned      = errors.New("this subtitle was not cleaned")
	ErrSubtitleChanged = errors.New("this subtitle has changed, open it again")
	ErrSubtitleReading = errors.New("the subtitle is still being read from the video")
)

// SubtitleView is a subtitle to look at, with what cleaning takes out.
type SubtitleView struct {
	Name string `json:"name"` // of the file or the track
	// Reading is true while a track is still being read from the video, with
	// Progress from 0 to 1. Everything below is empty then.
	Reading  bool    `json:"reading"`
	Progress float64 `json:"progress"`

	HI      bool `json:"hi"`
	Tagged  int  `json:"tagged"`  // cues with something to take out
	Cleaned bool `json:"cleaned"` // the cleaned version is in use
	Edited  bool `json:"edited"`  // so is one with other changes; Tagged counts those too
	Retimed int  `json:"retimed"` // cues that show at another time than in the original
	// Live is true for a track in a torrent that comes in: Cues are those so far, and
	// cleaning goes for the later ones too.
	Live bool      `json:"live,omitempty"`
	Cues []CueView `json:"cues"`
}

// CueView is one cue; Clean and Parts are only there when cleaning changes it.
type CueView struct {
	Start string      `json:"start"`
	Text  string      `json:"text"`
	Clean string      `json:"clean,omitempty"`
	Parts []subs.Part `json:"parts,omitempty"`
	// Kept is true for a tagged cue that was left as it is when cleaning.
	Kept bool `json:"kept,omitempty"`
}

func subtitlePath(f store.File, lang string) string {
	return strings.TrimSuffix(f.Path, filepath.Ext(f.Path)) + "." + lang + ".srt"
}

func isMKV(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".mkv" || ext == ".webm"
}

func subtitleTracks(path string) ([]subs.Track, error) {
	if isMKV(path) {
		return subs.MKVSubtitleTracks(path)
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v", ".mov":
		return subs.MP4SubtitleTracks(path)
	}
	return nil, nil
}

// pickTrack picks the track of a language: text before pictures, and ordinary
// ones before those for the hearing-impaired. Forced tracks don't count.
func pickTrack(tracks []subs.Track, lang string) (subs.Track, bool) {
	best, bestRank := subs.Track{}, 0
	for _, t := range tracks {
		if t.Forced || !subs.SameLanguage(t.Language, lang) {
			continue
		}
		rank := 1
		if t.Text() {
			rank += 2
		}
		if !t.MarkedHI() {
			rank++
		}
		if rank > bestRank {
			best, bestRank = t, rank
		}
	}
	return best, bestRank > 0
}

// trackHI tells whether a track inside the video is for the hearing-impaired.
// Many are without saying so, so it looks at the text where that is quick.
func (s *Service) trackHI(ctx context.Context, f store.File, t subs.Track) bool {
	var cues []subs.Cue
	var err error
	if t.Codec == "tx3g" {
		cues, err = subs.MP4Text(ctx, f.Path, t)
	} else {
		cues, err = subs.MKVIndexedText(ctx, f.Path, t)
	}
	if err == nil && len(cues) > 0 {
		return subs.IsHI(subs.CountHI(cues), len(cues))
	}
	// Opening the track can have shown it without a mark.
	return t.MarkedHI() || f.SubtitlesHI[trackKey(t)]
}

// subtitleText is a subtitle before cleaning.
type subtitleText struct {
	store.SubtitleOriginal
	name     string
	lang     string
	cues     []subs.Cue
	cleaned  bool
	now      []subs.Cue // the cleaned version, as it is on disk
	progress float64    // of ErrSubtitleReading
	sidecar  sidecar    // when it is a file
	forced   bool       // a track with only the foreign parts
}

// subtitleText finds a subtitle of a file by its key.
func (s *Service) subtitleText(ctx context.Context, f store.File, key string) (subtitleText, error) {
	var t subtitleText
	if number, ok := strings.CutPrefix(key, "track:"); ok {
		return s.trackText(ctx, f, number)
	}
	c, ok := findSidecar(f, key)
	if !ok {
		return t, ErrNoSubtitle
	}
	t.name, t.lang, t.sidecar = key, c.Lang, c
	o, err := s.Store.SubtitleOriginal(ctx, f.ID, originalKey(f, c.path, c.Lang))
	if err == nil {
		t.SubtitleOriginal, t.cleaned = o, true
		t.cues = subs.ParseSRT(o.Data)
		data, err := os.ReadFile(c.path)
		t.now = subs.ParseSRT(data)
		return t, err
	}
	if !errors.Is(err, store.ErrNotFound) {
		return t, err
	}
	if t.Data, err = os.ReadFile(c.path); err != nil {
		return t, err
	}
	t.Source, t.Path = SubSidecar, c.path
	if f.Subtitles[c.Lang] == SubDownloaded && c.path == subtitlePath(f, c.Lang) {
		t.Source = SubDownloaded
	}
	t.cues = subs.ParseSRT(t.Data)
	return t, nil
}

func (s *Service) trackText(ctx context.Context, f store.File, number string) (subtitleText, error) {
	t := subtitleText{SubtitleOriginal: store.SubtitleOriginal{Source: SubEmbedded}}
	tracks, err := subtitleTracks(f.Path)
	i := slices.IndexFunc(tracks, func(x subs.Track) bool { return trackKey(x) == "track:"+number })
	if i < 0 {
		if err != nil {
			return t, err
		}
		return t, ErrNoSubtitle
	}
	track := tracks[i]
	t.lang, t.forced = s.trackLang(track), track.Forced
	t.name = "Track in the video"
	if track.Name != "" {
		t.name += ": " + track.Name
	}
	if !track.Text() {
		return t, subs.ErrNotText
	}
	t.cues, t.progress, err = s.readTrack(ctx, f.Path, track)
	t.Data = subs.FormatSRT(t.cues)
	return t, err
}

// ViewSubtitle shows a subtitle of a file and what cleaning takes out.
func (s *Service) ViewSubtitle(ctx context.Context, f store.File, key string) (SubtitleView, error) {
	t, err := s.subtitleText(ctx, f, key)
	v := SubtitleView{Name: t.name, Cleaned: t.cleaned, Edited: t.Edited, Cues: []CueView{}}
	if errors.Is(err, ErrSubtitleReading) {
		v.Reading, v.Progress = true, t.progress
		return v, nil
	}
	if err != nil {
		return v, err
	}
	if t.Edited {
		v.Cues, v.Tagged, v.Retimed = editedCues(t.cues, t.now)
		return v, nil
	}
	now := t.now
	for _, c := range t.cues {
		clean, parts := subs.StripHI(c.Text)
		kept := false
		if t.cleaned { // what was done then, by other rules or with cues left as they were
			was := ""
			if len(now) > 0 && now[0].Timing == c.Timing {
				was, now = now[0].Text, now[1:]
			}
			switch {
			case sameText(was, c.Text):
				kept, parts = parts != nil, nil
			case parts == nil || !sameText(was, clean):
				clean, parts = was, []subs.Part{{Text: c.Text, Removed: was == ""}}
			}
		}
		start, _, _ := strings.Cut(c.Timing, " ")
		cv := CueView{Start: start, Text: c.Text, Kept: kept}
		if parts != nil {
			v.Tagged++
			cv.Clean, cv.Parts = clean, parts
		}
		v.Cues = append(v.Cues, cv)
	}
	v.HI = subs.IsHI(v.Tagged, len(t.cues))
	if hi, known := f.SubtitlesHI[key]; t.Source == SubEmbedded && !t.cleaned && (!known || hi != v.HI) {
		f.SubtitlesHI[key] = v.HI // now it is known for certain
		_ = s.Store.SetFileSubtitlesHI(ctx, f.ID, f.SubtitlesHI)
	}
	return v, nil
}

var reFont = regexp.MustCompile(`(?i)</?font[^>]*>`)

// sameText compares cues apart from spaces and font tags, which every
// subtitle seer writes loses.
func sameText(a, b string) bool {
	plain := func(s string) string { return strings.Join(strings.Fields(reFont.ReplaceAllString(s, "")), " ") }
	return plain(a) == plain(b)
}

// CleanSubtitle switches to the cleaned version of a subtitle. A file is
// replaced by it; for a track inside the video it is put next to the video,
// where players go for it first. The original is kept for RestoreSubtitle.
// The cues with an index in keep are left as they are. It returns the key of
// the cleaned file.
func (s *Service) CleanSubtitle(ctx context.Context, f store.File, key string, keep []int) (string, error) {
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	t, err := s.subtitleText(ctx, f, key)
	if err != nil {
		return "", err
	}
	left := slices.Clone(t.cues)
	for _, i := range keep {
		if i < 0 || i >= len(left) {
			return "", ErrSubtitleChanged
		}
		left[i].Text = ""
	}
	if t.cleaned || subs.CountHI(left) == 0 {
		return "", ErrNothingToClean
	}
	data := subs.CleanExcept(t.Data, keep)
	if len(data) == 0 {
		return "", errors.New("nothing is left of this subtitle without its tags")
	}
	var dst string
	if t.Source == SubEmbedded {
		if !subs.ValidLanguage(t.lang) {
			return "", ErrSubtitleLanguage
		}
		if made, err := s.madeFromTrack(ctx, f, t.Data); err != nil {
			return "", err
		} else if made {
			return "", ErrAlreadyCleaned
		}
		dst = freeSubtitlePath(f, "Cleaned", t.lang)
	} else {
		dst = cleanedPath(t.sidecar)
	}
	ok := originalKey(f, dst, t.lang)
	if err := s.Store.SaveSubtitleOriginal(ctx, f.ID, ok, t.SubtitleOriginal); err != nil {
		return "", err
	}
	if err := writeFileAtomic(dst, data); err != nil {
		_ = s.Store.DeleteSubtitleOriginal(ctx, f.ID, ok)
		return "", fmt.Errorf("write the cleaned subtitle: %w", err)
	}
	if t.Path != "" && t.Path != dst { // like "movie.en.sdh.srt"
		if err := os.Remove(t.Path); err != nil {
			s.Log.Warn("remove uncleaned subtitle", "file", t.Path, "err", err)
		}
	}
	s.Log.Info("subtitle cleaned", "file", filepath.Base(dst), "from", t.Source)
	go s.jellyfinChanged([]string{filepath.Dir(f.Path)})
	s.tellSubtitle(f, key, fileKey(f, dst))
	return fileKey(f, dst), s.updateSubtitle(ctx, f.ID, t.lang, ownSource(f, dst, t.lang, SubCleaned))
}

// RestoreSubtitle goes back to the subtitle from before cleaning and editing.
func (s *Service) RestoreSubtitle(ctx context.Context, f store.File, key string) error {
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	c, ok := findSidecar(f, key)
	if !ok {
		return ErrNoSubtitle
	}
	original := originalKey(f, c.path, c.Lang)
	o, err := s.Store.SubtitleOriginal(ctx, f.ID, original)
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotCleaned
	}
	if err != nil {
		return err
	}
	if o.Path != "" {
		if err := writeFileAtomic(o.Path, o.Data); err != nil {
			return fmt.Errorf("write the original subtitle: %w", err)
		}
	}
	if c.path != o.Path {
		if err := os.Remove(c.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := s.Store.DeleteSubtitleOriginal(ctx, f.ID, original); err != nil {
		return err
	}
	go s.jellyfinChanged([]string{filepath.Dir(f.Path)})
	now := ""
	if o.Path != "" {
		now = fileKey(f, o.Path)
	}
	s.tellSubtitle(f, key, now)
	return s.updateSubtitle(ctx, f.ID, c.Lang, ownSource(f, o.Path, c.Lang, o.Source))
}

// ownSource is source for the file seer writes itself, and "" for others.
func ownSource(f store.File, path, lang, source string) string {
	if path == subtitlePath(f, lang) {
		return source
	}
	return ""
}

// trackRead is a subtitle track being read, or read before.
type trackRead struct {
	key      string
	done     chan struct{}
	progress atomic.Uint64 // thousandths
	cues     []subs.Cue
	err      error
}

// How long a request waits for a track, and how many read ones are kept.
const (
	trackWait  = 5 * time.Second
	tracksKept = 200 // a whole season with several each, some 100 kB per track
)

// readTrack reads a track in the background, because a large video without an
// index takes minutes. Until it is done it returns ErrSubtitleReading and how
// far it is.
func (s *Service) readTrack(ctx context.Context, path string, t subs.Track) ([]subs.Cue, float64, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, 0, err
	}
	key := fmt.Sprintf("%s|%d|%d|%+v", path, fi.Size(), fi.ModTime().UnixNano(), t)
	s.tracksMu.Lock()
	i := slices.IndexFunc(s.tracks, func(r *trackRead) bool { return r.key == key })
	var r *trackRead
	if i >= 0 {
		r = s.tracks[i]
	} else {
		r = &trackRead{key: key, done: make(chan struct{})}
		s.tracks = append(s.tracks, r)
		if len(s.tracks) > tracksKept {
			s.tracks = s.tracks[1:]
		}
		go s.runTrackRead(r, path, t)
	}
	s.tracksMu.Unlock()

	select {
	case <-r.done:
		if r.err != nil { // the next look tries again
			s.tracksMu.Lock()
			s.tracks = slices.DeleteFunc(s.tracks, func(x *trackRead) bool { return x == r })
			s.tracksMu.Unlock()
		}
		return r.cues, 1, r.err
	case <-time.After(trackWait):
		return nil, float64(r.progress.Load()) / 1000, ErrSubtitleReading
	case <-ctx.Done():
		return nil, 0, ctx.Err()
	}
}

func (s *Service) runTrackRead(r *trackRead, path string, t subs.Track) {
	defer close(r.done)
	s.trackSlot <- struct{}{} // one at a time, the disk has other work
	defer func() { <-s.trackSlot }()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	if t.Codec == "tx3g" {
		r.cues, r.err = subs.MP4Text(ctx, path, t)
	} else {
		r.cues, r.err = subs.MKVText(ctx, path, t, func(p float64) { r.progress.Store(uint64(p * 1000)) })
	}
	if r.err != nil {
		s.Log.Warn("read subtitles from the video", "file", path, "err", r.err)
	}
}
