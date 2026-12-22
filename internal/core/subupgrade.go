package core

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/subs"
)

const (
	subtitleRecent = 14 * 24 * time.Hour // how long a better subtitle is looked for
	subtitleAgain  = 24 * time.Hour
	// A clearly better match: more than the points of a matching codec or
	// sound, about those of the release group.
	subtitleBetter = 5.0
)

// UpgradeSubtitles compares subtitles that seer picked in the last weeks with
// what the sites have by now, and replaces them by a clearly better match.
// Only a file that is still exactly as seer wrote it is touched: not one that
// was chosen by hand, changed, or put there by someone else.
func (s *Service) UpgradeSubtitles(ctx context.Context) {
	searcher := s.Subtitles()
	if st := s.Settings().Subtitles; !st.Enabled || !st.Upgrade || searcher == nil || !searcher.Configured() {
		return
	}
	now := s.Now()
	due, err := s.Store.SubtitleScoresDue(ctx, now.Add(-subtitleRecent), now.Add(-subtitleAgain))
	if err != nil {
		s.Log.Warn("better subtitles", "err", err)
		return
	}
	for _, was := range due {
		if ctx.Err() != nil {
			return
		}
		if err := s.Store.TouchSubtitleScore(ctx, was.FileID, was.Lang, now); err != nil {
			return
		}
		if err := s.upgradeSubtitle(ctx, searcher, was); err != nil {
			s.Log.Debug("better subtitle", "file", was.FileID, "lang", was.Lang, "err", err)
		}
	}
}

func (s *Service) upgradeSubtitle(ctx context.Context, searcher SubtitleSearcher, was store.SubtitleScore) error {
	f, err := s.Store.File(ctx, was.FileID)
	if err != nil {
		return err
	}
	dst := subtitlePath(f, was.Lang)
	untouched := func() bool {
		data, err := os.ReadFile(dst)
		return err == nil && subtitleHash(data) == was.Hash
	}
	if !untouched() {
		return s.Store.DeleteSubtitleScore(ctx, f.ID, was.Lang)
	}
	m, err := s.Store.Media(ctx, f.MediaID)
	if err != nil {
		return err
	}
	found, err := searcher.Search(ctx, s.subtitleQuery(ctx, m, f, was.Lang))
	for _, sub := range subs.Pick(found, subtitleVideo(f)) {
		if sub.Score < was.Score+subtitleBetter {
			break
		}
		data, hash, derr := s.fetchSubtitle(ctx, searcher, sub)
		if derr != nil {
			return derr
		}
		if hash == "" {
			continue // blacklisted
		}
		s.filesMu.Lock()
		defer s.filesMu.Unlock()
		if !untouched() {
			return nil
		}
		s.Log.Info("better subtitle found", "file", filepath.Base(f.Path), "lang", was.Lang, "was", was.Score, "now", sub.Score)
		if err := s.writeSubtitle(ctx, f, was.Lang, dst, data, sub); err != nil {
			return err
		}
		s.rememberScore(ctx, f, was.Lang, dst, sub, was.AddedAt)
		go s.jellyfinChanged([]string{filepath.Dir(f.Path)})
		return nil
	}
	return err
}

// rememberScore keeps how well a subtitle matched that seer picked by itself.
func (s *Service) rememberScore(ctx context.Context, f store.File, lang, path string, sub subs.Subtitle, at time.Time) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	if err := s.Store.SaveSubtitleScore(ctx, store.SubtitleScore{FileID: f.ID, Lang: lang, Score: sub.Score,
		Hash: subtitleHash(data), AddedAt: at}); err != nil {
		s.Log.Warn("remember subtitle", "err", err)
	}
}

// fetchSubtitle downloads a subtitle. The hash is "" when it is blacklisted,
// maybe under another name than the one that was deleted.
func (s *Service) fetchSubtitle(ctx context.Context, searcher SubtitleSearcher, sub subs.Subtitle) (data []byte, hash string, err error) {
	if blocked, err := s.Store.SubtitleIDBlocked(ctx, sub.Provider, sub.ID); err != nil || blocked {
		return nil, "", err
	}
	if data, err = searcher.Download(ctx, sub); err != nil {
		return nil, "", err
	}
	hash = subtitleHash(subs.Clean(data, false))
	if err := s.Store.SaveSubtitleID(ctx, sub.Provider, sub.ID, hash, sub.Release); err != nil {
		return nil, "", err
	}
	if blocked, err := s.Store.SubtitleBlocked(ctx, hash); err != nil || blocked {
		return nil, "", err
	}
	return data, hash, nil
}
