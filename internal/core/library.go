package core

import (
	"context"

	"github.com/HJSielcken/seer/internal/store"
)

// Status values shown in the UI.
const (
	StatusAvailable   = "available"   // everything wanted is on disk
	StatusPartial     = "partial"     // some episodes on disk
	StatusDownloading = "downloading" // at least one active download
	StatusWanted      = "wanted"      // monitored and missing
	StatusUnmonitored = "unmonitored"
)

// Summary is a library item with computed state for the UI.
type Summary struct {
	store.Media
	Status       string `json:"status"`
	EpisodeCount int    `json:"episodeCount"` // aired, monitored (or owned)
	EpisodeFiles int    `json:"episodeFiles"`
	Downloading  int    `json:"downloading"`
}

func (s *Service) Summarize(ctx context.Context, m store.Media) (Summary, error) {
	sum := Summary{Media: m}
	active, err := s.Store.Downloads(ctx, m.ID, store.DownloadQueued, store.DownloadDownloading, store.DownloadCompleted)
	if err != nil {
		return sum, err
	}
	sum.Downloading = len(active)
	if m.Type == "tv" {
		eps, err := s.Store.Episodes(ctx, m.ID)
		if err != nil {
			return sum, err
		}
		today := s.Now().UTC().Format("2006-01-02")
		for _, e := range eps {
			if e.Season == 0 {
				continue
			}
			if e.HasFile {
				sum.EpisodeFiles++
			}
			if e.HasFile || (e.Monitored && e.AirDate != "" && e.AirDate <= today) {
				sum.EpisodeCount++
			}
		}
	}
	switch {
	case m.Type == "movie" && m.HasFile:
		sum.Status = StatusAvailable
	case m.Type == "tv" && sum.EpisodeCount > 0 && sum.EpisodeFiles == sum.EpisodeCount:
		sum.Status = StatusAvailable
	case sum.Downloading > 0:
		sum.Status = StatusDownloading
	case m.Type == "tv" && sum.EpisodeFiles > 0:
		sum.Status = StatusPartial
	case m.Monitored:
		sum.Status = StatusWanted
	default:
		sum.Status = StatusUnmonitored
	}
	return sum, nil
}

func (s *Service) Library(ctx context.Context) ([]Summary, error) {
	media, err := s.Store.ListMedia(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(media))
	for _, m := range media {
		sum, err := s.Summarize(ctx, m)
		if err != nil {
			return nil, err
		}
		out = append(out, sum)
	}
	return out, nil
}
