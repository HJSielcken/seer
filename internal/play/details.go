package play

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/HJSielcken/seer/internal/jellyfin"
)

// Details tell what is in the file, what is sent, and why that differs.
type Details struct {
	File    Format   `json:"file"`
	Sent    Format   `json:"sent"`
	Reasons []Reason `json:"reasons"` // Jellyfin's, empty for the file as it is
}

// Format is what a video is made of, in words.
type Format struct {
	Container string `json:"container"` // "MKV"
	Video     string `json:"video"`     // "HEVC Main 10, 3840x1608, HDR10, 24 fps"
	Audio     string `json:"audio"`     // "Dolby Digital+ 5.1"
	Bitrate   int64  `json:"bitrate"`   // bits a second, 0 when not known
}

// Reason is why Jellyfin doesn't send the file as it is.
type Reason struct {
	Code string `json:"code"` // Jellyfin's name for it, or "TVRefused"
	Text string `json:"text"`
}

// tvRefused is seer's own reason: the TV failed on a better version.
var tvRefused = Reason{"TVRefused", "The TV did not play a better version"}

var reasonTexts = map[string]string{
	"ContainerNotSupported":        "This screen can't open this kind of file",
	"VideoCodecNotSupported":       "This screen can't show this kind of picture",
	"VideoCodecTagNotSupported":    "This screen wants the picture labelled differently",
	"VideoProfileNotSupported":     "This screen can't show this version of the picture's format",
	"VideoLevelNotSupported":       "The picture is too heavy for this screen",
	"VideoResolutionNotSupported":  "The picture is larger than this screen takes",
	"VideoBitDepthNotSupported":    "This screen can't show this colour depth",
	"VideoRangeTypeNotSupported":   "This screen can't show this kind of HDR",
	"VideoFramerateNotSupported":   "The picture has more frames a second than this screen takes",
	"VideoBitrateNotSupported":     "The picture has a higher bit rate than this screen takes",
	"RefFramesNotSupported":        "The picture is too heavy for this screen",
	"AnamorphicVideoNotSupported":  "The picture is stored with stretched pixels",
	"InterlacedVideoNotSupported":  "The picture is interlaced",
	"ContainerBitrateExceedsLimit": "The file has a higher bit rate than the chosen quality",
	"AudioCodecNotSupported":       "This screen can't play this kind of sound",
	"AudioProfileNotSupported":     "This screen can't play this version of the sound's format",
	"AudioChannelsNotSupported":    "The sound has more channels than this screen takes",
	"AudioSampleRateNotSupported":  "This screen can't play the sample rate of the sound",
	"AudioBitDepthNotSupported":    "This screen can't play the bit depth of the sound",
	"AudioBitrateNotSupported":     "The sound has a higher bit rate than this screen takes",
	"AudioIsExternal":              "The sound is in a file of its own",
	"SecondaryAudioNotSupported":   "This screen can only play the first sound track of a file",
	"SubtitleCodecNotSupported":    "This subtitle has to go into the picture",
	"DirectPlayError":              "Playing the file as it is failed",
}

func reasons(list string) []Reason {
	out := []Reason{}
	for _, code := range strings.Split(list, ",") {
		if code = strings.TrimSpace(code); code != "" {
			text := reasonTexts[code]
			if text == "" {
				text = code
			}
			out = append(out, Reason{code, text})
		}
	}
	return out
}

var codecNames = map[string]string{
	"hevc": "HEVC", "h265": "HEVC", "h264": "H.264", "av1": "AV1", "vp9": "VP9", "vp8": "VP8", "mpeg2video": "MPEG-2", "mpeg4": "MPEG-4", "vc1": "VC-1",
	"aac": "AAC", "mp3": "MP3", "opus": "Opus", "vorbis": "Vorbis", "flac": "FLAC", "ac3": "Dolby Digital", "eac3": "Dolby Digital+", "truehd": "Dolby TrueHD", "dts": "DTS",
}

func codecName(c string) string {
	if n := codecNames[strings.ToLower(c)]; n != "" {
		return n
	}
	return strings.ToUpper(c)
}

var rangeNames = map[string]string{"HDR10": "HDR10", "HDR10Plus": "HDR10+", "HLG": "HLG"}

func rangeName(r string) string {
	switch {
	case r == "", r == "SDR", r == "Unknown":
		return "SDR"
	case strings.HasPrefix(r, "DOVI"):
		return "Dolby Vision"
	case rangeNames[r] != "":
		return rangeNames[r]
	}
	return r
}

func channels(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "mono"
	case 2:
		return "stereo"
	case 6:
		return "5.1"
	case 8:
		return "7.1"
	}
	return fmt.Sprintf("%d channels", n)
}

func words(sep string, l ...string) string {
	return strings.Join(slices.DeleteFunc(l, func(s string) bool { return s == "" }), sep)
}

func size(w, h int) string {
	if w == 0 || h == 0 {
		return ""
	}
	return fmt.Sprintf("%dx%d", w, h)
}

// details compares the file with the address Jellyfin gave to convert it,
// which is empty when it sends the file. converts is what converts() made of it.
func details(src jellyfin.Source, audio int, address, converts string) Details {
	var v, a jellyfin.Stream
	for _, x := range src.Streams {
		switch {
		case x.Type == "Video" && v.Type == "":
			v = x
		case x.Type == "Audio" && x.Index == audio:
			a = x
		}
	}
	name, _, _ := strings.Cut(src.Container, ",")
	switch { // some have more than one name
	case strings.Contains(src.Container, "mp4"):
		name = "mp4"
	case strings.Contains(src.Container, "matroska"):
		name = "mkv"
	}
	d := Details{Reasons: []Reason{}}
	d.File = Format{Container: strings.ToUpper(name), Bitrate: src.Bitrate}
	fps := ""
	if v.FrameRate > 0 {
		fps = strconv.FormatFloat(float64(int(v.FrameRate*1000+.5))/1000, 'f', -1, 64) + " fps"
	}
	if v.Type != "" {
		profile := v.Profile
		if v.Codec == "h264" {
			profile = "" // everything there is, screens play
		}
		d.File.Video = words(", ", words(" ", codecName(v.Codec), profile), size(v.Width, v.Height), rangeName(v.VideoRangeType), fps)
	}
	if a.Type != "" {
		atmos := ""
		if strings.Contains(a.Profile, "Atmos") {
			atmos = "with Atmos"
		}
		d.File.Audio = words(" ", codecName(a.Codec), channels(a.Channels), atmos)
	}
	d.Sent = d.File
	if converts == "" {
		return d
	}
	u, err := url.Parse(address)
	if err != nil {
		return d
	}
	q := u.Query()
	number := func(k string) int { n, _ := strconv.Atoi(q.Get(k)); return n }
	first := func(k string) string { s, _, _ := strings.Cut(q.Get(k), ","); return s }
	d.Reasons = reasons(q.Get("TranscodeReasons"))
	d.Sent.Container = "HLS, " + strings.ToUpper(first("SegmentContainer"))
	d.Sent.Bitrate = 0
	video, sound := v.BitRate, a.BitRate
	if converts == "picture" {
		w, h := scaled(v.Width, v.Height, number("MaxWidth"), number("MaxHeight"))
		video = int64(number("VideoBitrate"))
		d.Sent.Video = words(", ", codecName(first("VideoCodec")), size(w, h), "SDR", fps)
	}
	if a.Type != "" && !slices.Contains(strings.Split(q.Get("AudioCodec"), ","), a.Codec) {
		sound = int64(number("AudioBitrate"))
		n := a.Channels
		if most := number("TranscodingMaxAudioChannels"); most > 0 {
			n = min(n, most)
		}
		d.Sent.Audio = words(" ", codecName(first("AudioCodec")), channels(n))
	} else {
		// Jellyfin also names the sound when only the kind of file is wrong.
		d.Reasons = slices.DeleteFunc(d.Reasons, func(r Reason) bool { return strings.HasPrefix(r.Code, "Audio") })
	}
	if video > 0 {
		d.Sent.Bitrate = video + sound
	}
	return d
}

// scaled is a picture made to fit, in even numbers as every codec wants.
func scaled(w, h, maxW, maxH int) (int, int) {
	by := 1.0
	if maxW > 0 && w > maxW {
		by = float64(maxW) / float64(w)
	}
	if maxH > 0 && h > maxH {
		by = min(by, float64(maxH)/float64(h))
	}
	even := func(n int) int { return int(float64(n)*by/2+.5) * 2 }
	return even(w), even(h)
}
