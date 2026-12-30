package stream

import (
	"context"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/HJSielcken/seer/internal/config"
)

// limits is how fast all streams together may go.
type limits struct {
	mu       sync.Mutex
	down, up *rate.Limiter
}

// now are the limiters of the client there is.
func (l *limits) now() (down, up *rate.Limiter) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.down, l.up
}

// start makes those of a new client.
func (l *limits) start(set config.Stream) (down, up *rate.Limiter) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.down, l.up = rate.NewLimiter(rate.Inf, 1<<20), rate.NewLimiter(rate.Inf, 256<<10)
	limitTo(l.down, l.up, set, 0, 0)
	return l.down, l.up
}

// limit has the streams keep to the settings, and to qBittorrent's limits when those are
// lower. Both can change while something plays.
func (e *Engine) limit(down, up *rate.Limiter) {
	set := e.Settings()
	var qDown, qUp int64
	if set.QBittorrentLimits && e.Limits != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var err error
		if qDown, qUp, err = e.Limits(ctx); err != nil {
			e.Log.Debug("ask qBittorrent for its speed limits", "err", err)
			return // it stays as it was
		}
	}
	limitTo(down, up, set, qDown, qUp)
}

func limitTo(down, up *rate.Limiter, set config.Stream, qDown, qUp int64) {
	lowest := func(own, theirs int64) rate.Limit {
		switch {
		case own <= 0 && theirs <= 0:
			return rate.Inf
		case own <= 0:
			return rate.Limit(theirs)
		case theirs <= 0:
			return rate.Limit(own)
		}
		return rate.Limit(min(own, theirs))
	}
	for l, to := range map[*rate.Limiter]rate.Limit{
		down: lowest(int64(set.DownloadKB)<<10, qDown),
		up:   lowest(max(int64(set.UploadKB)<<10, 1), qUp), // 0 is nothing here
	} {
		if l.Limit() != to {
			l.SetLimit(to)
		}
	}
}
