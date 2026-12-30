package convert

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/subs"
)

// film makes a minute and a half of video, with whole pictures at odd times.
func film(t *testing.T, args ...string) (path string) {
	t.Helper()
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg here")
	}
	path = filepath.Join(t.TempDir(), "film.mkv")
	all := []string{"-v", "error", "-f", "lavfi", "-i", "testsrc2=s=640x360:r=24000/1001:d=90", "-f", "lavfi", "-i", "sine=d=90", "-f", "lavfi", "-i", "sine=880:d=90", "-map", "0", "-map", "1", "-map", "2",
		"-c:v", "libx264", "-preset", "ultrafast", "-bf", "3", "-g", "300", "-force_key_frames", "3.3,7.1,9,20,21,22,40,47,55.5,70,77", "-pix_fmt", "yuv420p", "-c:a", "ac3", "-ac", "6"}
	if out, err := exec.Command(bin, append(append(all, args...), path)...).CombinedOutput(); err != nil {
		t.Skipf("can't make a video here: %s", out)
	}
	return path
}

func serve(t *testing.T, path string) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, path) }))
	t.Cleanup(srv.Close)
	return srv.URL
}

func cuts(t *testing.T, path string) []float64 {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fi, _ := f.Stat()
	list, err := subs.Keyframes(t.Context(), f, fi.Size(), strings.TrimPrefix(filepath.Ext(path), "."))
	if err != nil || len(list) == 0 {
		t.Fatal(list, err)
	}
	var whole []float64
	for _, x := range list {
		whole = append(whole, x.At)
	}
	out, ok := Cuts(whole, 90)
	if !ok {
		t.Fatal(whole)
	}
	return out
}

func open(t *testing.T, w Want) *Video {
	t.Helper()
	e := &Engine{Log: slog.New(slog.DiscardHandler)}
	v, err := e.Open(w)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(v.Close)
	return v
}

// together reads pieces the way a player gets them, and gives how many pictures and
// what else ffmpeg finds.
func together(t *testing.T, v *Video, from, to int) (frames int, said string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	b, err := v.Init(ctx, v.starts[from])
	if err != nil {
		t.Fatal(err)
	}
	b = slices.Clone(b)
	for i := from; i < to; i++ {
		x, err := v.Piece(ctx, i)
		if err != nil {
			t.Fatal(i, err)
		}
		if len(x) == 0 {
			t.Fatalf("piece %d of %v is empty", i, v.starts)
		}
		// It starts where the playlist says.
		if at, ok := v.made.begins(x); !ok || at < v.starts[i]-.05 || at > v.starts[i]+.1 {
			t.Errorf("piece %d starts at %v, not %v", i, at, v.starts[i])
		}
		b = append(b, x...)
	}
	path := filepath.Join(t.TempDir(), "out.mp4")
	_ = os.WriteFile(path, b, 0o600)
	out, _ := exec.Command("ffmpeg", "-hide_banner", "-i", path, "-map", "0:v", "-f", "null", "-").CombinedOutput()
	all := regexp.MustCompile(`frame= *(\d+)`).FindAllStringSubmatch(string(out), -1)
	if len(all) > 0 {
		_, _ = fmt.Sscan(all[len(all)-1][1], &frames)
	}
	return frames, string(out)
}

func TestKeepsThePicture(t *testing.T) {
	t.Parallel()
	path := film(t)
	c := cuts(t, path)
	if len(c) < 9 || c[1] < 7 || c[1] > 7.2 {
		t.Fatal(c)
	}
	v := open(t, Want{Input: serve(t, path), Duration: 90, Video: 0, Audio: 2, CopyPicture: true, Cuts: c, Channels: 2})
	frames, said := together(t, v, 0, len(c))
	if frames < 2157 || frames > 2159 || !strings.Contains(said, "Audio: aac (LC)") || !strings.Contains(said, "640x360") {
		t.Errorf("%d frames in %s", frames, said)
	}
	if got := v.Codecs(); !strings.HasPrefix(got, "avc1.") || !strings.HasSuffix(got, ",mp4a.40.2") {
		t.Error(got)
	}
	// Back to what is no longer there, and from there on.
	v.mu.Lock()
	clear(v.pieces)
	v.mu.Unlock()
	if frames, said := together(t, v, 4, 6); frames == 0 || strings.Contains(said, "rror") {
		t.Errorf("%d frames in %s", frames, said)
	}
	if list := v.List(func(i int) string { return fmt.Sprint("p", i) }); strings.Count(list, "#EXTINF") != len(c) || !strings.Contains(list, `URI="p-1"`) || !strings.HasSuffix(list, "#EXT-X-ENDLIST\n") {
		t.Error(list)
	}
}

func TestMakesAnotherPicture(t *testing.T) {
	t.Parallel()
	path := film(t, "-pix_fmt", "yuv420p10le", "-color_trc", "smpte2084", "-color_primaries", "bt2020", "-colorspace", "bt2020nc")
	v := open(t, Want{Input: serve(t, path), Duration: 90, Video: 0, Audio: 1, Width: 320, Height: 180, Bits: 500_000, Colours: "HDR10", TenBit: true, Channels: 2})
	if len(v.starts) != 23 {
		t.Fatal(v.starts)
	}
	frames, said := together(t, v, 10, 23)
	if frames < 1197 || frames > 1200 || !strings.Contains(said, "320x180") || !strings.Contains(said, "yuv420p(tv, bt709") {
		t.Errorf("%d frames in %s", frames, said)
	}
}

func TestStopsWhenNobodyWatches(t *testing.T) {
	t.Parallel()
	v := open(t, Want{Input: serve(t, film(t)), Duration: 90, Video: 0, Audio: -1, Width: 320, Height: 180, Bits: 500_000})
	if _, err := v.Piece(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	// Two who want something else: the last one gets it, the other hears so.
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if _, err := v.Piece(ctx, 15); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Piece(ctx, 99); err == nil {
		t.Error("there is no such piece")
	}
	v.Close()
	if _, err := v.Piece(ctx, 3); err == nil || len(v.pieces) > 0 {
		t.Error("it goes on")
	}
}

func TestSaysWhenItCannot(t *testing.T) {
	t.Parallel()
	film(t) // or skip
	path := filepath.Join(t.TempDir(), "noise.mkv")
	_ = os.WriteFile(path, []byte("this is no video"), 0o600)
	v := open(t, Want{Input: serve(t, path), Duration: 90, Video: 0, Audio: -1, Width: 320, Height: 180, Bits: 500_000})
	if _, err := v.Piece(t.Context(), 0); err == nil {
		t.Error("it made something of noise")
	}
}

func TestCuts(t *testing.T) {
	t.Parallel()
	if got, ok := Cuts([]float64{0, 2, 4, 6, 8, 12, 24, 29.5}, 30); !ok || !slices.Equal(got, []float64{0, 6, 12, 24}) {
		t.Error(got, ok)
	}
	for _, whole := range [][]float64{nil, {0, 10, 50}} {
		if got, ok := Cuts(whole, 60); ok {
			t.Error("too far apart", got)
		}
	}
	if w, h := Fit(3840, 1608, 1920, 1080); w != 1920 || h != 804 {
		t.Error(w, h)
	}
}
