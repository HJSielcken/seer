package stream

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/stream/streamtest"
)

func engine(t *testing.T, bufferMB, streams int) *Engine {
	e := &Engine{Log: slog.New(slog.DiscardHandler), Change: streamtest.Quiet,
		Settings: func() config.Stream {
			return config.Stream{Enabled: true, BufferMB: bufferMB, Streams: streams}
		}}
	t.Cleanup(e.Stop)
	return e
}

func largest(l []File) (int, error) {
	best := -1
	for i, f := range l {
		if best < 0 || f.Size > l[best].Size {
			best = i
		}
	}
	return best, nil
}

// noFFmpeg has a stream of noise count as a video.
func noFFmpeg(t *testing.T) { t.Setenv("PATH", t.TempDir()) }

func TestJumpsAndForgets(t *testing.T) {
	noFFmpeg(t)
	dir := t.TempDir()
	data := make([]byte, 150<<20)
	_, _ = rand.Read(data)
	if err := os.WriteFile(filepath.Join(dir, "movie.mkv"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	magnet := streamtest.Seed(t, dir, "movie.mkv", 2<<20)
	e := engine(t, 1, 1) // which becomes the smallest that works
	s, err := e.Open("me", Source{Name: "A movie", Magnet: magnet, Pick: largest})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	if err := s.Started(ctx); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.Serve(w, r, "video/x-matroska") }))
	defer srv.Close()
	get := func(from, n int) {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL, nil)
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", from, from+n-1))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusPartialContent {
			t.Fatalf("from %d: %s, %d bytes, %v", from, resp.Status, len(b), err)
		}
		if !bytes.Equal(b, data[from:from+n]) {
			t.Fatalf("from %d: other bytes", from)
		}
		if got := s.memory.holds(); got > smallest+16<<20 {
			t.Fatalf("%d MB in memory", got>>20)
		}
	}
	get(0, 1<<20)
	get(len(data)-1<<20, 1<<20)
	for _, at := range []int{130, 40, 110, 90, 10, 131, 5} { // someone who looks for a scene
		get(at<<20, 3<<20)
	}
	get(0, len(data)) // all of it, which is more than fits
	get(1<<20, 5<<20)

	// The buffer fills up while the video stands still.
	want := s.memory.max * 6 / 10 // of the four fifths it goes for
	for s.Status().Ahead < want {
		if ctx.Err() != nil {
			t.Fatalf("only %d MB ahead", s.Status().Ahead>>20)
		}
		time.Sleep(20 * time.Millisecond)
	}
	// A long pause gives the memory back, and then it goes on.
	e.sweep(time.Now())
	if s.memory.holds() == 0 {
		t.Fatal("too soon")
	}
	s.Use()
	e.sweep(time.Now().Add(restAfter + time.Minute))
	if n := s.memory.holds(); n > 8<<20 {
		t.Fatalf("still %d MB after a long pause", n>>20)
	}
	get(50<<20, 4<<20)

	if files, _ := filepath.Glob("*.mkv"); len(files) > 0 {
		t.Error("it wrote files", files)
	}
	s.Release()
	e.sweep(time.Now().Add(2 * unused))
	if _, err := e.Get(s.ID); !errors.Is(err, ErrGone) {
		t.Error("it is still there", err)
	}
	if s.memory.holds() != 0 || e.client != nil {
		t.Error("it holds on to memory or the network")
	}
}

func TestPlaces(t *testing.T) {
	noFFmpeg(t)
	e := engine(t, 1, 1)
	pick := func([]File) (int, error) { return 0, nil }
	magnet := func(n int) string { return fmt.Sprintf("magnet:?xt=urn:btih:%040d", n) }
	a, err := e.Open("me", Source{Magnet: magnet(1), Pick: pick})
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.Open("me", Source{Magnet: magnet(2), Pick: pick})
	if err != nil {
		t.Fatal("another torrent takes the place of one that doesn't play", err)
	}
	if _, err := e.Get(a.ID); err == nil {
		t.Error("the first is still there")
	}
	b.Use()
	var full FullError
	if _, err := e.Open("you", Source{Magnet: magnet(3), Pick: pick}); !errors.As(err, &full) {
		t.Error("too many at once", err)
	}
	if _, err := e.OpenInstead("you", Source{Magnet: magnet(2), Pick: pick}, b.ID); !errors.Is(err, ErrSame) {
		t.Error("the same in place of itself", err)
	}
	if x, err := e.OpenInstead("you", Source{Magnet: magnet(3), Pick: pick}, b.ID); err != nil {
		t.Error("one in place of what plays", err)
	} else {
		e.Close(x.ID)
	}
	e.Close(b.ID)
	if _, err := e.Get(b.ID); err != nil {
		t.Error("what plays was closed")
	}
	c, err := e.Open("me", Source{Magnet: magnet(2), Pick: pick})
	if err != nil {
		t.Fatal("the same torrent again, as after a crash of the browser", err)
	}
	if _, err := e.Get(b.ID); err == nil {
		t.Error("it is there twice")
	}
	b = c
	b.Use()
	b.Release()
	e.Close(b.ID)
	if _, err := e.Get(b.ID); err == nil || b.Status().State != Failed {
		t.Error("it wasn't closed")
	}
	if _, err := e.Open("me", Source{Magnet: "http://example.com", Pick: pick}); err == nil {
		t.Error("that is no magnet")
	}
}

func TestReadsWhatFFmpegSays(t *testing.T) {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	folder := filepath.Join(dir, "A.Show.S01")
	_ = os.Mkdir(folder, 0o700)
	if out, err := exec.Command(bin, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=640x360:r=24:d=8", "-f", "lavfi", "-i", "sine=d=8",
		"-map", "0", "-map", "1", "-map", "1", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a:0", "ac3", "-c:a:1", "aac", "-metadata:s:a:0", "language=eng",
		"-metadata:s:a:1", "language=dut", "-metadata:s:a:1", "title=Commentary", filepath.Join(folder, "A.Show.S01E02.mkv")).CombinedOutput(); err != nil {
		t.Skipf("can't make a video here: %s", out)
	}
	_ = os.WriteFile(filepath.Join(folder, "readme.txt"), []byte("hello"), 0o600)
	magnet := streamtest.Seed(t, dir, "A.Show.S01", 256<<10)
	e := engine(t, 1, 1)
	s, err := e.Open("me", Source{Magnet: magnet, Pick: func(l []File) (int, error) {
		for i, f := range l {
			if strings.HasSuffix(f.Path, "S01E02.mkv") {
				return i, nil
			}
		}
		return 0, ErrNoPart
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Started(t.Context()); err != nil {
		t.Fatal(err)
	}
	m := s.Media()
	if m.Container != "mkv" || m.Seconds() < 7.9 || len(m.Streams) != 3 || s.Name() != "A.Show.S01E02.mkv" {
		t.Fatalf("%+v", m)
	}
	v, a, b := m.Streams[0], m.Streams[1], m.Streams[2]
	if v.Codec != "h264" || v.Width != 640 || v.Height != 360 || v.FrameRate != 24 || v.VideoRangeType != "SDR" || !strings.Contains(v.Profile, "High") {
		t.Errorf("picture %+v", v)
	}
	if a.Codec != "ac3" || a.Language != "eng" || a.Channels != 1 || a.Index != 1 || b.Codec != "aac" || b.Language != "nld" || b.Title != "Commentary" {
		t.Errorf("sound %+v %+v", a, b)
	}
}

func TestReadsHDR(t *testing.T) {
	out := jellyfin.Source{}
	read(`Input #0, mov,mp4,m4a,3gp,3g2,mj2, from 'http://127.0.0.1:1/x':
  Metadata:
    title           : Not a track
  Duration: 02:01:30.50, start: 0.000000, bitrate: 22011 kb/s
  Stream #0:0[0x1](und): Video: hevc (Main 10) (hvc1 / 0x31637668), yuv420p10le(tv, bt2020nc/bt2020/smpte2084), 3840x1608 [SAR 1:1 DAR 160:67], 21000 kb/s, 23.98 fps, 23.98 tbr, 24k tbn (default)
    Side data:
      DOVI configuration record: version: 1.0, profile: 8, level: 6, rpu flag: 1, el flag: 0, bl flag: 1, compatibility id: 1
  Stream #0:1[0x2](eng): Audio: eac3 (Dolby Digital Plus + Dolby Atmos) (ec-3 / 0x332D6365), 48000 Hz, 5.1(side), fltp, 768 kb/s (default)
  Stream #0:2[0x3](eng): Subtitle: mov_text (tx3g / 0x67337874), 0 kb/s
  Stream #0:3[0x0]: Video: mjpeg (Baseline), yuvj420p(pc), 600x900, 90k tbr, 90k tbn (attached pic)
At least one output file must be specified
`, &out)
	if out.Container != "mp4" || out.Seconds() != 7290.5 || out.Bitrate != 22011000 || len(out.Streams) != 3 {
		t.Fatalf("%+v", out)
	}
	v, a, s := out.Streams[0], out.Streams[1], out.Streams[2]
	if v.Width != 3840 || v.Height != 1608 || v.BitDepth != 10 || v.VideoRangeType != "DOVIWithHDR10" || v.Profile != "Main 10" || v.BitRate != 21000000 || v.Title != "" {
		t.Errorf("%+v", v)
	}
	if a.Channels != 6 || a.Codec != "eac3" || !a.Default || s.Codec != "mov_text" || !s.Text {
		t.Errorf("%+v %+v", a, s)
	}
}

func TestFreeMemory(t *testing.T) {
	if n, ok := available("MemTotal:  8000 kB\nMemAvailable:    2048 kB\n"); !ok || n != 2<<20 {
		t.Error(n, ok)
	}
	if n := files("anon 5\ninactive_file 7\nactive_file 4\nfile 99\n"); n != 11 {
		t.Error(n)
	}
	if _, ok := available(""); ok {
		t.Error("nothing says nothing")
	}
}
