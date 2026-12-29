package core

import (
	"context"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/indexer"
	"github.com/HJSielcken/seer/internal/release"
)

// PollFeeds asks every indexer once for its newest releases, and grabs those
// of titles that are missing (or, with upgrades on, better than what is
// there). That finds a new episode long before its next search.
func (s *Service) PollFeeds(ctx context.Context) {
	start := time.Now()
	rs := s.latestReleases(ctx)
	if len(rs) == 0 {
		return
	}
	media, err := s.Store.ListMedia(ctx)
	if err != nil {
		s.Log.Error("list media", "err", err)
		return
	}
	byTitle := map[string][]release.Release{}
	for _, r := range rs {
		key := release.TitleKey(release.Parse(r.Title).Title)
		byTitle[key] = append(byTitle[key], r)
	}
	matched := 0
	for _, m := range media {
		if !m.Monitored || ctx.Err() != nil {
			continue
		}
		found := byTitle[release.TitleKey(m.Title)]
		if key := release.TitleKey(m.OriginalTitle); key != "" && key != release.TitleKey(m.Title) {
			found = append(found[:len(found):len(found)], byTitle[key]...)
		}
		for _, t := range m.AltTitles {
			found = append(found[:len(found):len(found)], byTitle[release.TitleKey(t)]...)
		}
		if len(found) == 0 {
			continue
		}
		matched++
		if err := s.useFeed(ctx, m.ID, found); err != nil {
			s.Log.Warn("new releases", "media", m.Title, "err", err)
		}
	}
	s.Log.Info("looked at new releases", "releases", len(rs), "titles", matched, "seconds", inSeconds(time.Since(start)))
}

func (s *Service) useFeed(ctx context.Context, mediaID int64, found []release.Release) error {
	s.searchMu.Lock()
	defer s.searchMu.Unlock()
	m, err := s.Store.Media(ctx, mediaID)
	if err != nil || !m.Monitored {
		return err
	}
	if err := s.searchMissing(ctx, m, found); err != nil {
		return err
	}
	_, err = s.upgradeMedia(ctx, m, found)
	return err
}

// latestReleases gathers the newest releases of the indexers that list them,
// with one request to each, and two to The Pirate Bay.
func (s *Service) latestReleases(ctx context.Context) []release.Release {
	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		all []release.Release
	)
	for _, ix := range s.Indexers() {
		feed, ok := ix.(indexer.Feed)
		if !ok {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, searchTimeout)
			defer cancel()
			start := time.Now()
			rs, err := feed.Latest(cctx)
			s.health.record(ix.Name(), len(rs), time.Since(start), err, s.Now().UTC())
			if err != nil {
				s.Log.Warn("indexer's new releases", "indexer", ix.Name(), "err", err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			all = append(all, rs...)
		}()
	}
	wg.Wait()
	return dedupe(all)
}
