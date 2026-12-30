package core

import (
	"bytes"
	"context"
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
	if s.Settings().Subtitles.PreferNonHI && hi {
		if clean := subs.Clean(data, true); len(clean) > 0 && !bytes.Equal(clean, data) {
			data, hi = clean, false
		}
	}
	cues := subs.ParseSRT(data)
	if len(cues) == 0 {
		return "", ErrNotSRT
	}
	name, _, _ := strings.Cut(sub.Release, "\n")
	s.Log.Info("subtitle for a stream", "release", st.Source.Name, "lang", lang, "provider", sub.Provider, "for", name)
	return st.AddSubtitle(stream.Subtitle{Name: name, Lang: lang, HI: hi, Forced: sub.Forced}, cues), nil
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
