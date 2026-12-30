package play

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/stream"
	"github.com/HJSielcken/seer/internal/stream/streamtest"
	"github.com/HJSielcken/seer/internal/subs"
)

// torrent has the lab stream a file with the name, of noise or of film.
func (l *lab) torrent(t *testing.T, name string) (id string, data []byte) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		data = make([]byte, 3<<20)
		_, _ = rand.Read(data)
		_ = os.WriteFile(path, data, 0o600)
	} else if out, err := exec.Command(bin, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=1280x720:r=24:d=60", "-f", "lavfi", "-i", "sine=d=60",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac", "-metadata:s:a:0", "language=eng", path).CombinedOutput(); err != nil {
		t.Skipf("can't make a video here: %s", out)
	}
	data, _ = os.ReadFile(path)
	magnet := streamtest.Seed(t, dir, name, 256<<10)
	if l.Streams == nil {
		l.Streams = &stream.Engine{Log: slog.New(slog.DiscardHandler), Change: streamtest.Quiet,
			Settings: func() config.Stream { return config.Stream{Enabled: true, Streams: 2} }}
		t.Cleanup(l.Streams.Stop)
	}
	s, err := l.Streams.Open("kid", stream.Source{Name: name, Magnet: magnet, Pick: func([]stream.File) (int, error) { return 0, nil },
		Title: stream.Title{Type: "tv", TMDBID: 9, Name: "Elsewhere", Season: 1, Episode: 2, Line: "S01E02 Second", Poster: "/p.jpg"}})
	if err != nil {
		t.Fatal(err)
	}
	return s.ID, data
}

func TestStreamHereAndOnTV(t *testing.T) {
	t.Parallel()
	l, ctx := newLab(t, nil), context.Background()
	tv, tvID := l.newTV(t)
	id, data := l.torrent(t, "A.Show.S01E02.mp4")
	at := 12.0
	p, err := l.Start(ctx, kid, Request{Stream: id, Position: &at, Here: "00000000000000000000000000000001",
		Device: Device{Name: "Chrome on Linux", Containers: []string{"mp4"}, Video: []string{"h264"}, Audio: []string{"aac"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !p.Direct || p.Stream != id || p.MediaID != 0 || p.Title != "Elsewhere" || p.TitleType != "tv" || p.TMDBID != 9 || p.Line != "S01E02 Second" || p.Position != 12 || p.Type != "video/mp4" || p.Subtitles == nil || p.Next != nil {
		t.Errorf("%+v", p)
	}
	if _, err := exec.LookPath("ffmpeg"); err == nil && (p.Duration < 59 || p.Resolution != "720p" || len(p.AudioTracks) != 1 || p.Details.File.Container != "MP4") {
		t.Errorf("what it is made of: %+v", p)
	}
	w := l.get(kid, p.ID, "video.mp4", "bytes=1000-300999")
	if w.Code != http.StatusPartialContent || !bytes.Equal(w.Body.Bytes(), data[1000:301000]) || w.Header().Get("Content-Type") != "video/mp4" {
		t.Errorf("%d %v", w.Code, w.Header())
	}
	// Jellyfin hears nothing of it, also not where they are.
	calls := len(l.jf.calls)
	if _, err := l.Seen(ctx, kid, p.ID, Report{Position: 30, Plays: true}); err != nil {
		t.Fatal(err)
	}
	if len(l.jf.calls) != calls {
		t.Errorf("Jellyfin was asked: %v", l.jf.calls[calls:])
	}

	// Somebody adds a subtitle, which is on from then on.
	st, _ := l.Streams.Get(id)
	key := st.AddSubtitle(stream.Subtitle{Name: "A.Show.S01E02-GRP", Lang: "nl"}, []subs.Cue{{Timing: "00:00:01,000 --> 00:00:02,500", Text: "Hoi"}})
	now, err := l.SubtitlesChanged(ctx, kid, p.ID, Changed{Key: key, Subtitle: -1})
	if err != nil || len(now.Subtitles) != 1 || now.Subtitle != now.Subtitles[0].Index || now.Subtitles[0].Label != "Dutch" || now.Subtitles[0].Source != "downloaded" || now.Subtitles[0].Live {
		t.Fatalf("%+v %v", now, err)
	}
	if w := l.get(kid, p.ID, fmt.Sprintf("subtitles/%d.vtt", now.Subtitle), ""); !strings.Contains(w.Body.String(), "00:00:01.000 --> 00:00:02.500\nHoi") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	// Without what is for the hearing-impaired it has another address, so a screen reads it again.
	hi := st.AddSubtitle(stream.Subtitle{Name: "x", Lang: "en"}, []subs.Cue{{Timing: "00:00:01,000 --> 00:00:02,500", Text: "[door] Hello"}, {Timing: "00:00:03,000 --> 00:00:04,500", Text: "[music]"}})
	was, err := l.SubtitlesChanged(ctx, kid, p.ID, Changed{Key: hi, Subtitle: now.Subtitle})
	if err != nil || was.Subtitles[0].Tags != subs.TagsIn {
		t.Fatalf("%+v %v", was, err)
	}
	if err := st.Clean(ctx, hi, nil); err != nil {
		t.Fatal(err)
	}
	is, err := l.SubtitlesChanged(ctx, kid, p.ID, Changed{Key: hi, Same: true, Subtitle: was.Subtitle})
	if err != nil || is.Subtitle != was.Subtitle {
		t.Fatalf("%+v %v", is, err)
	}
	i := slices.IndexFunc(is.Subtitles, func(x Track) bool { return x.Key == hi })
	if x := is.Subtitles[i]; x.Tags != subs.TagsOut || x.Source != "cleaned" || x.URL == was.Subtitles[0].URL {
		t.Errorf("%+v", x)
	}
	if w := l.get(kid, p.ID, fmt.Sprintf("subtitles/%d-1.vtt", is.Subtitle), ""); !strings.Contains(w.Body.String(), "\nHello") || strings.Contains(w.Body.String(), "[") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if _, err := l.SubtitlesChanged(ctx, kid, p.ID, Changed{Key: key, Subtitle: is.Subtitle}); err != nil {
		t.Fatal(err)
	}
	if err := l.SetDelay(ctx, kid, p.ID, Delay{now.Subtitle, 1.5}); err != nil {
		t.Error(err)
	}

	// To the TV: the same stream goes on there.
	m, err := l.Move(ctx, kid, MoveRequest{From: Place{Play: p.ID}, To: Place{TV: tvID}})
	if err != nil || m.Stream != id {
		t.Fatal(m, err)
	}
	until(t, "it plays on the TV", func() bool { return l.cast().State == "playing" })
	if c := l.cast(); c.Playback.Stream != id || c.Playback.Title != "Elsewhere" || !c.Playback.Direct ||
		c.Playback.Subtitle != now.Subtitle || c.Playback.Subtitles[1].Delay != 1.5 {
		t.Errorf("%+v", c.Playback)
	}
	until(t, "the browser is off", func() bool { _, err := l.find(kid, p.ID); return errors.Is(err, ErrMoved) })
	if n := len(tv.Loads()); n != 1 {
		t.Error(n, "loads")
	}
	l.Streams.Close(id)
	if _, err := l.Streams.Get(id); err != nil {
		t.Error("it stays while the TV plays it")
	}
	if err := l.Control(ctx, tvID, "stop", Control{}); err != nil {
		t.Fatal(err)
	}
	l.Streams.Close(id)
	if _, err := l.Start(ctx, kid, Request{Stream: id}); !errors.Is(err, stream.ErrGone) {
		t.Error(err)
	}
}

func TestAnotherTorrent(t *testing.T) {
	t.Parallel()
	l, ctx := newLab(t, nil), context.Background()
	_, tvID := l.newTV(t)
	a, _ := l.torrent(t, "A.Show.S01E02.mp4")
	at := 12.0
	if err := l.Cast(ctx, kid, tvID, Request{Stream: a, Position: &at}); err != nil {
		t.Fatal(err)
	}
	until(t, "it plays", func() bool { return l.cast().State == "playing" })
	b, _ := l.torrent(t, "A.Show.S01E02.720p.mp4")
	if err := l.Control(ctx, tvID, "torrent", Control{Stream: "nothing"}); !errors.Is(err, stream.ErrGone) {
		t.Error(err)
	}
	if c := l.cast(); c.State != "playing" || c.Playback.Stream != a {
		t.Errorf("one that isn't there stopped it: %+v", c)
	}
	if err := l.Control(ctx, tvID, "torrent", Control{Stream: b}); err != nil {
		t.Fatal(err)
	}
	until(t, "the other one plays", func() bool { c := l.cast(); return c.State == "playing" && c.Playback.Stream == b })
	if c := l.cast(); c.Position < 12 || c.Position > 20 {
		t.Error("it goes on at", c.Position)
	}
	l.Streams.Close(a)
	if _, err := l.Streams.Get(a); err == nil {
		t.Error("the first is still in use")
	}
}

// A phone or browser gets the order when it plays the other one, and else it goes on.
func TestAnotherTorrentOnBrowser(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	l, ctx := newLab(t, nil), context.Background()
	a, _ := l.torrent(t, "A.Show.S01E02.mp4")
	p, err := l.Start(ctx, kid, Request{Stream: a, Here: phoneID, Device: Device{Name: "Firefox", Containers: []string{"mp4"}, Video: []string{"h264"}, Audio: []string{"aac"}}})
	if err != nil {
		t.Fatal(err)
	}
	x := l.plays(p)
	until(t, "it is in the list", func() bool { c := l.there(phoneID); return c != nil && c.State == "playing" })
	b, _ := l.torrent(t, "A.Show.S01E02.720p.mkv")
	var unfit UnfitError
	if err := l.Steer(ctx, kid, onScreen+phoneID, "torrent", Control{Stream: b}); !errors.As(err, &unfit) {
		t.Error("it doesn't play mkv", err)
	}
	c, _ := l.torrent(t, "A.Show.S01E02.720p.mp4")
	if err := l.Steer(ctx, kid, onScreen+phoneID, "torrent", Control{Stream: c}); err != nil {
		t.Fatal(err)
	}
	if m := <-x.did; m["type"] != "TORRENT" || m["stream"] != c {
		t.Error(m)
	}
}

// The app on an LG TV starts one itself, and a phone can steer that.
func TestStreamStartedOnLG(t *testing.T) {
	t.Parallel()
	l := newLG(t)
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	id, _ := l.torrent(t, "A.Show.S01E02.mp4")
	at := 12.0
	o := l.plays(t, Request{Stream: id, Position: &at})
	go o.listen(ctx)
	until(t, "it plays", func() bool { return l.cast().State == "playing" })
	if c := l.cast(); !c.ByTV || c.Playback.Stream != id || c.Position < 12 {
		t.Errorf("%+v", c)
	}
	if err := l.Control(ctx, l.cast().TV.ID, "pause", Control{}); err != nil {
		t.Fatal(err)
	}
	until(t, "paused", func() bool { return l.cast().State == "paused" })
}

func TestStreamTracks(t *testing.T) {
	t.Parallel()
	got := streamTracks(jellyfin.Source{Streams: []jellyfin.Stream{
		{Type: "Video"}, {Type: "Subtitle", Index: 2, Language: "nld", Text: true}, {Type: "Subtitle", Index: 3, Language: "eng", Title: "SDH", HI: true, Text: true}, {Type: "Subtitle", Index: 4, Text: true}}})
	want := []Track{
		{Index: 2, Name: "Dutch", Lang: "nld", Key: "track:2", Source: "embedded", Live: true, rank: 1},
		{Index: 3, Name: "SDH", Lang: "eng", Key: "track:3", Source: "embedded", Live: true},
		{Index: 4, Name: "Track 4", Key: "track:4", Source: "embedded", Live: true, rank: 1},
	}
	if !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
}

func TestStreamThatDoesNotFit(t *testing.T) {
	t.Parallel()
	l, ctx := newLab(t, nil), context.Background()
	if _, err := l.Start(ctx, kid, Request{Stream: "x"}); !errors.Is(err, stream.ErrGone) {
		t.Error("without an engine", err)
	}
	id, _ := l.torrent(t, "A.Show.S01E02.mkv")
	var unfit UnfitError
	if _, err := l.Start(ctx, kid, Request{Stream: id, Device: Device{Name: "Firefox on Linux"}}); !errors.As(err, &unfit) || unfit.Why != "Firefox on Linux doesn't play MKV files" {
		t.Error(err)
	}
	// A phone that waits gets it by its ID.
	if _, err := l.Move(ctx, kid, MoveRequest{To: Place{Screen: "nobody"}, Wish: Request{Stream: id}}); !errors.Is(err, errNotOpen) {
		t.Error(err)
	}
}

func TestFits(t *testing.T) {
	t.Parallel()
	video := func(s jellyfin.Stream) jellyfin.Stream { s.Type = "Video"; return s }
	audio := func(codec string, index int) jellyfin.Stream {
		return jellyfin.Stream{Type: "Audio", Codec: codec, Index: index}
	}
	file := func(container string, l ...jellyfin.Stream) jellyfin.Source {
		return jellyfin.Source{Container: container, Streams: l}
	}
	hd := video(jellyfin.Stream{Codec: "h264", Width: 1920, Height: 800, BitDepth: 8, VideoRangeType: "SDR"})
	uhd := video(jellyfin.Stream{Codec: "hevc", Width: 3840, Height: 2160, BitDepth: 10, VideoRangeType: "HDR10"})
	phone := Device{Containers: []string{"mp4", "mkv"}, Video: []string{"h264", "hevc"}, Audio: []string{"aac", "eac3"}, HDR: true}
	browser := Device{}.clean()
	for _, c := range []struct {
		name  string
		d     Device
		app   bool
		src   jellyfin.Source
		no    string
		sound int
	}{
		{"all is fine", browser, false, file("mp4", hd, audio("aac", 1)), "", 1},
		{"no sound", browser, false, file("mp4", hd), "", -1},
		{"container", browser, false, file("mkv", hd, audio("aac", 1)), "%s doesn't play MKV files", -1},
		{"picture", browser, false, file("mp4", uhd), "%s can't show HEVC", -1},
		{"sound", browser, false, file("mp4", hd, audio("ac3", 1)), "%s can't play Dolby Digital sound", -1},
		{"a browser takes the first", browser, false, file("mp4", hd, audio("ac3", 1), audio("aac", 2)), "%s can't play Dolby Digital sound", -1},
		{"the app takes what it can", phone, true, file("mkv", hd, audio("truehd", 1), audio("eac3", 2)), "", 2},
		{"HDR", phone, true, file("mkv", uhd, audio("aac", 1)), "", 1},
		{"no HDR", Device{Containers: phone.Containers, Video: phone.Video, Audio: phone.Audio}, true, file("mkv", uhd), noHDR, -1},
		{"too large", Device{Containers: phone.Containers, Video: phone.Video, Audio: phone.Audio, HDR: true, MaxHeight: 1080}, false, file("mkv", uhd), noSize, -1},
		{"Dolby Vision alone", phone, true, file("mkv", video(jellyfin.Stream{Codec: "hevc", VideoRangeType: "DOVI"})), noHDR, -1},
		{"mpv plays all", Device{Mpv: true}, false, file("avi", video(jellyfin.Stream{Codec: "mpeg4"}), audio("dts", 1)), "", 1},
	} {
		sound, no := fits(c.d, c.app, c.src)
		got := -1
		if sound != nil {
			got = sound.Index
		}
		if no != c.no || got != c.sound {
			t.Errorf("%s: %q, sound %d", c.name, no, got)
		}
	}
	p := &Player{} // that has nothing to convert with
	unfit := func(d Device, title, site string) string {
		_, no := p.Offer(d, false, title, site, release.Parse(title))
		return no
	}
	for title, want := range map[string]string{
		"Film.2020.1080p.WEB-DL.DDP5.1.H.264-GRP":   "This screen doesn't play MKV files",
		"Film (2020) [1080p] [WEBRip] [YTS.MX]":     "",
		"Film.2020.1080p.WEB.x265.AAC.mp4":          "This screen can't show HEVC",
		"Film.2020.1080p.BluRay.x264.AC3.mp4":       "This screen can't play Dolby Digital sound",
		"Film.2020.DVDRip.XviD-GRP":                 "This screen doesn't play AVI files",
		"Film.2020.1080p.10bit.BluRay.x264.AAC.mp4": "This screen can't show this colour depth",
	} {
		if got := unfit(browser, title, ""); got != want {
			t.Errorf("%s: %q", title, got)
		}
	}
	if got := unfit(browser, "Film 2020 1080p", "YTS"); got != "" {
		t.Error("YTS has MP4 files", got)
	}
	if got := unfit(tvDevice("Chromecast Ultra", sendBest), "Film.2020.2160p.WEB.H265.HDR.DDP5.1.mp4", ""); got != "" {
		t.Error(got)
	}
}

func TestDeviceOf(t *testing.T) {
	t.Parallel()
	l := newLab(t, nil)
	_, id := l.newTV(t)
	d, app, err := l.DeviceOf(kid, id)
	if err != nil || app || len(d.Containers) == 0 || d.Name == "" {
		t.Error(d, app, err)
	}
	if _, _, err := l.DeviceOf(store.User{ID: "x"}, onScreen+"abc"); !errors.Is(err, errNotOpen) {
		t.Error(err)
	}
	if _, _, err := l.DeviceOf(kid, "nothing"); !errors.Is(err, ErrNoTV) {
		t.Error(err)
	}
}
