package indexer

import (
	"context"
	"slices"
	"sync"
	"time"
)

// Trace collects what a search did besides asking the site: the pages that
// FlareSolverr had to open.
type Trace struct {
	mu     sync.Mutex
	solves []Solve
}

// Solve is one page FlareSolverr opened.
type Solve struct {
	URL  string
	Took time.Duration
	Err  error
}

type traceKey struct{}

// WithTrace has everything that is done with the context noted in the trace.
func WithTrace(ctx context.Context) (context.Context, *Trace) {
	t := &Trace{}
	return context.WithValue(ctx, traceKey{}, t), t
}

func traceOf(ctx context.Context) *Trace {
	t, _ := ctx.Value(traceKey{}).(*Trace)
	return t
}

func (t *Trace) add(s Solve) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.solves = append(t.solves, s)
}

// Solves are the pages FlareSolverr opened so far.
func (t *Trace) Solves() []Solve {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.solves)
}
