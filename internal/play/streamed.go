package play

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/stream"
)

// This file remembers where somebody is in what they stream. Jellyfin can't: it doesn't
// have the video.

// streamed is what somebody streams, one for each title. After an episode it is about the
// next one, with nothing of it watched.
type streamed struct {
	Title stream.Title `json:"title"`
	// ID and Kept are of the release (stream.Source). ID is "" for a next episode that isn't
	// in the same torrent.
	ID       string          `json:"id"`
	Kept     json.RawMessage `json:"kept"`
	Position float64         `json:"position"`
	Duration float64         `json:"duration"`
	At       time.Time       `json:"at"`
	Airs     string          `json:"airs,omitempty"` // the day of a next episode
}

func (x streamed) of(t stream.Title) bool {
	return x.Title.Type == t.Type && x.Title.TMDBID == t.TMDBID
}

const mostStreamed = 24 // as many as Jellyfin gives

func streamedKey(userID string) string { return "streamed:" + userID }

func (p *Player) allStreamed(ctx context.Context, userID string) ([]streamed, error) {
	list := []streamed{}
	err := p.Store.PlayState(ctx, streamedKey(userID), &list)
	return list, err
}

func (p *Player) streamedOf(ctx context.Context, userID string, t stream.Title) (streamed, bool) {
	list, err := p.allStreamed(ctx, userID)
	if err != nil {
		p.Log.Warn("read what somebody streamed", "err", err)
	}
	i := slices.IndexFunc(list, func(x streamed) bool { return x.of(t) })
	if i < 0 {
		return streamed{}, false
	}
	return list[i], true
}

// StreamedWith is what somebody can go on with by the ID of a release, also after seer
// restarted.
func (p *Player) StreamedWith(ctx context.Context, u store.User, id string) (t stream.Title, kept []byte, ok bool) {
	list, err := p.allStreamed(ctx, u.ID)
	i := slices.IndexFunc(list, func(x streamed) bool { return id != "" && x.ID == id })
	if err != nil || i < 0 {
		return t, nil, false
	}
	return list[i].Title, list[i].Kept, true
}

// changeStreamed changes the list of somebody, the last first.
func (p *Player) changeStreamed(ctx context.Context, userID string, change func([]streamed) []streamed) error {
	p.streamed.Lock()
	defer p.streamed.Unlock()
	list, err := p.allStreamed(ctx, userID)
	if err != nil {
		return err
	}
	n := len(list)
	if list = change(list); n == 0 && len(list) == 0 {
		return nil
	}
	return p.Store.KeepPlayState(ctx, streamedKey(userID), list[:min(len(list), mostStreamed)])
}

func (p *Player) putStreamed(ctx context.Context, userID string, x streamed) error {
	return p.changeStreamed(ctx, userID, func(list []streamed) []streamed {
		return append([]streamed{x}, slices.DeleteFunc(list, func(y streamed) bool { return y.of(x.Title) })...)
	})
}

func (p *Player) forgetStreamed(ctx context.Context, userID string, which func(streamed) bool) {
	err := p.changeStreamed(ctx, userID, func(list []streamed) []streamed { return slices.DeleteFunc(list, which) })
	if err != nil && ctx.Err() == nil {
		p.Log.Warn("forget what somebody streamed", "err", err)
	}
}

// keepStreamed remembers where a playback is, or that somebody is done with it.
func (p *Player) keepStreamed(ctx context.Context, s *session, position float64, done bool) {
	ctx = context.WithoutCancel(ctx) // a page that closes doesn't wait
	src := s.stream.Source
	x := streamed{Title: src.Title, ID: src.ID, Kept: src.Kept, Position: position, Duration: s.Duration, At: time.Now()}
	var err error
	if done {
		err = p.finishStreamed(ctx, s.UserID, x)
	} else {
		err = p.putStreamed(ctx, s.UserID, x)
	}
	if err != nil {
		p.Log.Warn("can't remember where somebody is in a stream", "title", s.Title, "user", s.UserName, "err", err)
	}
}

// finishStreamed goes on to the next episode, or forgets the title when there is none.
func (p *Player) finishStreamed(ctx context.Context, userID string, x streamed) error {
	var next stream.Title
	var airs, id string
	var err error
	if p.NextStream != nil {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		next, airs, id, err = p.NextStream(ctx, x.Title, x.Kept)
	}
	if err != nil || next.TMDBID == 0 {
		p.forgetStreamed(ctx, userID, func(y streamed) bool { return y.of(x.Title) })
		return err
	}
	return p.putStreamed(ctx, userID, streamed{Title: next, ID: id, Kept: x.Kept, Airs: airs, At: time.Now()})
}

// markStreamed is for what is in Continue watching: it was watched, or has to go.
func (p *Player) markStreamed(ctx context.Context, u store.User, k Mark) error {
	x, ok := p.streamedOf(ctx, u.ID, stream.Title{Type: k.Type, TMDBID: k.TMDBID})
	if !ok {
		return nil
	}
	if k.Watched {
		return p.finishStreamed(ctx, u.ID, x)
	}
	p.forgetStreamed(ctx, u.ID, func(y streamed) bool { return y.of(x.Title) })
	return nil
}

// goingStreams is what of it belongs in Continue watching.
func (p *Player) goingStreams(ctx context.Context, u store.User) ([]Going, error) {
	set := p.Settings().Play
	if !set.Enabled || !set.Stream.Enabled || !u.Can(store.PermStream) {
		return nil, nil
	}
	list, err := p.allStreamed(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	out, today := []Going{}, time.Now().Format(time.DateOnly)
	for _, x := range list {
		if x.Airs > today {
			continue
		}
		t := x.Title
		g := Going{Type: t.Type, TMDBID: t.TMDBID, Season: t.Season, Episode: t.Episode, Title: t.Name, Line: t.Line, Poster: t.Poster, Backdrop: t.Backdrop,
			Position: x.Position, Duration: x.Duration, Streamed: true, Stream: x.ID, at: x.At}
		if m, err := p.Store.MediaByTMDB(ctx, t.Type, t.TMDBID); err == nil { // it can have come in the library since, or be gone
			g.MediaID = m.ID
			if t.Type == "tv" && x.Position == 0 && p.hasEpisode(ctx, m.ID, t.Season, t.Episode) {
				g.Streamed, g.Stream = false, "" // then rather the file
			}
		}
		out = append(out, g)
	}
	return out, nil
}

func (p *Player) hasEpisode(ctx context.Context, mediaID int64, season, episode int) bool {
	eps, err := p.Store.Episodes(ctx, mediaID)
	return err == nil && slices.ContainsFunc(eps, func(e store.Episode) bool { return e.Season == season && e.Episode == episode && e.HasFile })
}
