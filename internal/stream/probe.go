package stream

import (
	"context"
	"errors"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/HJSielcken/seer/internal/jellyfin"
)

// probe has ffmpeg read the start of the video and tell what it is made of. Without
// ffmpeg only the name of the file says something.
func (e *Engine) probe(ctx context.Context, s *Stream) (jellyfin.Source, error) {
	s.mu.Lock()
	name, size := s.file.DisplayPath(), s.file.Length()
	s.mu.Unlock()
	out := jellyfin.Source{Path: path.Base(name), Size: size, Container: strings.TrimPrefix(strings.ToLower(path.Ext(name)), ".")}
	e.mu.Lock()
	in := e.inside
	e.mu.Unlock()
	if in == nil {
		return out, ErrGone
	}
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		// Wait for the start all the same.
		r := s.reader(ctx, true)
		defer r.Close()
		_, err := r.Read(make([]byte, 1))
		return out, err
	}
	cmd := exec.CommandContext(ctx, bin, "-hide_banner", "-nostdin",
		// A video can't make it open anything else.
		"-protocol_whitelist", "http,tcp", "-format_whitelist", "matroska,mov,avi,mpegts,asf,mpeg,flv",
		"-i", in.url(s))
	cmd.Env = []string{}            // no proxy
	text, _ := cmd.CombinedOutput() // always an error: there is nothing to make
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	read(string(text), &out)
	if !slices.ContainsFunc(out.Streams, func(x jellyfin.Stream) bool { return x.Type == "Video" }) {
		return out, errors.New("the file in this torrent can't be read as a video")
	}
	return out, nil
}

var (
	reInput    = regexp.MustCompile(`^Input #0, (\S+), from `)
	reLength   = regexp.MustCompile(`^  Duration: (\d+):(\d+):([\d.]+), .*?bitrate: (?:(\d+) kb/s)?`)
	reStream   = regexp.MustCompile(`^  Stream #0:(\d+)(?:\[0x[0-9a-f]+\])?(?:\((\w+)\))?: (Video|Audio|Subtitle): (\w+)(?: \(([^)]*)\))?(.*)$`)
	reTitle    = regexp.MustCompile(`^      title +: (.+)$`)
	rePicture  = regexp.MustCompile(`, (\d{2,5})x(\d{2,5})\b`)
	reFrames   = regexp.MustCompile(`, ([\d.]+) fps\b`)
	reRate     = regexp.MustCompile(`, (\d+) kb/s\b`)
	reHertz    = regexp.MustCompile(`, (\d+) Hz, ([^,(]+)`)
	reVision   = regexp.MustCompile(`DOVI configuration record:.* profile: (\d+),.*?(?:compatibility id: (\d+))?$`)
	channelsOf = map[string]int{"mono": 1, "stereo": 2, "2.1": 3, "quad": 4, "5.0": 5, "5.1": 6, "6.1": 7, "7.1": 8}
	languages  = map[string]string{"dut": "nld", "fre": "fra", "ger": "deu"}
)

// read takes in what ffmpeg tells about its input, the way Jellyfin would tell it.
func read(text string, out *jellyfin.Source) {
	last := -1 // the stream the lines are about
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		if m := reInput.FindStringSubmatch(line); m != nil {
			// The name says which of the kinds that look alike it is.
			switch kinds := strings.TrimSuffix(m[1], ","); {
			case strings.HasPrefix(kinds, "matroska"):
				if out.Container != "webm" {
					out.Container = "mkv"
				}
			case strings.HasPrefix(kinds, "mov"):
				out.Container = "mp4"
			case kinds == "mpegts":
				out.Container = "ts"
			default:
				out.Container, _, _ = strings.Cut(kinds, ",")
			}
			continue
		}
		if m := reLength.FindStringSubmatch(line); m != nil {
			h, _ := strconv.ParseFloat(m[1], 64)
			min, _ := strconv.ParseFloat(m[2], 64)
			s, _ := strconv.ParseFloat(m[3], 64)
			out.RunTimeTicks = int64((h*3600 + min*60 + s) * jellyfin.Ticks)
			rate, _ := strconv.ParseInt(m[4], 10, 64)
			out.Bitrate = rate * 1000
			continue
		}
		m := reStream.FindStringSubmatch(line)
		if m == nil {
			if last < 0 {
				continue
			}
			x := &out.Streams[last]
			if t := reTitle.FindStringSubmatch(line); t != nil && x.Title == "" {
				x.Title = t[1]
			}
			if v := reVision.FindStringSubmatch(line); v != nil && x.Type == "Video" {
				x.VideoRangeType = vision(v[1], v[2])
			}
			continue
		}
		last = -1
		if strings.Contains(m[6], "(attached pic)") {
			continue
		}
		x := jellyfin.Stream{Type: m[3], Codec: m[4], Language: m[2], Default: strings.Contains(m[6], "(default)"), Forced: strings.Contains(m[6], "(forced)"), HI: strings.Contains(m[6], "(hearing impaired)")}
		x.Index, _ = strconv.Atoi(m[1])
		if l := languages[x.Language]; l != "" {
			x.Language = l
		}
		if r := reRate.FindStringSubmatch(m[6]); r != nil {
			n, _ := strconv.ParseInt(r[1], 10, 64)
			x.BitRate = n * 1000
		}
		switch x.Type {
		case "Video":
			x.Profile = m[5]
			if strings.Contains(x.Profile, "/") { // of an MP4 that doesn't say: "avc1 / 0x31637661"
				x.Profile = ""
			}
			if p := rePicture.FindStringSubmatch(m[6]); p != nil {
				x.Width, _ = strconv.Atoi(p[1])
				x.Height, _ = strconv.Atoi(p[2])
			}
			if f := reFrames.FindStringSubmatch(m[6]); f != nil {
				x.FrameRate, _ = strconv.ParseFloat(f[1], 64)
			}
			x.BitDepth, x.VideoRangeType = 8, "SDR"
			if strings.Contains(m[6], "10le") {
				x.BitDepth = 10
			}
			switch {
			case strings.Contains(m[6], "smpte2084"):
				x.VideoRangeType = "HDR10"
			case strings.Contains(m[6], "arib-std-b67"):
				x.VideoRangeType = "HLG"
			}
		case "Audio":
			x.Profile = m[5]
			if h := reHertz.FindStringSubmatch(m[6]); h != nil {
				x.SampleRate, _ = strconv.Atoi(h[1])
				x.ChannelLayout = strings.TrimSpace(h[2])
				x.Channels = channelsOf[x.ChannelLayout]
			}
		case "Subtitle":
			x.Text = slices.Contains([]string{"subrip", "ass", "ssa", "mov_text", "webvtt", "text"}, x.Codec)
		}
		out.Streams = append(out.Streams, x)
		last = len(out.Streams) - 1
	}
}

// vision is what a screen without Dolby Vision sees of it.
func vision(profile, compatible string) string {
	switch {
	case profile == "7":
		return "DOVIWithEL"
	case compatible == "1", compatible == "6":
		return "DOVIWithHDR10"
	case compatible == "2":
		return "DOVIWithSDR"
	case compatible == "4":
		return "DOVIWithHLG"
	}
	return "DOVI"
}
