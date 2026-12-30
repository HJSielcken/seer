package play

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/store"
)

var ErrNotOwn = errors.New("sign in with your Jellyfin account to keep what you watched")

// Going is something to go on with.
type Going struct {
	MediaID  int64   `json:"mediaId"`
	Type     string  `json:"type"`
	Season   int     `json:"season"`
	Episode  int     `json:"episode"`
	Title    string  `json:"title"`
	Line     string  `json:"line"`
	Poster   string  `json:"poster"`
	Backdrop string  `json:"backdrop"`
	Position float64 `json:"position"` // 0 for the next episode
	Duration float64 `json:"duration"`
	TMDBID   int64   `json:"tmdbId"`
	// Streamed is true for what they stream. Stream is then the release to go on with, for
	// POST /api/streams, and "" when they have to choose one.
	Streamed bool   `json:"streamed,omitempty"`
	Stream   string `json:"stream,omitempty"`

	at time.Time
}

// Continue lists what somebody is halfway in, and the next episode of the
// series they follow, what they watched last first. Of a series it has one. What they
// streamed is between it.
func (p *Player) Continue(ctx context.Context, u store.User) ([]Going, error) {
	out, err := p.inLibrary(ctx, u)
	if err != nil {
		return out, err
	}
	streams, err := p.goingStreams(ctx, u)
	if err != nil {
		return out, err
	}
	if len(streams) == 0 {
		return out, nil
	}
	out = append(out, streams...)
	slices.SortStableFunc(out, func(a, b Going) int { return b.at.Compare(a.at) })
	seen := map[string]bool{}
	return slices.DeleteFunc(out, func(g Going) bool {
		key := fmt.Sprint(g.Type, g.TMDBID)
		defer func() { seen[key] = true }()
		return seen[key]
	}), nil
}

// inLibrary is what Jellyfin knows of that.
func (p *Player) inLibrary(ctx context.Context, u store.User) ([]Going, error) {
	out := []Going{}
	if !p.Settings().Play.Enabled || !p.Jellyfin().Configured() {
		return out, nil
	}
	viewer, own, err := p.person(ctx, u)
	if err != nil || !own {
		return out, err
	}
	items, err := p.Jellyfin().Continue(ctx, viewer)
	if err != nil {
		return out, err
	}
	all, err := p.Store.ListMedia(ctx)
	if err != nil {
		return out, err
	}
	known := map[string]store.Media{}
	for _, m := range all {
		if m.JellyfinID != "" {
			known[m.JellyfinID] = m
		}
	}
	for _, it := range items {
		id := it.SeriesID
		if it.Type == "Movie" {
			id = it.ID
		}
		m, ok := known[id]
		if !ok {
			continue // not in seer, or already in the list
		}
		if p.gone(it.Paths()) {
			continue
		}
		delete(known, id)
		g := Going{MediaID: m.ID, TMDBID: m.TMDBID, at: it.UserData.LastPlayedDate.Time, Type: m.Type, Title: m.Title, Poster: m.PosterPath, Backdrop: m.BackdropPath,
			Position: float64(it.UserData.PositionTicks) / jellyfin.Ticks, Duration: float64(it.RunTimeTicks) / jellyfin.Ticks}
		if m.Type == "tv" {
			g.Season, g.Episode, g.Line = it.ParentIndexNumber, it.IndexNumber, episodeLine(it, p.episodeNames(ctx, m.ID))
		}
		out = append(out, g)
	}
	return out, nil
}

// Mark is what to mark as watched or not: a title, or a season or an episode
// of it.
type Mark struct {
	MediaID int64 `json:"mediaId"`
	Season  *int  `json:"season"`
	Episode *int  `json:"episode"`
	Watched bool  `json:"watched"`
	// Type and TMDBID are for what they stream, in place of a media id.
	Type   string `json:"type"`
	TMDBID int64  `json:"tmdbId"`
}

// SetWatched keeps it in Jellyfin. Of what they stream seer keeps it.
func (p *Player) SetWatched(ctx context.Context, u store.User, k Mark) error {
	if !p.Settings().Play.Enabled {
		return ErrOff
	}
	if k.TMDBID > 0 {
		return p.markStreamed(ctx, u, k)
	}
	m, err := p.Store.Media(ctx, k.MediaID)
	if err != nil {
		return err
	}
	p.forgetStreamed(ctx, u.ID, func(x streamed) bool { return x.Title.Type == m.Type && x.Title.TMDBID == m.TMDBID })
	viewer, own, err := p.person(ctx, u)
	if err != nil {
		return err
	}
	if !own {
		return ErrNotOwn
	}
	items, err := p.items(ctx, m, viewer)
	if err != nil {
		return err
	}
	id := ""
	switch {
	case len(items) == 0:
	case k.Season == nil || m.Type == "movie":
		id = m.JellyfinID
	default:
		for _, it := range items {
			if k.Episode == nil && it.ParentIndexNumber == *k.Season {
				id = it.SeasonID
			} else if k.Episode != nil && holds(it, *k.Season, *k.Episode) {
				id = it.ID
			}
		}
	}
	if id == "" {
		return ErrNoFile
	}
	if k.Watched {
		return p.Jellyfin().SetPlayed(ctx, viewer, id)
	}
	return p.Jellyfin().SetUnplayed(ctx, viewer, id)
}
