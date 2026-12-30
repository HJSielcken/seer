package subs

import (
	"bytes"
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The index of a file says where its whole pictures are, in every kind of file alike.
func TestKeyframes(t *testing.T) {
	t.Parallel()
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	for _, c := range []struct{ name, container string }{{"a.mkv", "mkv"}, {"a.mp4", "mp4"}} {
		path := filepath.Join(t.TempDir(), c.name)
		if out, err := exec.Command(bin, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=25:d=20", "-f", "lavfi", "-i", "sine=d=20",
			"-c:v", "libx264", "-preset", "veryfast", "-bf", "2", "-g", "50", "-keyint_min", "50", "-sc_threshold", "0", "-c:a", "aac", path).CombinedOutput(); err != nil {
			t.Skipf("can't make a video here: %s", out)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Keyframes(context.Background(), bytes.NewReader(b), int64(len(b)), c.container)
		if err != nil || len(got) != 10 {
			t.Fatal(c.name, len(got), err)
		}
		for i, x := range got {
			if math.Abs(x.At-float64(i)*2) > .03 || x.Offset <= 0 || x.Offset >= int64(len(b)) || i > 0 && x.Offset <= got[i-1].Offset {
				t.Errorf("%s: %d is %+v", c.name, i, x)
			}
		}
		if _, err := Keyframes(context.Background(), bytes.NewReader(b[:len(b)/3]), int64(len(b)/3), c.container); err == nil && c.container == "mp4" {
			t.Error("the index is at the end, so it isn't there")
		}
	}
}
