package stream

import (
	"context"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// uploadMost is how many bytes a second others get back at most, so that a stream
// doesn't fill the connection.
const uploadMost = 512 << 10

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
func (l *limits) start() (down, up *rate.Limiter) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.down, l.up = rate.NewLimiter(rate.Inf, 1<<20), rate.NewLimiter(rate.Inf, 256<<10)
	limitTo(l.down, l.up, 0, 0)
	return l.down, l.up
}

// limit has the streams keep to qBittorrent's limits, when the settings say so. Both can
// change while something plays.
func (e *Engine) limit(down, up *rate.Limiter) {
	var qDown, qUp int64
	if e.Settings().QBittorrentLimits && e.Limits != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var err error
		if qDown, qUp, err = e.Limits(ctx); err != nil {
			e.Log.Debug("ask qBittorrent for its speed limits", "err", err)
			return // it stays as it was
		}
	}
	limitTo(down, up, qDown, qUp)
}

// limitTo sets them; 0 is no limit of qBittorrent.
func limitTo(down, up *rate.Limiter, qDown, qUp int64) {
	toDown, toUp := rate.Inf, rate.Limit(uploadMost)
	if qDown > 0 {
		toDown = rate.Limit(qDown)
	}
	if qUp > 0 {
		toUp = rate.Limit(min(qUp, uploadMost))
	}
	for l, to := range map[*rate.Limiter]rate.Limit{down: toDown, up: toUp} {
		if l.Limit() != to {
			l.SetLimit(to)
		}
	}
}
