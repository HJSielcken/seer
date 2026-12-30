package stream

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/stream/streamtest"
	"github.com/HJSielcken/seer/internal/subs"
)

func TestSubtitlesOfStream(t *testing.T) {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	folder := filepath.Join(dir, "Film.2020.1080p-GRP")
	if err := os.MkdirAll(filepath.Join(folder, "Subs"), 0o755); err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for i := range 60 {
		fmt.Fprintf(&text, "%d\n00:00:%02d,100 --> 00:00:%02d,900\nLine %d\n\n", i+1, i, i, i)
	}
	srt := filepath.Join(folder, "Subs", "2_English.srt")
	if err := os.WriteFile(srt, []byte(text.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(folder, "Film.2020.1080p-GRP.mkv")
	if msg, err := exec.Command(bin, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=1280x720:r=24:d=60", "-i", srt, "-c:v", "libx264", "-preset", "ultrafast", "-c:s", "srt",
		"-metadata:s:s:0", "language=dut", "-metadata:s:s:0", "title=For all", video).CombinedOutput(); err != nil {
		t.Skipf("can't make a video here: %s", msg)
	}
	magnet := streamtest.Seed(t, dir, "Film.2020.1080p-GRP", 64<<10)
	e := engine(t, 1, 1)
	s, err := e.Open("me", Source{Name: "Film", Magnet: magnet, Pick: largest})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	if err := s.Started(ctx); err != nil {
		t.Fatal(err)
	}
	media := s.Media()
	x := media.Streams[len(media.Streams)-1]
	if x.Type != "Subtitle" || x.Title != "For all" || x.Language != "nld" || !s.Readable(x.Index) || s.Readable(99) {
		t.Fatalf("%+v", media.Streams)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.Serve(w, r, "video/x-matroska") }))
	defer srv.Close()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL, nil)
	req.Header.Set("Range", "bytes=0-1000")
	if resp, err := http.DefaultClient.Do(req); err != nil {
		t.Fatal(err)
	} else {
		resp.Body.Close()
	}
	for {
		cues, err := s.Inside(x.Index)
		if err != nil {
			t.Fatal(err)
		}
		if len(cues) == 60 && cues[59].Text == "Line 59" {
			break
		}
		if ctx.Err() != nil {
			t.Fatalf("%d lines", len(cues))
		}
		time.Sleep(20 * time.Millisecond)
	}
	list := s.Subtitles()
	if len(list) != 1 || list[0].Lang != "en" || !list[0].Torrent {
		t.Fatalf("%+v", list)
	}
	if cues, err := s.Text(ctx, list[0].Key); err != nil || len(cues) != 60 {
		t.Error(len(cues), err)
	}
	key := s.AddSubtitle(Subtitle{Name: "Mine", Lang: "nl"}, []subs.Cue{{Text: "Hoi"}})
	if cues, err := s.Text(ctx, key); err != nil || cues[0].Text != "Hoi" || s.Subtitles()[0].Name != "Mine" {
		t.Error(cues, err)
	}
	hi := s.AddSubtitle(Subtitle{Lang: "en"}, []subs.Cue{{Timing: "a", Text: "[door] Hi"}, {Timing: "b", Text: "[music]"}, {Timing: "c", Text: "MAN: Yes"}})
	if x := s.Subtitles(); x[0].Tags != subs.TagsIn || x[1].Tags != "" || x[2].Tags != "" {
		t.Errorf("%+v", x)
	}
	if err := s.Clean(ctx, hi, []int{3}); err != ErrChanged {
		t.Error(err)
	}
	if err := s.Clean(ctx, hi, []int{2}); err != nil {
		t.Fatal(err)
	}
	cues, err := s.Text(ctx, hi)
	if x := s.Subtitles()[0]; err != nil || cues[0].Text != "Hi" || cues[1].Text != "" || cues[2].Text != "MAN: Yes" || x.Tags != subs.TagsOut || x.Version != 1 {
		t.Error(cues, x, err)
	}
	if ok := s.Restore(hi); !ok || s.Restore(hi) {
		t.Error("restored?")
	}
	if cues, _ := s.Text(ctx, hi); cues[0].Text != "[door] Hi" || s.Subtitles()[0].Version != 2 {
		t.Error(cues)
	}
	// What comes in after the choice is cleaned too, and places are those that were seen.
	track := TrackKey(x.Index)
	if came, now, err := s.Look(ctx, track); err != nil || len(came) != 60 || now[0].Text != "Line 0" {
		t.Error(came, err)
	}
	s.subs.seen[track] = []subs.Cue{{Number: "9", Timing: "x", Text: "[kept]"}}
	if err := s.Clean(ctx, track, []int{0}); err != nil {
		t.Fatal(err)
	}
	if got := s.subs.changed[track].apply([]subs.Cue{{Timing: "y", Text: "[later]"}, {Number: "1", Timing: "x", Text: "[kept]"}}); got[0].Text != "" || got[1].Text != "[kept]" {
		t.Error(got)
	}
	want, err := subs.Hash(video)
	if got := s.Hash(ctx); err != nil || got != want {
		t.Error(got, want, err)
	}
}

func TestBeside(t *testing.T) {
	const big = 1 << 30
	pack := []File{{"Show/S01E01.mkv", big}, {"Show/S01E02.mkv", big}, {"Show/S01E01.en.srt", 9}, {"Show/S01E02.en.srt", 9}, {"Show/Subs/S01E02/3_Dutch.srt", 9}, {"Show/Subs/S01E01/3_Dutch.srt", 9}, {"Show/S01E02.idx", 9}}
	if got := besideOf(pack, 1); !reflect.DeepEqual(got, []int{3, 4}) {
		t.Error(got)
	}
	film := []File{{"Film/film.mp4", big}, {"Film/sample.mp4", big / 50}, {"Film/Subs/English.srt", 9}, {"Film/other.srt", 9}, {"Film/empty.srt", 0}, {"Film/large.srt", big}}
	if got := besideOf(film, 0); !reflect.DeepEqual(got, []int{2, 3}) {
		t.Error(got)
	}
}

// Somebody who jumps gets the text from there, and later what was skipped.
func TestWhatWasRead(t *testing.T) {
	s := &Stream{}
	r := &arrived{s: s}
	r.have(0, 100)
	r.have(300, 400)
	for at, want := range map[int64]int64{0: 100, 50: 100, 100: 100, 200: 200, 300: 400, 399: 400, 500: 500} {
		if s.at = at; r.missing() != want {
			t.Errorf("from %d: %d", at, r.missing())
		}
	}
	r.have(100, 300)
	if s.at = 0; r.missing() != 400 || len(r.done) != 1 {
		t.Error(r.done)
	}
}
