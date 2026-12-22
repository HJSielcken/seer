package core

import (
	"context"
	"errors"
	"slices"

	"github.com/HJSielcken/seer/internal/store"
)

// CancelDownloads stops the running downloads among ids and deletes what came
// in so far. Files in the library stay. Next, seer either looks for other
// releases (another), with these blocked, or no longer looks for the movies
// and episodes these downloads were for; the rest of a series stays as it is.
// It returns how many it cancelled: one that finished meanwhile is left alone.
func (s *Service) CancelDownloads(ctx context.Context, ids []int64, another bool, by string) (int, error) {
	var dls []store.Download
	for _, id := range ids {
		d, err := s.Store.Download(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if slices.Contains(activeStatuses, d.Status) && !slices.ContainsFunc(dls, func(o store.Download) bool { return o.ID == d.ID }) {
			dls = append(dls, d)
		}
	}
	if err := s.cancel(ctx, dls, by); err != nil {
		return 0, err
	}
	media := map[int64][]store.Download{}
	for _, d := range dls {
		media[d.MediaID] = append(media[d.MediaID], d)
		if another {
			if err := s.Store.Block(ctx, d.InfoHash, d.MediaID, d.Title, "removed by user"); err != nil {
				return len(dls), err
			}
		}
	}
	for id, list := range media {
		if another {
			if m, err := s.Store.Media(ctx, id); err == nil && m.Monitored {
				s.Enqueue(id)
			}
			continue
		}
		if err := s.stopLookingFor(ctx, id, list); err != nil {
			return len(dls), err
		}
	}
	return len(dls), nil
}

// inDownload reports whether a download is for an episode. One without a list
// of episodes is for its whole season.
func inDownload(d store.Download, e store.Episode) bool {
	return d.Season != nil && *d.Season == e.Season && (len(d.Episodes) == 0 || slices.Contains(d.Episodes, e.Episode))
}

// stopLookingFor switches monitoring off for what downloads of one title are
// for, and for a series with nothing left to look for.
func (s *Service) stopLookingFor(ctx context.Context, mediaID int64, dls []store.Download) error {
	m, err := s.Store.Media(ctx, mediaID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if m.Type == "movie" {
		return s.Store.SetMonitored(ctx, m.ID, false)
	}
	eps, err := s.Store.Episodes(ctx, m.ID)
	if err != nil {
		return err
	}
	var off []int64
	left := false
	for _, e := range eps {
		if slices.ContainsFunc(dls, func(d store.Download) bool { return inDownload(d, e) }) {
			off = append(off, e.ID)
		} else if e.Season > 0 && e.Monitored {
			left = true
		}
	}
	if err := s.Store.UnmonitorEpisodes(ctx, off); err != nil {
		return err
	}
	if left || m.NewEpisodes != store.NewNone {
		return nil
	}
	return s.Store.SetMonitored(ctx, m.ID, false)
}

// AutoDownload reports for downloads whether seer looks for something again
// when they are cancelled, by their id.
func (s *Service) AutoDownload(ctx context.Context, dls []store.Download) map[int64]bool {
	out := map[int64]bool{}
	media := map[int64]store.Media{}
	episodes := map[int64][]store.Episode{}
	for _, d := range dls {
		if !slices.Contains(activeStatuses, d.Status) {
			continue
		}
		m, ok := media[d.MediaID]
		if !ok {
			m, _ = s.Store.Media(ctx, d.MediaID)
			media[d.MediaID] = m
			if m.Type == "tv" && m.Monitored {
				episodes[d.MediaID], _ = s.Store.Episodes(ctx, m.ID)
			}
		}
		out[d.ID] = m.Monitored && (m.Type == "movie" ||
			slices.ContainsFunc(episodes[d.MediaID], func(e store.Episode) bool { return e.Monitored && inDownload(d, e) }))
	}
	return out
}
