package core

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/subs"
)

// Errors of editing a subtitle.
var (
	ErrNothingLeft = errors.New("nothing would be left of this subtitle")
	ErrNotEdited   = errors.New("this subtitle was not edited")
	ErrNoLanguage  = errors.New("this file has no subtitle in this language")
	ErrReplaced    = errors.New("there is already a changed version of this subtitle next to the video: change that one")
)

// EditableSubtitle is a subtitle as it is in use now, to read and edit.
type EditableSubtitle struct {
	Key, Lang string
	Edited    bool
	// Replaced is a track inside the video with a changed version next to it.
	Replaced bool
	// Version changes with every change to the text.
	Version string
	Cues    []subs.Cue // without empty ones, so their places stay the same after writing them
	// Progress is how far reading the video is, with ErrSubtitleReading.
	Progress float64
}

// SubtitleFiles lists the files of a title in the order of their episodes:
// one by its id, those of a season or an episode, or all of a movie.
func (s *Service) SubtitleFiles(ctx context.Context, m store.Media, id int64, season *int, episode int) ([]store.File, error) {
	files, err := s.Store.Files(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	known := map[EpisodeKey]bool{}
	if m.Type == "tv" && id == 0 {
		if season == nil {
			return nil, badInput("say which season")
		}
		eps, err := s.Store.Episodes(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		for _, e := range eps {
			known[EpisodeKey{e.Season, e.Episode}] = true
		}
	}
	var out []store.File
	for _, f := range files {
		fits := id == 0 || f.ID == id
		if m.Type == "tv" && id == 0 {
			fits = slices.ContainsFunc(fileEpisodes(f, known), func(k EpisodeKey) bool {
				return k.Season == *season && (episode == 0 || k.Episode == episode)
			})
		}
		if fits {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return nil, badInput("seer has no such file of " + titleYear(m.Title, m.Year))
	}
	slices.SortStableFunc(out, func(a, b store.File) int {
		if a.Episode == nil || b.Episode == nil {
			return strings.Compare(a.Path, b.Path)
		}
		return *a.Episode - *b.Episode
	})
	return out, nil
}

// pickSubtitle is the key of the subtitle that players show in a language:
// the file next to the video, or else the track inside it. Without a language
// it is the first one of Settings that the file has.
func (s *Service) pickSubtitle(f store.File, lang string) (string, error) {
	langs := []string{lang}
	if lang == "" {
		langs = append(s.SubtitleLanguages(), "en")
	}
	tracks, err := subtitleTracks(f.Path)
	for _, l := range langs {
		side := sidecarFor(f.Path, l)
		t, embedded := pickTrack(tracks, l)
		if side != "" && (!isForced(f.Path, side) || !embedded) {
			return fileKey(f, side), nil
		}
		if embedded {
			return trackKey(t), nil
		}
	}
	if err != nil {
		return "", err
	}
	return "", ErrNoLanguage
}

// SubtitlesIn lists every subtitle of a file in one language, the one players
// show first. Without a language it is the first one of Settings that the file
// has. With an error it can still list those next to the video.
func (s *Service) SubtitlesIn(f store.File, lang string) ([]SubtitleItem, error) {
	langs := []string{lang}
	if lang == "" {
		langs = append(s.SubtitleLanguages(), "en")
	}
	tracks, err := subtitleTracks(f.Path)
	if err != nil {
		err = fmt.Errorf("seer can't look for subtitles inside the video: %w", err)
	}
	for _, l := range langs {
		var out []SubtitleItem
		for _, c := range append(sidecars(f.Path), looseSubtitles(f.Path)...) {
			if subs.SameLanguage(c.Lang, l) {
				out = append(out, SubtitleItem{Key: c.key, Lang: c.Lang, Source: SubSidecar, Name: c.key, Forced: c.Forced, Text: true, Loose: c.loose})
			}
		}
		for _, t := range tracks {
			if subs.SameLanguage(t.Language, l) {
				out = append(out, SubtitleItem{Key: trackKey(t), Lang: s.trackLang(t), Source: SubEmbedded, Name: t.Name, Forced: t.Forced, Text: t.Text()})
			}
		}
		if len(out) == 0 {
			continue
		}
		first, _ := s.pickSubtitle(f, l)
		if i := slices.IndexFunc(out, func(x SubtitleItem) bool { return x.Key == first }); i > 0 {
			x := out[i]
			out = slices.Insert(slices.Delete(out, i, i+1), 0, x)
		}
		return out, err
	}
	return nil, cmp.Or(err, ErrNoLanguage)
}

// EditableSubtitle reads a subtitle of a file: by its key, or else the one in
// use in a language.
func (s *Service) EditableSubtitle(ctx context.Context, f store.File, key, lang string) (EditableSubtitle, error) {
	e, _, err := s.editable(ctx, f, key, lang)
	return e, err
}

func (s *Service) editable(ctx context.Context, f store.File, key, lang string) (EditableSubtitle, subtitleText, error) {
	var err error
	if key == "" {
		if key, err = s.pickSubtitle(f, lang); err != nil {
			return EditableSubtitle{}, subtitleText{}, err
		}
	}
	t, err := s.subtitleText(ctx, f, key)
	e := EditableSubtitle{Key: key, Lang: t.lang, Edited: t.Edited, Progress: t.progress}
	if err != nil {
		return e, t, err
	}
	cues := t.cues
	if t.cleaned {
		cues = t.now
	}
	for _, c := range cues {
		if strings.TrimSpace(c.Text) != "" {
			e.Cues = append(e.Cues, c)
		}
	}
	if len(e.Cues) == 0 {
		return e, t, ErrNotSRT
	}
	if strings.HasPrefix(key, "track:") {
		e.Replaced = s.replaced(ctx, f, t.Data)
	}
	e.Version = subtitleVersion(e.Cues)
	return e, t, nil
}

func subtitleVersion(cues []subs.Cue) string { return subtitleHash(subs.FormatSRT(cues))[:12] }

// EditSubtitle changes the text of a subtitle: change gets it as it is now and
// returns the cues as they have to be. An empty one is taken out. Like
// cleaning, it replaces a file and puts what was a track next to the video,
// and the original is kept for RestoreSubtitle. It returns what is in use then.
func (s *Service) EditSubtitle(ctx context.Context, f store.File, key, lang string, change func(EditableSubtitle) ([]subs.Cue, error)) (EditableSubtitle, error) {
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	e, t, err := s.editable(ctx, f, key, lang)
	if err != nil {
		return e, err
	}
	was := e
	was.Cues = slices.Clone(e.Cues)
	cues, err := change(was)
	if err != nil || slices.Equal(cues, e.Cues) {
		return e, err
	}
	cues = slices.DeleteFunc(slices.Clone(cues), func(c subs.Cue) bool { return strings.TrimSpace(c.Text) == "" })
	if len(cues) == 0 {
		return e, ErrNothingLeft
	}
	dst := t.sidecar.path
	if strings.HasPrefix(e.Key, "track:") {
		if !subs.ValidLanguage(t.lang) {
			return e, ErrSubtitleLanguage
		}
		if made, err := s.madeFromTrack(ctx, f, t.Data); err != nil {
			return e, err
		} else if made {
			return e, ErrReplaced
		}
		dst = freeSubtitlePath(f, "Edited", t.lang)
		if main, _ := s.pickSubtitle(f, t.lang); t.forced || main != e.Key {
			dst = secondSubtitlePath(f, t.lang, t.forced)
		}
	}
	ok, original := originalKey(f, dst, t.lang), t.SubtitleOriginal
	original.Edited = true
	if err := s.Store.SaveSubtitleOriginal(ctx, f.ID, ok, original); err != nil {
		return e, err
	}
	if err := writeFileAtomic(dst, subs.FormatSRT(cues)); err != nil {
		if t.cleaned {
			_ = s.Store.SaveSubtitleOriginal(ctx, f.ID, ok, t.SubtitleOriginal)
		} else {
			_ = s.Store.DeleteSubtitleOriginal(ctx, f.ID, ok)
		}
		return e, fmt.Errorf("write the edited subtitle: %w", err)
	}
	s.Log.Info("subtitle edited", "file", filepath.Base(dst))
	go s.jellyfinChanged([]string{filepath.Dir(f.Path)})
	s.tellSubtitle(f, e.Key, fileKey(f, dst))
	e.Key, e.Edited, e.Cues, e.Version = fileKey(f, dst), true, cues, subtitleVersion(cues)
	return e, s.updateSubtitle(ctx, f.ID, t.lang, ownSource(f, dst, t.lang, SubEdited))
}

// RestoreEdited goes back to the subtitle from before it was edited, and from
// before it was cleaned if it was.
func (s *Service) RestoreEdited(ctx context.Context, f store.File, key, lang string) (string, error) {
	if key == "" {
		var err error
		if key, err = s.pickSubtitle(f, lang); err != nil {
			return "", err
		}
	}
	c, ok := findSidecar(f, key)
	if !ok {
		return key, ErrNotEdited
	}
	o, err := s.Store.SubtitleOriginal(ctx, f.ID, originalKey(f, c.path, c.Lang))
	if errors.Is(err, store.ErrNotFound) || err == nil && !o.Edited {
		return key, ErrNotEdited
	}
	if err != nil {
		return key, err
	}
	return key, s.RestoreSubtitle(ctx, f, key)
}

// madeFromTrack tells whether there is a file next to the video already that
// was made from a track with this text.
func (s *Service) madeFromTrack(ctx context.Context, f store.File, data []byte) (bool, error) {
	s.forgetOriginals(ctx, f)
	keys, err := s.Store.SubtitleOriginalKeys(ctx, f.ID)
	if err != nil {
		return false, err
	}
	for _, k := range keys {
		if o, err := s.Store.SubtitleOriginal(ctx, f.ID, k); err == nil && o.Source == SubEmbedded && bytes.Equal(o.Data, data) {
			return true, nil
		}
	}
	return false, nil
}

// replaced is madeFromTrack for who only looks: it forgets nothing.
func (s *Service) replaced(ctx context.Context, f store.File, data []byte) bool {
	return slices.ContainsFunc(sidecars(f.Path), func(c sidecar) bool {
		o, err := s.Store.SubtitleOriginal(ctx, f.ID, originalKey(f, c.path, c.Lang))
		return err == nil && o.Source == SubEmbedded && bytes.Equal(o.Data, data)
	})
}

// secondSubtitlePath is where the edited version goes of a track that isn't the
// main one in its language. The main name would have players show it first.
func secondSubtitlePath(f store.File, lang string, forced bool) string {
	if forced {
		lang += ".forced"
	}
	for n := 1; ; n++ {
		label := "Edited"
		if n > 1 {
			label = fmt.Sprintf("Edited %d", n)
		}
		dst := fmt.Sprintf("%s.%s.%s.srt", trimExt(f.Path), label, lang)
		if _, err := os.Lstat(dst); errors.Is(err, os.ErrNotExist) {
			return dst
		}
	}
}

// editedCues shows what is different between a subtitle and its edited version:
// every cue of the original, and those that were added between them. retimed is
// how many show at another time.
func editedCues(was, now []subs.Cue) (out []CueView, changed, retimed int) {
	start := func(c subs.Cue) string { s, _, _ := strings.Cut(c.Timing, " "); return s }
	for _, p := range pairCues(was, now) {
		if p[0] < 0 {
			c := now[p[1]]
			out = append(out, CueView{Start: start(c), Clean: c.Text, Parts: []subs.Part{{}}})
			changed++
			continue
		}
		c := was[p[0]]
		v := CueView{Start: start(c), Text: c.Text}
		if p[1] >= 0 {
			n := now[p[1]]
			v.Start, v.Clean = start(n), n.Text
			if n.Timing != c.Timing {
				retimed++
			}
		}
		switch clean, parts := subs.StripHI(c.Text); {
		case p[1] >= 0 && sameText(v.Clean, c.Text), p[1] < 0 && strings.TrimSpace(c.Text) == "":
			v.Clean = ""
		case parts != nil && sameText(v.Clean, clean):
			v.Parts = parts
			changed++
		default:
			v.Parts = []subs.Part{{Text: c.Text, Removed: v.Clean == ""}}
			changed++
		}
		out = append(out, v)
	}
	return out, changed, retimed
}

// maxPairs is how much work pairCues does to find the best pairs.
const maxPairs = 16_000_000

// pairCues tells which cue became which: those with the same time or text, in
// order, and what is left between them in order too. -1 is for a cue that was
// taken out or added.
func pairCues(was, now []subs.Cue) [][2]int {
	texts := func(cues []subs.Cue) []string {
		out := make([]string, len(cues))
		for i, c := range cues {
			out[i] = strings.Join(strings.Fields(reFont.ReplaceAllString(c.Text, "")), " ")
		}
		return out
	}
	a, b := texts(was), texts(now)
	same := func(i, j int) bool { return was[i].Timing == now[j].Timing || a[i] == b[j] }
	var out [][2]int
	gap := func(i, iEnd, j, jEnd int) {
		for ; i < iEnd || j < jEnd; i, j = i+1, j+1 {
			p := [2]int{-1, -1}
			if i < iEnd {
				p[0] = i
			}
			if j < jEnd {
				p[1] = j
			}
			out = append(out, p)
		}
	}
	from := 0
	for from < len(was) && from < len(now) && was[from].Timing == now[from].Timing {
		out = append(out, [2]int{from, from})
		from++
	}
	n, m := len(was)-from, len(now)-from
	if n*m > maxPairs {
		gap(from, len(was), from, len(now))
		return out
	}
	// best[i][j] is how many pairs there are in what follows i and j.
	best := make([]int32, (n+1)*(m+1))
	at := func(i, j int) int { return i*(m+1) + j }
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if same(from+i, from+j) {
				best[at(i, j)] = best[at(i+1, j+1)] + 1
			} else {
				best[at(i, j)] = max(best[at(i+1, j)], best[at(i, j+1)])
			}
		}
	}
	i, j, gi, gj := 0, 0, 0, 0
	for i < n && j < m {
		switch {
		case same(from+i, from+j):
			gap(from+gi, from+i, from+gj, from+j)
			out = append(out, [2]int{from + i, from + j})
			i, j = i+1, j+1
			gi, gj = i, j
		case best[at(i+1, j)] >= best[at(i, j+1)]:
			i++
		default:
			j++
		}
	}
	gap(from+gi, len(was), from+gj, len(now))
	return out
}
