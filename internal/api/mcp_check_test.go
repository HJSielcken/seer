package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMCPCheckVideo has a script in place of ffmpeg, which for a file named
// slow never finishes.
func TestMCPCheckVideo(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
case "$*" in *slow.mkv*) exec sleep 600;; esac
echo run >> "` + bin + `/runs"
echo "[info]   Duration: 00:00:02.00, start: 0.000000, bitrate: 1 kb/s" >&2
echo "#tb 0: 1/1"; echo "#media_type 0: video"
echo "0, 0, 0, 1, 10, 0x0"; echo "0, 1, 1, 1, 10, 0x0"
echo "[Parsed_showinfo_0 @ 0x1] [info] n:0 pts:0 pts_time:0 duration:1 duration_time:1 fmt:a s:2x2 i:P" >&2
echo "[hevc @ 0x1] [error] Could not find ref with POC 1482" >&2
echo "[Parsed_showinfo_0 @ 0x1] [info] n:1 pts:1 pts_time:1 duration:1 duration_time:1 fmt:a s:2x2 i:P" >&2
`
	if err := os.WriteFile(filepath.Join(bin, "ffmpeg"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	m := newMCP(t)
	s := m.session()
	file, slow, outside := filepath.Join(m.library, "alien.mkv"), filepath.Join(m.library, "slow.mkv"), filepath.Join(t.TempDir(), "x.mkv")
	for _, p := range []string{file, slow, outside} {
		if err := os.WriteFile(p, []byte("video"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runs := func() int {
		b, _ := os.ReadFile(filepath.Join(bin, "runs"))
		return strings.Count(string(b), "run")
	}

	out, text, bad := call(t, s, "check_video", map[string]any{"path": file})
	if bad || out["state"] != "done" || !strings.Contains(text, `"totalProblems":1`) || !strings.Contains(text, "POC 1482") {
		t.Fatal(text)
	}
	call(t, s, "check_video", map[string]any{"path": file})
	if n := runs(); n != 1 {
		t.Error("the same check ran again", n)
	}
	call(t, s, "check_video", map[string]any{"path": file, "again": true})
	if n := runs(); n != 2 {
		t.Error("again did not check again", n)
	}

	for name, args := range map[string]map[string]any{
		"outside the library": {"path": outside}, "a folder": {"path": m.library}, "no file": {},
		"a wrong time": {"path": file, "from": "1:99"}, "the wrong way around": {"path": file, "from": "2:00", "to": "1:00"},
	} {
		if _, text, bad := call(t, s, "check_video", args); !bad {
			t.Errorf("%s: %s", name, text)
		}
	}

	// Stopping one that is going on, which answers whoever waits for it.
	answer := make(chan string)
	other := m.session()
	go func() {
		_, text, _ := call(t, other, "check_video", map[string]any{"path": slow})
		answer <- text
	}()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, text, _ := call(t, s, "check_video", map[string]any{"stop": true}); strings.Contains(text, "slow.mkv") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("nothing to stop")
		}
	}
	if text := <-answer; !strings.Contains(text, `"state":"stopped"`) {
		t.Error(text)
	}
}
