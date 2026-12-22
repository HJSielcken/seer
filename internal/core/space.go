package core

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/HJSielcken/seer/internal/store"
)

// SpaceError means a download would leave too little free disk space.
type SpaceError struct {
	Path              string
	Free, Size, Limit uint64 // Free is without what running downloads still take
}

func (e *SpaceError) Error() string {
	usable := e.Free - min(e.Free, e.Limit) // the rest has to stay free
	if e.Size == 0 {
		return fmt.Sprintf("Not enough disk space on %s. Only %s can be used.", e.Path, gigabytes(usable))
	}
	return fmt.Sprintf("Not enough disk space on %s. This needs %s, and %s can be used.", e.Path, gigabytes(e.Size), gigabytes(usable))
}

// gigabytes is "12 GB" or "3.5 GB".
func gigabytes(n uint64) string {
	return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/(1<<30)), ".0") + " GB"
}

func diskSpace(path string) (free, total uint64, err error) {
	var fs syscall.Statfs_t
	if err := syscall.Statfs(path, &fs); err != nil {
		return 0, 0, err
	}
	return fs.Bavail * uint64(fs.Bsize), fs.Blocks * uint64(fs.Bsize), nil
}

// minFree is how many bytes have to stay free; 0 is no limit.
func (s *Service) minFree() uint64 { return uint64(max(s.Settings().Import.MinFreeGB, 0)) << 30 }

// checkSpace returns a SpaceError when a download of this size would go below
// the free space to keep, counting what running downloads still have to
// fetch. A folder seer can't look at doesn't hold anything back.
func (s *Service) checkSpace(ctx context.Context, mediaType string, size int64) error {
	limit := s.minFree()
	if limit == 0 {
		return nil
	}
	st := s.Settings().Paths
	paths := []string{st.MoviesLibrary, st.DownloadMap.Apply(st.MoviesSavePath)}
	if mediaType == "tv" {
		paths = []string{st.TVLibrary, st.DownloadMap.Apply(st.TVSavePath)}
	}
	var coming uint64
	dls, err := s.Store.Downloads(ctx, 0, store.DownloadQueued, store.DownloadDownloading)
	if err != nil {
		return err
	}
	for _, d := range dls {
		coming += uint64(float64(max(d.Size, 0)) * (1 - min(max(d.Progress, 0), 1)))
	}
	for _, p := range slices.Compact(paths) {
		if p == "" {
			continue
		}
		free, _, err := s.DiskSpace(p)
		if err != nil {
			continue
		}
		free -= min(free, coming)
		if free < limit+uint64(max(size, 0)) {
			return &SpaceError{Path: p, Free: free, Size: uint64(max(size, 0)), Limit: limit}
		}
	}
	return nil
}

// spaceWait remembers which titles wait for disk space, and how much.
type spaceWait struct {
	mu sync.Mutex
	m  map[int64]waitingTitle
}

type waitingTitle struct {
	mediaType string
	size      int64
	tried     bool // searched again since; still here so it is only noted once
}

func (w *spaceWait) forget(mediaID int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.m, mediaID)
}

// waits reports whether a title waits until there is room.
func (w *spaceWait) waits(mediaID int64) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	t, ok := w.m[mediaID]
	return ok && !t.tried
}

// waitForSpace puts a title aside until there is room for it.
func (s *Service) waitForSpace(ctx context.Context, m store.Media, why *SpaceError) {
	s.space.mu.Lock()
	_, known := s.space.m[m.ID]
	if s.space.m == nil {
		s.space.m = map[int64]waitingTitle{}
	}
	s.space.m[m.ID] = waitingTitle{mediaType: m.Type, size: int64(why.Size)}
	s.space.mu.Unlock()
	if !known {
		s.Log.Warn("download waits for disk space", "media", m.Title, "err", why)
		s.note(ctx, EventWaiting, m, why.Error())
	}
}

// spaceFreed searches again for the titles there is room for by now.
func (s *Service) spaceFreed(ctx context.Context) {
	s.space.mu.Lock()
	defer s.space.mu.Unlock()
	for id, w := range s.space.m {
		if !w.tried && s.checkSpace(ctx, w.mediaType, w.size) == nil {
			w.tried = true
			s.space.m[id] = w
			s.Enqueue(id)
		}
	}
}
