package subs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// film makes a video of a minute with a subtitle every other second, in two languages.
func film(t *testing.T, name string, args ...string) (string, []Cue) {
	t.Helper()
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	var cues []Cue
	for i := range 30 {
		at := time.Duration(i) * 2 * time.Second
		cues = append(cues, Cue{Timing: srtTiming(at+500*time.Millisecond, at+1500*time.Millisecond), Text: fmt.Sprintf("Line %d\nand more", i)})
	}
	srt, out := filepath.Join(dir, "a.srt"), filepath.Join(dir, name)
	if err := os.WriteFile(srt, FormatSRT(cues), 0o600); err != nil {
		t.Fatal(err)
	}
	all := append([]string{"-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=12:d=60", "-i", srt, "-i", srt, "-map", "0", "-map", "1", "-map", "2",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "24", "-metadata:s:s:0", "language=eng", "-metadata:s:s:1", "language=dut"}, args...)
	if msg, err := exec.Command(bin, append(all, out)...).CombinedOutput(); err != nil {
		t.Skipf("can't make a video here: %s", msg)
	}
	return out, cues
}

func TestComing(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		name string
		args []string
	}{
		{"text.mkv", []string{"-c:s", "srt"}},
		{"styled.mkv", []string{"-c:s:0", "ass", "-c:s:1", "srt"}},
		{"live.mkv", []string{"-c:s", "srt", "-live", "1"}}, // clusters of unknown size, no index
		{"text.mp4", []string{"-c:s", "mov_text"}},
		{"start.mp4", []string{"-c:s", "mov_text", "-movflags", "+faststart"}},
	} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			path, want := film(t, x.name, x.args...)
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			fi, _ := f.Stat()
			ctx := context.Background()
			c, err := NewComing(ctx, f, fi.Size(), strings.TrimPrefix(filepath.Ext(path), "."))
			if err != nil || len(c.Tracks) != 2 || !c.Tracks[0].Readable() || !SameLanguage(c.Tracks[1].Language, "nl") {
				t.Fatalf("%+v %v", c, err)
			}
			said := func(track int) []string {
				cues, err := c.Cues(c.Tracks[track])
				if err != nil {
					t.Fatal(err)
				}
				var out []string
				for _, q := range cues {
					out = append(out, q.Timing+" "+q.Text)
				}
				return out
			}
			all := make([]string, len(want))
			for i, q := range want {
				all[i] = q.Timing + " " + q.Text
			}
			// Somebody starts halfway, and later goes back to the start.
			read := int64(0)
			if err := c.Read(ctx, f, fi.Size()/2, func(at int64) { read = at }); err != nil {
				t.Fatal(err)
			}
			if got := said(0); len(got) < 8 || len(got) > 20 || !slices.Equal(got, all[len(all)-len(got):]) || read < fi.Size()/2 {
				t.Errorf("from halfway: %d, until %d of %d: %q", len(got), read, fi.Size(), got)
			}
			if err := c.Read(ctx, f, 0, func(int64) {}); err != nil {
				t.Fatal(err)
			}
			for i := range 2 {
				if got := said(i); !slices.Equal(got, all) {
					t.Errorf("track %d: %q", i, got)
				}
			}
			// What stops the reading is told.
			stop := errors.New("elsewhere")
			if err := c.Read(ctx, stopAt{f, fi.Size() / 3, stop}, 0, func(int64) {}); !errors.Is(err, stop) {
				t.Error(err)
			}
		})
	}
}

type stopAt struct {
	io.ReaderAt
	at  int64
	err error
}

func (s stopAt) ReadAt(b []byte, off int64) (int, error) {
	if off+int64(len(b)) > s.at {
		return 0, s.err
	}
	return s.ReaderAt.ReadAt(b, off)
}

func TestPlainStyled(t *testing.T) {
	for in, want := range map[string]string{
		`1,0,Default,,0,0,0,,{\i1}Hello,{\i0} you\Nthere`: "Hello, you\nthere",
		`1,0,Sign,,0,0,0,,{\p1}m 0 0 l 10 10{\p0}`:        "",
		`not a line`: "",
	} {
		if got := plainStyled(in); got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
}
