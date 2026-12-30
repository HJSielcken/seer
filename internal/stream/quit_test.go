package stream

import (
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	"golang.org/x/time/rate"

	"github.com/HJSielcken/seer/internal/stream/streamtest"
)

// Who quits has their connection back at once, also while the stream waits a moment
// for who goes on after all.
func TestQuitStopsFetching(t *testing.T) {
	noFFmpeg(t)
	dir := t.TempDir()
	data := make([]byte, 60<<20)
	_, _ = rand.Read(data)
	if err := os.WriteFile(filepath.Join(dir, "movie.mkv"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	magnet := streamtest.Seed(t, dir, "movie.mkv", 256<<10)
	e := engine(t, 1, 1)
	e.Change = func(c *torrent.ClientConfig) {
		streamtest.Quiet(c)
		c.DownloadRateLimiter = rate.NewLimiter(8<<20, 256<<10)
	}
	s, err := e.Open("me", Source{Name: "A movie", Magnet: magnet, Pick: largest})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if err := s.Started(ctx); err != nil {
		t.Fatal(err)
	}
	in := func() int64 { stats := s.t.Stats(); return stats.BytesReadData.Int64() }
	s.Use()
	s.Use() // it moves to another device
	s.Release()
	was := in()
	time.Sleep(500 * time.Millisecond)
	if in() == was {
		t.Fatal("it stopped while something plays it")
	}
	s.Release()
	time.Sleep(time.Second) // what was asked for still comes
	was = in()
	time.Sleep(time.Second)
	if n := in() - was; n > 0 || was > 50<<20 {
		t.Errorf("%d KB came in after they quit, of %d MB before", n>>10, was>>20)
	}
	s.Use()
	time.Sleep(time.Second)
	if in() == was {
		t.Error("it doesn't go on")
	}
}
