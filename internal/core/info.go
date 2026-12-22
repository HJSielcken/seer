package core

import (
	"context"
	"time"

	"github.com/HJSielcken/seer/internal/store"
)

// FillInfo looks up the genres and rating of titles that have none yet, and
// of titles last looked up a month ago. It does a few at a time, so a library
// from before seer kept these fills up in the background, and it stops at the
// first failure, which usually means that TMDB can't be reached.
func (s *Service) FillInfo(ctx context.Context) {
	if s.Settings().TMDB.APIKey == "" {
		return
	}
	now := s.Now()
	due, err := s.Store.MediaDueInfo(ctx, now.AddDate(0, 0, -30), now.AddDate(0, 0, -1), 10)
	if err != nil {
		s.Log.Warn("genres and ratings", "err", err)
		return
	}
	for _, m := range due {
		info, err := s.lookUpInfo(ctx, m)
		if serr := s.Store.SaveMediaInfo(ctx, m.ID, info, err == nil, now); serr != nil {
			s.Log.Warn("genres and ratings", "media", m.Title, "err", serr)
			return
		}
		if err != nil {
			s.Log.Debug("genres and ratings", "media", m.Title, "err", err)
			return
		}
	}
}

func (s *Service) lookUpInfo(ctx context.Context, m store.Media) (store.MediaInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var info store.MediaInfo
	if m.Type == "tv" {
		show, err := s.TMDB().Show(ctx, m.TMDBID)
		if err != nil {
			return info, err
		}
		info.Rating = show.VoteAverage
		for _, g := range show.Genres {
			info.Genres = append(info.Genres, g.Name)
		}
		return info, nil
	}
	mv, err := s.TMDB().Movie(ctx, m.TMDBID)
	if err != nil {
		return info, err
	}
	info.Rating = mv.VoteAverage
	for _, g := range mv.Genres {
		info.Genres = append(info.Genres, g.Name)
	}
	return info, nil
}
