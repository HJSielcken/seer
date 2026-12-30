package core

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/stream"
	"github.com/HJSielcken/seer/internal/subs"
)

// Subtitles for a torrent that somebody streams. They are found as those of a file are,
// but nothing is written: the stream has them until it ends.

// FindStreamSubtitles is FindSubtitles for a stream.
func (s *Service) FindStreamSubtitles(ctx context.Context, st *stream.Stream, lang, words string, on func(SubtitleSearch)) error {
	sites, err := s.subtitleChoice(lang)
	if err != nil {
		return err
	}
	t := st.Source.Title
	m, err := s.Title(ctx, t.MediaID, t.Type, t.TMDBID)
	if err != nil {
		return err
	}
	q := subs.Query{Language: lang, IMDBID: m.IMDBID, TMDBID: m.TMDBID, TVDBID: m.TVDBID, Words: strings.TrimSpace(words),
		Titles: append([]string{m.Title, m.OriginalTitle}, m.AltTitles...)}
	if m.Year > 0 {
		q.Titles = append(q.Titles, strconv.Itoa(m.Year))
	}
	video := subs.Video{Names: []string{st.Source.Name, st.Name()}, Resolution: release.Parse(st.Source.Name).Resolution, Episode: t.Type == "tv", Special: t.Type == "tv" && t.Season == 0}
	if t.Type == "tv" {
		q.Season, q.Episode = t.Season, t.Episode
		_, q.EpisodeTitle, _ = strings.Cut(t.Line, " ")
	}
	// The end of the video may take a while to come in. The names do without.
	quick, cancel := context.WithTimeout(ctx, 4*time.Second)
	q.Hash = st.Hash(quick)
	cancel()
	s.searchSubtitles(ctx, sites, q, video, st.Source.Name, func(state SubtitleSearch, serr error) {
		if serr != nil {
			err = serr
		}
		if err == nil {
			on(state)
		}
	})
	return err
}

// ChooseStreamSubtitle downloads one for a stream and gives its key.
func (s *Service) ChooseStreamSubtitle(ctx context.Context, st *stream.Stream, lang string, sub subs.Subtitle) (string, error) {
	sites, err := s.subtitleChoice(lang)
	if err != nil {
		return "", err
	}
	data, err := sites.Download(ctx, sub)
	if err != nil {
		return "", err
	}
	data = subs.Clean(data, false)
	hi := sub.HearingImpair || textHI(data)
	cues := subs.ParseSRT(data)
	if len(cues) == 0 {
		return "", ErrNotSRT
	}
	name, _, _ := strings.Cut(sub.Release, "\n")
	s.Log.Info("subtitle for a stream", "release", st.Source.Name, "lang", lang, "provider", sub.Provider, "for", name)
	key := st.AddSubtitle(stream.Subtitle{Name: name, Lang: lang, HI: hi, Forced: sub.Forced}, cues)
	if s.Settings().Subtitles.PreferNonHI && hi && len(subs.Clean(data, true)) > 0 {
		if err := s.CleanStreamSubtitle(ctx, st, key, nil); err != nil && !errors.Is(err, ErrNothingToClean) {
			return "", err
		}
	}
	return key, nil
}

// ViewStreamSubtitle is ViewSubtitle for a stream. Of a track in the video it has the lines
// that came in so far.
func (s *Service) ViewStreamSubtitle(ctx context.Context, st *stream.Stream, key string) (SubtitleView, error) {
	v := SubtitleView{Cues: []CueView{}, Live: strings.HasPrefix(key, "track:")}
	came, now, err := st.Look(ctx, key)
	if err != nil {
		return v, streamSubtitleErr(err)
	}
	v.Cleaned, _ = st.Cleaned(key)
	v.Name = st.Name()
	for _, x := range st.Subtitles() {
		if x.Key == key && x.Name != "" {
			v.Name = x.Name
		}
	}
	for i, c := range came {
		clean, parts := subs.StripHI(c.Text)
		start, _, _ := strings.Cut(c.Timing, " ")
		x := CueView{Start: start, Text: c.Text}
		switch {
		case parts == nil:
		case v.Cleaned && now[i].Text == c.Text:
			x.Kept = true
		default:
			v.Tagged++
			x.Clean, x.Parts = clean, parts
		}
		v.Cues = append(v.Cues, x)
	}
	v.HI = subs.IsHI(v.Tagged, len(came))
	return v, nil
}

// CleanStreamSubtitle is CleanSubtitle for a stream, where the key stays the same. Of a
// track in the video what comes in later is cleaned too, so it needs no tags yet.
func (s *Service) CleanStreamSubtitle(ctx context.Context, st *stream.Stream, key string, keep []int) error {
	if cleaned, _ := st.Cleaned(key); cleaned {
		return ErrNothingToClean
	}
	if !strings.HasPrefix(key, "track:") {
		if v, err := s.ViewStreamSubtitle(ctx, st, key); err != nil {
			return err
		} else if v.Tagged <= len(keep) {
			return ErrNothingToClean
		}
	}
	if err := st.Clean(ctx, key, keep); err != nil {
		return streamSubtitleErr(err)
	}
	s.Log.Info("subtitle of a stream cleaned", "release", st.Source.Name, "subtitle", key)
	return nil
}

// RestoreStreamSubtitle goes back to how it came.
func (s *Service) RestoreStreamSubtitle(st *stream.Stream, key string) error {
	if !st.Restore(key) {
		return ErrNotCleaned
	}
	return nil
}

func streamSubtitleErr(err error) error {
	switch {
	case errors.Is(err, stream.ErrNoSubtitle):
		return ErrNoSubtitle
	case errors.Is(err, stream.ErrChanged):
		return ErrSubtitleChanged
	}
	return err
}

// AddStreamSubtitle is for somebody's own file.
func (s *Service) AddStreamSubtitle(st *stream.Stream, lang string, data []byte) (string, error) {
	if !subs.ValidLanguage(lang) {
		return "", ErrSubtitleLanguage
	}
	cues := subs.ParseSRT(subs.Clean(data, false))
	if len(cues) == 0 {
		return "", ErrNotSRT
	}
	return st.AddSubtitle(stream.Subtitle{Lang: lang}, cues), nil
}

// searchSubtitles asks the sites and tells what there is each time one is done.
func (s *Service) searchSubtitles(ctx context.Context, sites SubtitleSearcher, q subs.Query, video subs.Video, name string, on func(SubtitleSearch, error)) {
	var st SubtitleSearch
	sites.SearchEach(ctx, q, func(p subs.Progress) {
		var err error
		st = SubtitleSearch{Subtitles: []FoundSubtitle{}, Errors: errStrings(p.Errors), Sites: p.Sites, Waiting: p.Waiting}
		for _, sub := range subs.Rank(p.Found, video) {
			blocked, berr := s.Store.SubtitleIDBlocked(ctx, sub.Provider, sub.ID)
			if berr != nil {
				err = berr
			}
			sub.Blocked = blocked
			found := FoundSubtitle{Subtitle: sub}
			found.Source, found.Group = describeSubtitle(sub.Release)
			st.Subtitles = append(st.Subtitles, found)
		}
		on(st, err)
	})
	for _, e := range st.Errors {
		s.Log.Warn("subtitle search", "file", name, "lang", q.Language, "err", e)
	}
}
