package videocheck

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestClock(t *testing.T) {
	for text, want := range map[string]float64{"32:50": 1970, "1:02:03": 3723, "90": 90, "0:30.5": 30.5} {
		if got, err := ParseClock(text); err != nil || got != want {
			t.Errorf("%s: %v %v", text, got, err)
		}
	}
	for _, text := range []string{"", "1:75", "-3", "a", "1:2:3:4", "NaN"} {
		if got, err := ParseClock(text); err == nil {
			t.Errorf("%s: %v", text, got)
		}
	}
	if got := Clock(3723.9); got != "1:02:03" {
		t.Error(got)
	}
}

// feed is what ffmpeg says of a video of 100 seconds with a picture a second,
// without those in a hole.
func feed(c *Check, until, holeFrom, holeTo int) {
	c.message("[info]   Duration: 00:01:40.00, start: 0.000000, bitrate: 3114 kb/s")
	for _, l := range []string{"#tb 0: 1/1000", "#media_type 0: video", "#tb 1: 1/1000", "#media_type 1: audio"} {
		c.packet(l)
	}
	for i := range until {
		if i == 70 {
			c.message("[h264 @ 0x7f8442eba980] [error] error while decoding MB 65 27")
			c.message("[h264 @ 0x7f8442eba981] [error] error while decoding MB 12 3")
			c.message("[dec:h264 @ 0x7f8442eba981] [warning] corrupt decoded frame")
			c.message("[vost#1:0 @ 0x7f8442eba981] [warning] Discarding stream metadata 'DURATION'")
		}
		if i < holeFrom || i >= holeTo {
			c.packet(fmt.Sprintf("0, %d, %d, 1000, 100000, 0x4ffd5483", i*1000, i*1000))
			c.message(fmt.Sprintf("[Parsed_showinfo_0 @ 0x7f] [info] n: %d pts: %d pts_time:%d       duration:   1000 duration_time:1       fmt:yuv420p cl:left sar:1/1 s:1280x720 i:P iskey:1 type:I", i, i*1000, i))
		}
		c.packet(fmt.Sprintf("1, %d, %d, 1000, 1000, 0x4ffd5483", i*1000, i*1000))
	}
	c.done = true
}

func TestReport(t *testing.T) {
	c := New(Options{})
	feed(c, 100, 20, 24)
	r := c.Report()
	if r.Total != 2 || r.Pictures != 96 || r.Sound != 1 || r.Checked != "0:00:00 to 0:01:40" || r.BitRate == nil {
		t.Fatalf("%+v", r)
	}
	if p := r.Problems[0]; p.Kind != kindHole || p.From != "0:00:20" || p.To != "0:00:24" {
		t.Errorf("%+v", p)
	}
	if p := r.Problems[1]; p.Kind != kindDamage || p.From != "0:01:09" || p.Errors != 3 || len(p.Says) != 2 || strings.Contains(p.Says[0], "0x") {
		t.Errorf("%+v", p)
	}

	c = New(Options{})
	feed(c, 60, 0, 0)
	if r := c.Report(); r.Total != 1 || r.Problems[0].Kind != kindEnds || r.Problems[0].From != "0:01:00" {
		t.Errorf("cut off: %+v", r)
	}

	// What is wrong outside the part isn't told.
	c = New(Options{From: 30, To: 60})
	feed(c, 61, 20, 24)
	if r := c.Report(); r.Total != 0 || r.Pictures != 31 {
		t.Errorf("part: %+v", r)
	}
}

// TestFFmpeg checks real files, where ffmpeg is installed.
func TestFFmpeg(t *testing.T) {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	good := filepath.Join(t.TempDir(), "good.mkv")
	if out, err := exec.Command(bin, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=24:d=60", "-f", "lavfi", "-i", "sine=d=60",
		"-c:v", "mpeg4", "-b:v", "1M", "-c:a", "ac3", good).CombinedOutput(); err != nil {
		t.Skipf("%s", out)
	}
	whole, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	check := func(name string, content []byte, o Options) Report {
		t.Helper()
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		c := New(o)
		if err := c.Run(context.Background(), path); err != nil {
			t.Fatal(err)
		}
		return c.Report()
	}
	if r := check("good.mkv", whole, Options{}); r.Total != 0 || r.Pictures != 60*24 {
		t.Errorf("good: %+v", r)
	}
	if r := check("good.mkv", whole, Options{From: 30, To: 40}); r.Total != 0 || r.Pictures < 230 || r.Pictures > 245 {
		t.Errorf("part of good: %+v", r)
	}
	broken := append([]byte{}, whole...)
	clear(broken[len(broken)/2 : len(broken)/2+len(broken)/20])
	for _, o := range []Options{{}, {Quick: true}, {From: 25, To: 35}} {
		r := check("broken.mkv", broken, o)
		if r.Total == 0 {
			t.Errorf("broken, %+v: %+v", o, r)
		}
		for _, p := range r.Problems {
			if at, _ := ParseClock(p.From); at < 24 || at > 36 {
				t.Errorf("broken, %+v: %+v", o, p)
			}
		}
	}
	if r := check("broken.mkv", broken, Options{From: 5, To: 15}); r.Total != 0 {
		t.Errorf("good part of broken: %+v", r)
	}
	if r := check("cut.mkv", whole[:len(whole)/2], Options{}); r.Total == 0 || r.Problems[len(r.Problems)-1].Kind != kindEnds {
		t.Errorf("cut off: %+v", r)
	}
	if r := check("text.mkv", []byte("this is no video"), Options{}); r.Total != 1 || r.Problems[0].Kind != kindOpen {
		t.Errorf("no video: %+v", r)
	}
}
