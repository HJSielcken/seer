package tmdb

import (
	"context"
	"sync"
	"time"
)

const (
	recentFor = time.Hour
	recentMax = 500 // titles of each type
)

// recentCache keeps the last answers per title. The apps load the pages of the
// titles in view ahead, which would ask TMDB for the same ones over and over.
type recentCache[T any] struct {
	mu sync.Mutex
	m  map[int64]recentEntry[T]
}

type recentEntry[T any] struct {
	title T
	at    time.Time
}

func (c *recentCache[T]) get(id int64, load func() (T, error)) (T, error) {
	c.mu.Lock()
	e, ok := c.m[id]
	c.mu.Unlock()
	if ok && time.Since(e.at) < recentFor {
		return e.title, nil
	}
	title, err := load()
	if err != nil {
		return title, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[int64]recentEntry[T]{}
	}
	if _, ok := c.m[id]; !ok && len(c.m) >= recentMax {
		var oldest int64
		var at time.Time
		for id, e := range c.m {
			if at.IsZero() || e.at.Before(at) {
				oldest, at = id, e.at
			}
		}
		delete(c.m, oldest)
	}
	c.m[id] = recentEntry[T]{title, time.Now()}
	return title, nil
}

// RecentMovie is Movie for a page: an answer of up to an hour old will do. It
// is shared, so don't change what is in its lists.
func (c *Client) RecentMovie(ctx context.Context, id int64) (Movie, error) {
	return c.movies.get(id, func() (Movie, error) { return c.Movie(ctx, id) })
}

// RecentShow is RecentMovie for a series.
func (c *Client) RecentShow(ctx context.Context, id int64) (Show, error) {
	return c.shows.get(id, func() (Show, error) { return c.Show(ctx, id) })
}
