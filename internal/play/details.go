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
	Video     string `json:"video"`     // "HEVC Main 10, 3840 × 1608, HDR10, 24 fps"
	Audio     string `json:"audio"`     // "Dolby Digital Plus, 5.1"
	Bitrate   int64  `json:"bitrate"`   // bits a second, 0 when not known
}

// Reason is why Jellyfin doesn't send the file as it is.
type Reason struct {
	Code string `json:"code"` // Jellyfin's name for it, "TVRefused" or startsFaster
	Text string `json:"text"`
}

// tvRefused is seer's own reason: the TV failed on a better version.
func tvRefused(on string) Reason {
	return Reason{"TVRefused", named("%s did not play a better version", on)}
}

// startsFaster is seer's own reason too: the TV plays the file, but opens it
// slowly. Nothing is wrong with the kind of file then.
const (
	startsFaster = "StartsFaster"
	startsSooner = "%s starts sooner when it gets the video in pieces"
)

func inPieces(l []Reason, on string) []Reason {
	out := slices.DeleteFunc(slices.Clone(l), func(r Reason) bool { return r.Code == "ContainerNotSupported" })
	return append(out, Reason{startsFaster, named(startsSooner, on)})
}

// named puts the name of the device in a text, or "this screen" without one.
func named(text, on string) string {
	if on != "" {
		return strings.ReplaceAll(text, "%s", on)
	}
	text = strings.ReplaceAll(text, "%s", "this screen")
	return strings.ToUpper(text[:1]) + text[1:]
}

// In these, %s is the name of the device.
var reasonTexts = map[string]string{
	"ContainerNotSupported":        "%s doesn't play this kind of file",
	"VideoCodecNotSupported":       "%s can't show this kind of picture",
	"VideoCodecTagNotSupported":    "%s wants the picture labelled differently",
	"VideoProfileNotSupported":     "%s can't show this version of the picture's format",
	"VideoLevelNotSupported":       "The picture is too heavy for %s",
	"VideoResolutionNotSupported":  "The picture is larger than %s takes",
	"VideoBitDepthNotSupported":    "%s can't show this colour depth",
	"VideoRangeTypeNotSupported":   "%s can't show this kind of HDR",
	"VideoFramerateNotSupported":   "The picture has more frames a second than %s takes",
	"VideoBitrateNotSupported":     "The picture has a higher bit rate than %s takes",
	"RefFramesNotSupported":        "The picture is too heavy for %s",
	"AnamorphicVideoNotSupported":  "The picture is stored with stretched pixels",
	"InterlacedVideoNotSupported":  "The picture is interlaced",
	"ContainerBitrateExceedsLimit": "The file has a higher bit rate than the chosen quality",
	"AudioCodecNotSupported":       "%s can't play this kind of sound",
	"AudioProfileNotSupported":     "%s can't play this version of the sound's format",
	"AudioChannelsNotSupported":    "The sound has more channels than %s takes",
	"AudioSampleRateNotSupported":  "%s can't play the sample rate of the sound",
	"AudioBitDepthNotSupported":    "%s can't play the bit depth of the sound",
	"AudioBitrateNotSupported":     "The sound has a higher bit rate than %s takes",
	"AudioIsExternal":              "The sound is in a file of its own",
	"SecondaryAudioNotSupported":   "%s can only play the first sound track of a file",
	"SubtitleCodecNotSupported":    "This subtitle has to go into the picture",
	"DirectPlayError":              "Playing the file as it is failed",
	noIndex:                        "The file doesn't tell where its picture can be cut in pieces",
	startsFaster:                   startsSooner,
}

func reasons(list, on string) []Reason {
	out := []Reason{}
	for _, code := range strings.Split(list, ",") {
		if code = strings.TrimSpace(code); code != "" {
			text := code
			if known := reasonTexts[code]; known != "" {
				text = named(known, on)
			}
			out = append(out, Reason{code, text})
		}
	}
	return out
}

// codec is a codec Jellyfin converts to, in words.
func codec(kind, name string) string {
	if name == "h265" {
		name = "hevc" // Jellyfin takes both
	}
	return jellyfin.Stream{Type: kind, Codec: name}.CodecName()
}

func words(sep string, l ...string) string {
	return strings.Join(slices.DeleteFunc(l, func(s string) bool { return s == "" }), sep)
}

func size(w, h int) string {
	if w == 0 || h == 0 {
		return ""
	}
	return fmt.Sprintf("%d × %d", w, h)
}

// details compares the file with the address Jellyfin gave to convert it,
// which is empty when it sends the file. converts is what converts() made of it,
// on the name of the device.
func details(src jellyfin.Source, audio int, address, converts, on string) Details {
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
		d.File.Video = words(", ", v.Words(), fps)
	}
	if a.Type != "" {
		d.File.Audio = a.Words()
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
	d.Reasons = reasons(q.Get("TranscodeReasons"), on)
	for i := range d.Reasons {
		if d.Reasons[i].Code == "ContainerNotSupported" && d.File.Container != "" {
			d.Reasons[i].Text = named("%s doesn't play "+d.File.Container+" files", on)
		}
	}
	d.Sent.Container = "HLS, " + strings.ToUpper(first("SegmentContainer"))
	d.Sent.Bitrate = 0
	video, sound := v.BitRate, a.BitRate
	if converts == "picture" {
		w, h := scaled(v.Width, v.Height, number("MaxWidth"), number("MaxHeight"))
		video = int64(number("VideoBitrate"))
		d.Sent.Video = words(", ", codec("Video", first("VideoCodec")), size(w, h), "SDR", fps)
	}
	if a.Type != "" && !slices.Contains(strings.Split(q.Get("AudioCodec"), ","), a.Codec) {
		sound = int64(number("AudioBitrate"))
		n := a.Channels
		if most := number("TranscodingMaxAudioChannels"); most > 0 {
			n = min(n, most)
		}
		d.Sent.Audio = words(", ", codec("Audio", first("AudioCodec")), jellyfin.Stream{Channels: n}.ChannelName())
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
