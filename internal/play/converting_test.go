package play

import (
	"context"
	"log/slog"
	"net/http"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/HJSielcken/seer/internal/convert"
	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/release"
)

func TestPlan(t *testing.T) {
	t.Parallel()
	video := func(s jellyfin.Stream) jellyfin.Stream { s.Type = "Video"; return s }
	audio := func(codec string, index int) jellyfin.Stream {
		return jellyfin.Stream{Type: "Audio", Codec: codec, Index: index, Channels: 6}
	}
	file := func(container string, l ...jellyfin.Stream) jellyfin.Source {
		return jellyfin.Source{Container: container, Streams: l, RunTimeTicks: 100 * jellyfin.Ticks, Bitrate: 10_000_000}
	}
	hd := video(jellyfin.Stream{Codec: "h264", Width: 1920, Height: 800, BitDepth: 8, VideoRangeType: "SDR"})
	hevc := video(jellyfin.Stream{Codec: "hevc", Width: 1920, Height: 1080, BitDepth: 10, VideoRangeType: "SDR"})
	hdr := video(jellyfin.Stream{Codec: "hevc", Width: 3840, Height: 1600, BitDepth: 10, VideoRangeType: "HDR10"})
	dv := func(kind string) jellyfin.Stream { x := hdr; x.VideoRangeType = kind; return x }
	browser := Device{}.clean()
	ultra := tvDevice("Chromecast Ultra", sendBest)
	oled := tvDevice("OLED55C34LA", sendBest)
	phone := Device{Containers: []string{"mp4", "mkv"}, Video: []string{"h264", "hevc"}, Audio: []string{"aac", "eac3"}, HDR: true, MaxHeight: 2160}.clean()
	redraw := browser
	redraw.Redraw = true
	two, zero := 2, 0
	whole := []float64{0, 3, 6, 9}
	for _, c := range []struct {
		name     string
		d        Device
		app      bool
		src      jellyfin.Source
		audio    *int
		quality  string
		whole    []float64
		converts string
		no       string
		reasons  string
		check    func(w convert.Want) bool
	}{
		{name: "as it is", d: browser, src: file("mp4", hd, audio("aac", 1))},
		{name: "another package", d: browser, src: file("mkv", hd, audio("aac", 1)), converts: "container", reasons: "ContainerNotSupported",
			check: func(w convert.Want) bool {
				return w.CopyPicture && w.CopySound && len(w.Cuts) > 0 && w.Audio == 1 && w.Tag == ""
			}},
		{name: "the sound", d: browser, src: file("mkv", hd, audio("dts", 1)), converts: "sound", reasons: "ContainerNotSupported,AudioCodecNotSupported",
			check: func(w convert.Want) bool { return w.CopyPicture && !w.CopySound && w.Channels == 2 }},
		{name: "six channels", d: ultra, src: file("mkv", hd, audio("dts", 1)), converts: "sound", reasons: "ContainerNotSupported,AudioCodecNotSupported",
			check: func(w convert.Want) bool { return w.Channels == 6 }},
		{name: "the picture", d: browser, src: file("mkv", hevc, audio("aac", 1)), converts: "picture", reasons: "ContainerNotSupported,VideoCodecNotSupported",
			check: func(w convert.Want) bool {
				return !w.CopyPicture && w.CopySound && w.Width == 1920 && w.Height == 1080 && w.Bits == bestBits && w.TenBit && w.Colours == ""
			}},
		{name: "HDR and too large", d: browser, src: file("mkv", hdr, audio("eac3", 1)), converts: "picture", reasons: "ContainerNotSupported,VideoCodecNotSupported,AudioCodecNotSupported",
			check: func(w convert.Want) bool { return w.Width == 1920 && w.Height == 800 && w.Colours == "HDR10" }},
		{name: "HDR stays", d: ultra, src: file("mkv", hdr, audio("eac3", 1)), converts: "container", reasons: "ContainerNotSupported",
			check: func(w convert.Want) bool { return w.CopyPicture && w.CopySound && w.Tag == "hvc1" && !w.PlainHDR }},
		{name: "Dolby Vision with HDR10 for who doesn't know it", d: Device{Containers: []string{"mp4"}, Video: []string{"hevc"}, Audio: []string{"eac3"}, HDR: true}, src: file("mkv", dv("DOVIWithHDR10"), audio("eac3", 1)), converts: "container", reasons: "ContainerNotSupported",
			check: func(w convert.Want) bool { return w.PlainHDR && w.Tag == "hvc1" }},
		{name: "Dolby Vision alone", d: ultra, src: file("mkv", dv("DOVI"), audio("eac3", 1)), converts: "container", reasons: "ContainerNotSupported",
			check: func(w convert.Want) bool { return w.Tag == "dvh1" }},
		{name: "its colours are lost", d: browser, src: file("mkv", dv("DOVI"), audio("eac3", 1)), no: noHDR},
		{name: "they would be lost", d: ultra, src: file("mkv", dv("DOVI"), audio("eac3", 1)), whole: []float64{}, no: noHDR},
		{name: "sooner in pieces", d: oled, src: file("mp4", hd, audio("aac", 1)), converts: "container", reasons: startsFaster},
		{name: "no index", d: browser, src: file("mkv", hd, audio("aac", 1)), whole: []float64{}, converts: "picture", reasons: "ContainerNotSupported," + noIndex},
		{name: "no index, but it plays it", d: oled, src: file("mp4", hd, audio("aac", 1)), whole: []float64{}},
		{name: "another sound", d: browser, src: file("mp4", hd, audio("aac", 1), audio("aac", 2)), audio: &two, converts: "container", reasons: "SecondaryAudioNotSupported",
			check: func(w convert.Want) bool { return w.Audio == 2 && w.CopySound }},
		{name: "the app chooses the sound itself", d: phone, app: true, src: file("mkv", hd, audio("aac", 1), audio("aac", 2)), audio: &two},
		{name: "unless the phone lacks it", d: phone, app: true, src: file("mkv", hd, audio("aac", 1), audio("dts", 2)), audio: &two, converts: "sound", reasons: "AudioCodecNotSupported,SecondaryAudioNotSupported"},
		{name: "a sound that isn't there", d: browser, src: file("mp4", hd, audio("aac", 1)), audio: &zero},
		{name: "less data", d: phone, app: true, src: file("mkv", hd, audio("aac", 1)), quality: "720p", converts: "picture", reasons: "ContainerBitrateExceedsLimit",
			check: func(w convert.Want) bool { return w.Width == 1280 && w.Bits == 4_000_000 }},
		{name: "it was that small", d: phone, app: true, src: file("mkv", hd, audio("aac", 1)), quality: "original"},
		{name: "it failed", d: redraw, src: file("mp4", hd, audio("aac", 1)), converts: "picture", reasons: "DirectPlayError"},
		{name: "mpv", d: Device{Mpv: true}, src: file("avi", hevc, audio("dts", 1)), quality: "480p"},
		{name: "without sound", d: browser, src: file("mkv", hd), converts: "container", reasons: "ContainerNotSupported",
			check: func(w convert.Want) bool { return w.Audio == -1 }},
	} {
		if c.whole == nil {
			c.whole = whole
			for x := 12.0; x < 100; x += 5 {
				c.whole = append(c.whole, x)
			}
		}
		how, no := planFor(c.d, c.app, c.src, c.audio, quality(c.quality), true, func() []float64 { return c.whole })
		if how.converts != c.converts || no != c.no || strings.Join(how.reasons, ",") != c.reasons || c.check != nil && !c.check(how.want) {
			t.Errorf("%s: %q %q %v %+v", c.name, how.converts, no, how.reasons, how.want)
		}
		if c.converts != "" { // the words for it tell the same
			d := details(c.src, max(how.want.Audio, 0), how.address(), how.converts, "TV")
			if c.converts == "picture" != strings.Contains(d.Sent.Video, "H.264") && c.src.Streams[0].Codec != "h264" || len(d.Reasons) != len(how.reasons) {
				t.Errorf("%s: %+v", c.name, d)
			}
		}
	}
}

func TestOffer(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	p := &Player{Convert: &convert.Engine{Log: slog.New(slog.DiscardHandler)}}
	got := map[string]string{}
	for _, title := range []string{"Film.2020.1080p.WEB-DL.DDP5.1.H.264-GRP", "Film.2020.1080p.WEB.H264.AAC-GRP", "Film (2020) [1080p] [WEBRip] [YTS.MX]", "Film.2020.2160p.WEB.H265.HDR-GRP"} {
		converts, no := p.Offer(Device{}.clean(), false, title, "", release.Parse(title))
		got[title] = converts + no
	}
	want := map[string]string{"Film.2020.1080p.WEB-DL.DDP5.1.H.264-GRP": "sound", "Film.2020.1080p.WEB.H264.AAC-GRP": "container",
		"Film (2020) [1080p] [WEBRip] [YTS.MX]": "", "Film.2020.2160p.WEB.H265.HDR-GRP": "picture"}
	if !reflect.DeepEqual(got, want) {
		t.Error(got)
	}
}

// A browser gets an MKV in pieces, and after that with a smaller picture.
func TestConvertedStream(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	l, ctx := newLab(t, nil), context.Background()
	l.Convert = &convert.Engine{Log: slog.New(slog.DiscardHandler)}
	id, _ := l.torrent(t, "A.Show.S01E02.mkv")
	at := 40.0
	p, err := l.Start(ctx, kid, Request{Stream: id, Position: &at, Device: Device{Name: "Firefox"}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Direct || p.Converts != "container" || !strings.HasSuffix(p.URL, "/master.m3u8") || p.Type != "application/x-mpegURL" || len(p.AudioTracks) != 1 ||
		strings.Join(p.Qualities, " ") != "original 720p 480p" || p.Quality != "original" || p.Details.Sent.Container != "HLS, MP4" || p.Details.Sent.Video != p.Details.File.Video {
		t.Errorf("%+v", p)
	}
	master := l.get(kid, p.ID, "master.m3u8", "").Body.String()
	if !strings.Contains(master, "avc1.") || !strings.Contains(master, "mp4a.40.2") || !strings.Contains(master, "RESOLUTION=1280x720") || !strings.Contains(master, "\nv0.m3u8\n") || strings.Contains(master, "VIDEO-RANGE") {
		t.Error(master)
	}
	list := l.get(kid, p.ID, "v0.m3u8", "").Body.String()
	if !strings.Contains(list, `URI="v0-init.mp4"`) || !strings.Contains(list, "\nv0-0.mp4\n") || !strings.Contains(list, "#EXT-X-ENDLIST") {
		t.Error(list)
	}
	for _, part := range []string{"v0-init.mp4", "v0-3.mp4", "v0-0.mp4"} {
		if w := l.get(kid, p.ID, part, ""); w.Code != http.StatusOK || w.Body.Len() < 500 || w.Header().Get("Content-Type") != "video/mp4" {
			t.Error(part, w.Code, w.Body.Len())
		}
	}
	for _, part := range []string{"v0-999.mp4", "video.mp4", "v1.m3u8", "x"} {
		if w := l.get(kid, p.ID, part, ""); w.Code != http.StatusNotFound {
			t.Error(part, w.Code)
		}
	}
	q, err := l.Start(ctx, kid, Request{Stream: id, Quality: "480p", Instead: p.ID, Device: Device{Name: "Firefox"}})
	if err != nil {
		t.Fatal(err)
	}
	if q.Converts != "picture" || q.Quality != "480p" || !strings.Contains(q.Details.Sent.Video, "854 × 480") {
		t.Errorf("%+v", q.Details)
	}
	if s := l.get(kid, q.ID, "master.m3u8", "").Body.String(); !strings.Contains(s, "RESOLUTION=854x480") {
		t.Error(s)
	}
	for _, x := range []Playback{p, q} {
		if err := l.Stop(ctx, kid, x.ID, nil, false); err != nil {
			t.Error(err)
		}
	}
}

// A TV that is slow with files gets pieces, and when it turns those down a picture that
// every TV shows.
func TestConvertedOnTV(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	l, ctx := newLab(t, nil), context.Background()
	l.Convert = &convert.Engine{Log: slog.New(slog.DiscardHandler)}
	tv, tvID := l.newTV(t)
	tries := 0
	tv.Refuses = func(string) bool { tries++; return tries < 3 }
	id, _ := l.torrent(t, "A.Show.S01E02.mkv")
	if err := l.Cast(ctx, kid, tvID, Request{Stream: id}); err != nil {
		t.Fatal(err)
	}
	until(t, "it plays", func() bool { return l.cast().State == "playing" })
	if p := l.cast().Playback; p.Converts != "picture" || p.Details.Reasons[0].Code != "TVRefused" {
		t.Errorf("%+v", p)
	}
}
