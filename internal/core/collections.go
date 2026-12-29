package core

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/tmdb"
)

// collectionCache keeps what TMDB said about collections: title pages ask for
// them on every visit. A movie without a collection is remembered as 0.
type collectionCache struct {
	mu  sync.Mutex
	of  map[int64]cached[int64] // movie -> collection
	all map[int64]cached[tmdb.Collection]
}

type cached[T any] struct {
	v  T
	at time.Time
}

const collectionTTL = 6 * time.Hour

// MovieCollection returns the collection a movie belongs to. ok is false
// when there is none, or when the movie is the only film in it.
func (s *Service) MovieCollection(ctx context.Context, movieID int64) (c tmdb.Collection, ok bool, err error) {
	s.films.mu.Lock()
	id, hit := s.films.of[movieID]
	s.films.mu.Unlock()
	if !hit || s.Now().Sub(id.at) > collectionTTL {
		mv, err := s.TMDB().RecentMovie(ctx, movieID)
		if err != nil {
			return c, false, err
		}
		id = cached[int64]{at: s.Now()}
		if mv.Collection != nil {
			id.v = mv.Collection.ID
		}
		s.films.mu.Lock()
		if s.films.of == nil || len(s.films.of) > 5000 {
			s.films.of = map[int64]cached[int64]{}
		}
		s.films.of[movieID] = id
		s.films.mu.Unlock()
	}
	if id.v == 0 {
		return c, false, nil
	}
	c, err = s.Collection(ctx, id.v)
	return c, err == nil && len(c.Parts) > 1, err
}

// Collection returns a collection with its films.
func (s *Service) Collection(ctx context.Context, id int64) (tmdb.Collection, error) {
	s.films.mu.Lock()
	c, hit := s.films.all[id]
	s.films.mu.Unlock()
	if hit && s.Now().Sub(c.at) < collectionTTL {
		return c.v, nil
	}
	return s.freshCollection(ctx, id)
}

func (s *Service) freshCollection(ctx context.Context, id int64) (tmdb.Collection, error) {
	v, err := s.TMDB().Collection(ctx, id)
	if err != nil {
		return v, err
	}
	s.films.mu.Lock()
	defer s.films.mu.Unlock()
	if s.films.all == nil || len(s.films.all) > 1000 {
		s.films.all = map[int64]cached[tmdb.Collection]{}
	}
	s.films.all[id] = cached[tmdb.Collection]{v, s.Now()}
	return v, nil
}

// FollowCollection monitors the films of a collection that aren't out yet, and
// from now on the new ones. Films that are out already are left to be
// requested by hand.
func (s *Service) FollowCollection(ctx context.Context, id int64, who Requester) (int, error) {
	if _, err := s.Store.Collection(ctx, id); err == nil {
		return 0, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return 0, err
	}
	c, err := s.freshCollection(ctx, id)
	if err != nil {
		return 0, err
	}
	f := store.Collection{TMDBID: c.ID, Name: c.Name, UserID: who.ID, UserName: who.Name}
	today := s.Now().UTC().Format("2006-01-02")
	for _, p := range c.Parts {
		if p.ReleaseDate != "" && p.ReleaseDate <= today {
			f.Known = append(f.Known, p.TMDBID)
		}
	}
	if err := s.Store.SaveCollection(ctx, f); err != nil {
		return 0, err
	}
	return s.addNewFilms(ctx, f, c)
}

// CheckCollections adds the films that were announced for followed
// collections since the last time.
func (s *Service) CheckCollections(ctx context.Context) {
	list, err := s.Store.Collections(ctx)
	if err != nil {
		s.Log.Warn("collections", "err", err)
		return
	}
	for _, f := range list {
		if ctx.Err() != nil {
			return
		}
		c, err := s.freshCollection(ctx, f.TMDBID)
		if err == nil {
			_, err = s.addNewFilms(ctx, f, c)
		}
		if err != nil {
			s.Log.Warn("collection", "name", f.Name, "err", err)
		}
	}
}

// addNewFilms monitors the films of c that f doesn't know, each of them once:
// one that somebody removes afterwards doesn't come back.
func (s *Service) addNewFilms(ctx context.Context, f store.Collection, c tmdb.Collection) (int, error) {
	n := 0
	for _, p := range c.Parts {
		if slices.Contains(f.Known, p.TMDBID) {
			continue
		}
		m, err := s.Store.MediaByTMDB(ctx, "movie", p.TMDBID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return n, err
		}
		if err != nil || (!m.Monitored && !m.HasFile) {
			if m, err = s.monitorMovie(ctx, p.TMDBID); err != nil {
				return n, err
			}
			// The request makes sure the follower hears when it's ready.
			req := store.Request{MediaID: m.ID, RequestedBy: f.UserName, UserID: f.UserID, Status: store.RequestApproved}
			if err := s.Store.AddRequest(ctx, &req); err != nil {
				return n, err
			}
			s.event(ctx, EventRequested, m, "by "+f.UserName+" · new in "+f.Name, "New in "+f.Name+", which "+f.UserName+" follows.")
			s.Enqueue(m.ID)
			n++
		}
		f.Known = append(f.Known, p.TMDBID)
		if err := s.Store.SaveCollection(ctx, f); err != nil {
			return n, err
		}
	}
	return n, nil
}
