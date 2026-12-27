package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/videocheck"
)

// Checks of video files for damage. Decoding all of a file can take longer
// than anyone waits for an answer, so a check goes on by itself, and asking
// for the same one again tells how far it is. They are gone after a restart.

const keptChecks = 50

type videoChecks struct {
	mu   sync.Mutex
	list []*VideoCheck // latest last
	slot chan struct{} // one at a time
}

// VideoCheck is a check of one file.
type VideoCheck struct {
	Path string

	opts     videocheck.Options
	size     int64
	modified time.Time
	check    *videocheck.Check
	stop     context.CancelFunc
	finished chan struct{}

	mu             sync.Mutex
	started, ended time.Time
	err            error
}

// VideoCheckState is how a check is doing.
type VideoCheckState struct {
	State    string            `json:"state"` // waiting, checking, done, stopped or failed
	File     string            `json:"file"`
	Size     int64             `json:"size"`
	Progress float64           `json:"progress"` // 0 to 1
	Seconds  int               `json:"seconds"`  // how long it took, or takes until now
	Error    string            `json:"error,omitempty"`
	Report   videocheck.Report `json:"report"` // while it is checking: so far
}

// CheckVideo starts a check, or finds the one that was started before. base
// outlives the request. again starts a finished one anew.
func (s *Service) CheckVideo(base context.Context, path string, o videocheck.Options, again bool) (*VideoCheck, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, badInput("that is not a file")
	}
	b := &s.checks
	b.mu.Lock()
	defer b.mu.Unlock()
	if i := slices.IndexFunc(b.list, func(c *VideoCheck) bool {
		return c.Path == path && c.opts == o && c.size == fi.Size() && c.modified.Equal(fi.ModTime())
	}); i >= 0 {
		c := b.list[i]
		if !c.over() || !again && c.failure() == nil {
			return c, nil
		}
		b.list = slices.Delete(b.list, i, i+1)
	}
	if len(b.list) >= keptChecks {
		i := slices.IndexFunc(b.list, (*VideoCheck).over)
		if i < 0 {
			return nil, badInput(fmt.Sprintf("%d checks are waiting already", len(b.list)))
		}
		b.list = slices.Delete(b.list, i, i+1)
	}
	if b.slot == nil {
		b.slot = make(chan struct{}, 1)
	}
	ctx, stop := context.WithCancel(base)
	c := &VideoCheck{Path: path, opts: o, size: fi.Size(), modified: fi.ModTime(), check: videocheck.New(o), stop: stop, finished: make(chan struct{})}
	b.list = append(b.list, c)
	go s.runVideoCheck(ctx, c, b.slot)
	return c, nil
}

func (s *Service) runVideoCheck(ctx context.Context, c *VideoCheck, slot chan struct{}) {
	defer close(c.finished)
	defer c.stop()
	var err error
	select {
	case slot <- struct{}{}:
		defer func() { <-slot }()
		c.mu.Lock()
		c.started = time.Now()
		c.mu.Unlock()
		err = c.check.Run(ctx, c.Path)
	case <-ctx.Done():
		err = ctx.Err()
	}
	c.mu.Lock()
	c.ended, c.err = time.Now(), err
	c.mu.Unlock()
	switch st := c.State(); {
	case err == nil:
		s.Log.Info("video check: done", "file", c.Path, "checked", st.Report.Checked, "problems", st.Report.Total, "seconds", st.Seconds)
	case !errors.Is(err, context.Canceled):
		s.Log.Warn("video check", "file", c.Path, "err", err)
	}
}

func (c *VideoCheck) over() bool {
	select {
	case <-c.finished:
		return true
	default:
		return false
	}
}

func (c *VideoCheck) failure() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Wait waits until the check is over, or ctx is.
func (c *VideoCheck) Wait(ctx context.Context) {
	select {
	case <-c.finished:
	case <-ctx.Done():
	}
}

// State tells how the check is doing, and what it found.
func (c *VideoCheck) State() VideoCheckState {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := VideoCheckState{State: "checking", File: c.Path, Size: c.size, Progress: c.check.Progress(), Report: c.check.Report()}
	until := c.ended
	switch {
	case c.ended.IsZero() && c.started.IsZero():
		out.State = "waiting"
	case c.ended.IsZero():
		until = time.Now()
	case errors.Is(c.err, context.Canceled):
		out.State = "stopped"
	case c.err != nil:
		out.State, out.Error = "failed", c.err.Error()
	default:
		out.State = "done"
	}
	if !c.started.IsZero() {
		out.Seconds = int(until.Sub(c.started).Seconds())
	}
	return out
}

// StopVideoChecks stops the checks of a file, or all of them, and returns
// which files those were of.
func (s *Service) StopVideoChecks(path string) []string {
	s.checks.mu.Lock()
	defer s.checks.mu.Unlock()
	out := []string{}
	for _, c := range s.checks.list {
		if !c.over() && (path == "" || c.Path == path) {
			c.stop()
			out = append(out, c.Path)
		}
	}
	return out
}

// VideoFile finds the one file to check: of the title, by its id, or the only
// one there is of the title, or of the season and episode.
func (s *Service) VideoFile(ctx context.Context, m store.Media, id int64, season, episode int) (string, error) {
	files, err := s.Store.Files(ctx, m.ID)
	if err != nil {
		return "", err
	}
	var paths, names []string
	for _, f := range files {
		fits := id == 0 || f.ID == id
		if m.Type == "tv" && id == 0 {
			fits = f.Season != nil && f.Episode != nil && *f.Season == season && *f.Episode == episode
		}
		if fits && !slices.Contains(paths, f.Path) {
			paths = append(paths, f.Path)
			names = append(names, fmt.Sprintf("%d (%s)", f.ID, f.Path))
		}
	}
	switch {
	case len(paths) == 1:
		return paths[0], nil
	case len(paths) > 1:
		return "", badInput("there are several files, so give a fileId: " + strings.Join(names, ", "))
	case m.Type == "tv" && id == 0 && (season == 0 && episode == 0):
		return "", badInput("say which season and episode")
	}
	return "", badInput("seer has no such file of " + titleYear(m.Title, m.Year))
}

// VideoAt checks that a path is a file in the library or download folders.
func (s *Service) VideoAt(ctx context.Context, path string) (string, error) {
	if _, _, err := s.LookOnDisk(ctx, path); err != nil {
		return "", err
	}
	return path, nil
}
