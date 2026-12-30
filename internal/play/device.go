package play

import (
	"slices"
	"strings"
)

// Device is what a browser, app or TV says it can play. What it can't, Jellyfin
// converts.
type Device struct {
	Name       string   `json:"name"`       // as its owner knows it: "Pixel 9", "Firefox on Linux"
	Containers []string `json:"containers"` // of files it plays as they are: mp4, webm, mkv
	Video      []string `json:"video"`      // h264, hevc, av1, vp9, vp8
	Audio      []string `json:"audio"`      // aac, mp3, opus, flac, ac3, eac3, dts, truehd
	HDR        bool     `json:"hdr"`
	// DolbyVision is for files with only that. Those with HDR10 below it play
	// on every HDR screen.
	DolbyVision bool `json:"dolbyVision"`
	MaxHeight   int  `json:"maxHeight"` // of the picture, 0 is no limit
	Channels    int  `json:"channels"`  // of the sound, 0 is stereo
	// OpenLink is for the app on an LG TV: the TV's own player gets the video by
	// itself, without the cookie of the page. The address is the key then, as it
	// is for a TV seer casts to.
	OpenLink bool `json:"openLink"`
	// Kind is Desktop for the app for Linux, which has OpenLink too: mpv has no
	// cookies either.
	Kind string `json:"kind"`
	// Mpv is for when mpv plays it: it takes every file, with any of its tracks, and
	// draws subtitles that are pictures by itself.
	Mpv bool `json:"mpv"`
	// Redraw is for a stream of which the device could not show the picture after all, so
	// that has to be converted.
	Redraw bool `json:"redraw"`
	// pieces is for a TV that takes long to open a file: it gets the same picture
	// and sound in pieces, see opensSlowly.
	pieces bool
}

// name is that of the device on one line, not too long to read.
func (d Device) name() string {
	r := []rune(strings.Join(strings.Fields(d.Name), " "))
	return string(r[:min(len(r), 60)])
}

// Everything a device may say. The rest is left out.
var (
	containers  = []string{"mp4", "webm", "mkv", "ts", "avi"}
	videoCodecs = []string{"h264", "hevc", "av1", "vp9", "vp8"}
	audioCodecs = []string{"aac", "mp3", "opus", "vorbis", "flac", "ac3", "eac3", "dts", "truehd"}
	// What fits in the pieces that Jellyfin makes. The first is what it
	// converts to.
	piecesVideo = []string{"h264", "hevc", "av1", "vp9"}
	piecesAudio = []string{"aac", "ac3", "eac3", "opus", "flac", "mp3"}
)

func both(all, some []string) []string {
	return slices.DeleteFunc(slices.Clone(all), func(x string) bool { return !slices.Contains(some, x) })
}

// clean leaves what seer knows, and what every device can play when it doesn't
// say.
func (d Device) clean() Device {
	d.Containers, d.Video, d.Audio = both(containers, d.Containers), both(videoCodecs, d.Video), both(audioCodecs, d.Audio)
	if len(d.Containers) == 0 {
		d.Containers = []string{"mp4"}
	}
	if len(d.Video) == 0 {
		d.Video = []string{"h264"}
	}
	if len(d.Audio) == 0 {
		d.Audio = []string{"aac"}
	}
	d.Channels = min(max(d.Channels, 2), 8)
	if d.Kind != Desktop {
		d.Kind = ""
	}
	return d
}

// Quality is how much data a video may take.
type Quality struct {
	Name   string `json:"name"`
	height int
	bits   int
}

var qualities = []Quality{{"original", 0, 400_000_000}, {"1080p", 1080, 8_000_000}, {"720p", 720, 4_000_000}, {"480p", 480, 1_500_000}}

func quality(name string) Quality {
	if i := slices.IndexFunc(qualities, func(q Quality) bool { return q.Name == name }); i >= 0 {
		return qualities[i]
	}
	return qualities[0]
}

type condition struct {
	Condition, Property, Value string
	IsRequired                 bool
}

// profile describes the device to Jellyfin.
func (d Device) profile(q Quality) map[string]any {
	height := d.MaxHeight
	if q.height > 0 && (height == 0 || q.height < height) {
		height = q.height
	}
	names := map[string]string{"mp4": "mp4,m4v,mov", "webm": "webm", "mkv": "mkv", "ts": "ts,mpegts", "avi": "avi"}
	if d.pieces {
		// Only the kind of file is wrong then, so Jellyfin converts nothing.
		for c := range names {
			names[c] = "none"
		}
	}
	direct := []map[string]any{}
	for _, c := range d.Containers {
		video, audio := d.Video, d.Audio
		if c == "webm" {
			video, audio = both([]string{"vp8", "vp9", "av1"}, video), both([]string{"opus", "vorbis"}, audio)
		}
		if len(video) > 0 && len(audio) > 0 {
			direct = append(direct, map[string]any{"Type": "Video", "Container": names[c], "VideoCodec": strings.Join(video, ","), "AudioCodec": strings.Join(audio, ",")})
		}
	}
	pieces := func(all, some []string) string {
		if l := both(all, some); len(l) > 0 {
			return strings.Join(l, ",")
		}
		return all[0]
	}
	if d.Mpv {
		direct = []map[string]any{{"Type": "Video"}} // any
	}
	every := []condition{}
	if height > 0 {
		// Wide movies have fewer lines, so the width tells.
		every = append(every, condition{"LessThanEqual", "Width", map[int]string{480: "854", 720: "1280", 1080: "1920", 1440: "2560"}[height], false})
		if every[0].Value == "" {
			every[0].Value = "3840"
		}
	}
	codec := func(name string, more ...condition) map[string]any {
		return map[string]any{"Type": "Video", "Codec": name, "Conditions": append(slices.Clone(every), more...)}
	}
	ranges := "SDR"
	if d.HDR {
		ranges = "SDR|HDR10|HDR10Plus|HLG|DOVIWithHDR10|DOVIWithHLG|DOVIWithSDR|DOVIWithHDR10Plus|DOVIWithEL|DOVIWithELHDR10Plus"
	}
	if d.DolbyVision {
		ranges += "|DOVI"
	}
	colours := condition{"EqualsAny", "VideoRangeType", ranges, false}
	codecs := []map[string]any{}
	if d.OpenLink && d.DolbyVision && slices.Contains(d.Containers, "mkv") {
		// LG's player shows Dolby Vision from an MP4 but may not from an MKV, and a
		// file with only that has the wrong colours then. Jellyfin repacks it.
		codecs = append(codecs, map[string]any{"Type": "Video", "Codec": "hevc", "Container": "mkv",
			"Conditions": []condition{{"NotEquals", "VideoRangeType", "DOVI", false}}})
	}
	codecs = append(codecs,
		codec("h264", condition{"EqualsAny", "VideoProfile", "high|main|baseline|constrained baseline", false},
			condition{"EqualsAny", "VideoRangeType", "SDR", false}, condition{"LessThanEqual", "VideoLevel", "52", false}),
		codec("hevc", condition{"EqualsAny", "VideoProfile", "main|main 10", false}, colours),
		codec("av1", colours), codec("vp9", colours), codec("vp8"),
		// Browsers and TVs only play the first sound track of a file.
		map[string]any{"Type": "VideoAudio", "Conditions": []condition{{"Equals", "IsSecondaryAudio", "false", false}}})
	// Text comes from seer as a file of its own. Pictures go into the video.
	subtitles := []map[string]any{{"Format": "vtt", "Method": "External"}, {"Format": "pgssub", "Method": "Encode"},
		{"Format": "dvdsub", "Method": "Encode"}, {"Format": "dvbsub", "Method": "Encode"}, {"Format": "xsub", "Method": "Encode"}}
	if d.Mpv {
		// Only the size counts, and Dolby Vision that this mpv may not show.
		codecs = []map[string]any{{"Type": "Video", "Conditions": append(slices.Clone(every), colours)}}
		for _, f := range []string{"pgssub", "dvdsub", "dvbsub", "xsub"} {
			subtitles = append(subtitles, map[string]any{"Format": f, "Method": "Embed"})
		}
	}
	in, video, audio := "mp4", pieces(piecesVideo, d.Video), pieces(piecesAudio, d.Audio)
	if d.Mpv {
		// Its ffmpeg finds nothing any more after a jump in pieces of MP4.
		in, video, audio = "ts", "h264,hevc", "aac,ac3,eac3,mp3"
	}
	return map[string]any{
		"Name": "seer", "MaxStreamingBitrate": q.bits, "MaxStaticBitrate": q.bits,
		"DirectPlayProfiles": direct,
		"TranscodingProfiles": []map[string]any{{"Type": "Video", "Container": in, "Protocol": "hls", "Context": "Streaming",
			"VideoCodec": video, "AudioCodec": audio,
			"MaxAudioChannels": string(rune('0' + d.Channels)), "MinSegments": 1, "BreakOnNonKeyFrames": true}},
		"CodecProfiles":    codecs,
		"SubtitleProfiles": subtitles,
	}
}

// The ways to send something to a TV, each for when the one before failed.
const (
	sendBest   = iota // everything its model should play
	sendFile          // the same as a whole file, for a TV that got it in pieces
	sendStereo        // the same picture, without Dolby sound
	sendSafe          // what every Chromecast plays
	sendWays
)

// opensSlowly tells whether a TV may take long to open a file. LG's take over 20
// seconds for a film in 4K, with Google's player as well, and 2 for pieces. A TV
// that seer has by its address often doesn't tell its model, so only Google's own
// devices, which are quick, get the file.
func opensSlowly(model string) bool {
	m := strings.ToLower(model)
	return !slices.ContainsFunc([]string{"chromecast", "google", "nest"}, func(w string) bool { return strings.Contains(m, w) })
}

// nextWay is what to try after a way failed on s.
func nextWay(way int, s *session) int {
	if s.only {
		return sendWays
	}
	if way == sendBest && !slices.ContainsFunc(s.Details.Reasons, func(r Reason) bool { return r.Code == startsFaster }) {
		return sendStereo // it had the file, or can't have it
	}
	return way + 1
}

// tvDevice is what a TV plays, going by its model and Google's list
// (developers.google.com/cast/docs/media). That list leaves out TVs with Google
// Cast in them, such as LG's. They use the TV's own decoder, so they get the
// original, and the next way when that fails. None of them takes an MKV: Jellyfin
// puts the same picture and sound in another package then.
func tvDevice(model string, way int) Device {
	hd := Device{Containers: []string{"mp4"}, Video: []string{"h264"}, Audio: []string{"aac", "mp3"}, MaxHeight: 1080}
	uhd := Device{Containers: []string{"mp4"}, Video: []string{"h264", "hevc", "vp9"}, Audio: []string{"aac", "mp3", "ac3", "eac3"}, HDR: true, Channels: 6}
	m := strings.ToLower(strings.TrimSpace(model))
	has := func(words ...string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(m, w) })
	}
	switch {
	case way >= sendSafe, m == "chromecast", has("nest hub", "home hub"):
		return hd // three generations of Chromecast have the same name
	case m == "chromecast hd":
		uhd.MaxHeight = 1080
	case m == "chromecast ultra", has("webos", "oled", "qned", "lg "):
		uhd.DolbyVision = true
	case has("streamer"):
		uhd.DolbyVision = true
		uhd.Video = append(uhd.Video, "av1")
	}
	uhd.pieces = way != sendFile && opensSlowly(model)
	if way == sendStereo {
		uhd.Audio, uhd.Channels = hd.Audio, 2
	}
	return uhd
}
