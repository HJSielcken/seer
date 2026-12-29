package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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
)

// EditableSubtitle is a subtitle as it is in use now, to read and edit.
type EditableSubtitle struct {
	Key, Lang string
	Edited    bool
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
	return "", errors.New("this file has no subtitle in this language")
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
			return e, errors.New("there is already a changed version of this subtitle next to the video: change that one")
		}
		dst = freeSubtitlePath(f, "Edited", t.lang)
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
