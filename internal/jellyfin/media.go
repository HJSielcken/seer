package jellyfin

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Source is a file of an item, with what Jellyfin read in it.
type Source struct {
	ID           string   `json:"Id"`
	Path         string   `json:"Path"`
	Container    string   `json:"Container"` // "mkv", or "mov,mp4,m4a" when several fit
	RunTimeTicks int64    `json:"RunTimeTicks"`
	Bitrate      int64    `json:"Bitrate"`
	Size         int64    `json:"Size"`
	Streams      []Stream `json:"MediaStreams"`

	// Only PlaybackInfo's answer has these: how Jellyfin wants to send it.
	DirectPlay      bool   `json:"SupportsDirectPlay"`
	TranscodingURL  string `json:"TranscodingUrl"`
	DefaultAudio    *int   `json:"DefaultAudioStreamIndex"`
	DefaultSubtitle *int   `json:"DefaultSubtitleStreamIndex"`
}

// Seconds is how long the file plays.
func (s Source) Seconds() float64 { return float64(s.RunTimeTicks) / 1e7 }

// Stream is a track of a file: its Type is Video, Audio or Subtitle, or
// something that doesn't play.
type Stream struct {
	Index          int     `json:"Index"`
	Type           string  `json:"Type"`
	Codec          string  `json:"Codec"`
	Profile        string  `json:"Profile"`
	Language       string  `json:"Language"`
	Title          string  `json:"Title"`
	DisplayTitle   string  `json:"DisplayTitle"`
	Channels       int     `json:"Channels"`
	ChannelLayout  string  `json:"ChannelLayout"`
	SampleRate     int     `json:"SampleRate"`
	Width          int     `json:"Width"`
	Height         int     `json:"Height"`
	AspectRatio    string  `json:"AspectRatio"`
	BitDepth       int     `json:"BitDepth"`
	BitRate        int64   `json:"BitRate"`
	FrameRate      float64 `json:"RealFrameRate"`
	VideoRangeType string  `json:"VideoRangeType"`
	VideoDoViTitle string  `json:"VideoDoViTitle"`
	Default        bool    `json:"IsDefault"`
	Forced         bool    `json:"IsForced"`
	HI             bool    `json:"IsHearingImpaired"`
	External       bool    `json:"IsExternal"`
	Path           string  `json:"Path"` // of an external one
	Text           bool    `json:"IsTextSubtitleStream"`
}

var codecNames = map[string]string{
	"h264": "H.264", "hevc": "HEVC", "av1": "AV1", "vp8": "VP8", "vp9": "VP9", "vc1": "VC-1", "mpeg4": "MPEG-4", "mpeg2video": "MPEG-2",
	"ac3": "Dolby Digital", "eac3": "Dolby Digital Plus", "truehd": "Dolby TrueHD", "dts": "DTS", "dca": "DTS", "aac": "AAC", "flac": "FLAC",
	"opus": "Opus", "mp3": "MP3", "mp2": "MP2", "vorbis": "Vorbis", "alac": "ALAC",
	"subrip": "SRT", "srt": "SRT", "ass": "ASS", "ssa": "SSA", "webvtt": "WebVTT", "vtt": "WebVTT", "mov_text": "MP4 text",
	"pgssub": "PGS", "hdmv_pgs_subtitle": "PGS", "dvdsub": "VobSub", "dvd_subtitle": "VobSub", "dvbsub": "DVB", "dvb_subtitle": "DVB",
}

// CodecName is the codec as people know it, such as "Dolby Digital Plus with
// Atmos" for eac3.
func (s Stream) CodecName() string {
	codec := strings.ToLower(s.Codec)
	name, ok := codecNames[codec]
	switch {
	case strings.HasPrefix(codec, "pcm_"):
		name = "PCM"
	case !ok:
		name = strings.ToUpper(s.Codec)
	}
	if name == "DTS" && strings.HasPrefix(s.Profile, "DTS") {
		name = s.Profile // DTS-HD MA and the like
	}
	if s.Type == "Audio" && strings.Contains(s.Profile, "Atmos") {
		name += " with Atmos"
	}
	return name
}

var reDoViProfile = regexp.MustCompile(`Profile (\d+(?:\.\d+)?)`)

// Range is the dynamic range of a video, such as "HDR10" or "Dolby Vision 8.1
// with HDR10". It is empty when Jellyfin doesn't know.
func (s Stream) Range() string {
	t := s.VideoRangeType
	rest, dovi := strings.CutPrefix(t, "DOVI")
	if !dovi {
		if t == "Unknown" {
			return ""
		}
		return strings.Replace(t, "Plus", "+", 1)
	}
	out := "Dolby Vision"
	if m := reDoViProfile.FindStringSubmatch(s.VideoDoViTitle); m != nil {
		out += " " + m[1]
	}
	switch rest {
	case "WithHDR10", "WithHLG", "WithSDR":
		out += " with " + strings.TrimPrefix(rest, "With")
	case "WithHDR10Plus", "WithELHDR10Plus":
		out += " with HDR10+"
	}
	return out
}

// ChannelName is "5.1", "Stereo" and so on.
func (s Stream) ChannelName() string {
	layout, _, _ := strings.Cut(s.ChannelLayout, "(") // 5.1(side)
	switch {
	case layout == "mono" || layout == "" && s.Channels == 1:
		return "Mono"
	case layout == "stereo" || layout == "" && s.Channels == 2:
		return "Stereo"
	case layout != "":
		return layout
	case s.Channels == 6:
		return "5.1"
	case s.Channels == 8:
		return "7.1"
	case s.Channels > 0:
		return fmt.Sprintf("%d channels", s.Channels)
	}
	return ""
}

// Words says what a track is: "HEVC Main 10, 3840 × 1608, HDR10" or "Dolby
// Digital Plus, 5.1".
func (s Stream) Words() string {
	parts := []string{s.CodecName()}
	switch s.Type {
	case "Video":
		if s.Profile != "" {
			parts[0] += " " + s.Profile
		}
		if s.Width > 0 && s.Height > 0 {
			parts = append(parts, fmt.Sprintf("%d × %d", s.Width, s.Height))
		}
		parts = append(parts, s.Range())
	case "Audio":
		parts = append(parts, s.ChannelName())
	}
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ", ")
}

func (c *Client) sources(ctx context.Context, q url.Values) ([]Source, error) {
	q.Set("Fields", "Path,MediaSources")
	q.Set("Recursive", "true")
	var resp struct {
		Items []struct {
			MediaSources []Source `json:"MediaSources"`
		} `json:"Items"`
	}
	if err := c.req(ctx, "GET", "/Items", q, &resp); err != nil {
		return nil, err
	}
	var out []Source
	for _, it := range resp.Items {
		out = append(out, it.MediaSources...)
	}
	return out, nil
}

// MovieSources are the files of a movie, every version of it.
func (c *Client) MovieSources(ctx context.Context, id string) ([]Source, error) {
	return c.sources(ctx, url.Values{"Ids": {id}})
}

// SeasonSources are the files of a season's episodes.
func (c *Client) SeasonSources(ctx context.Context, seriesID string, season int) ([]Source, error) {
	return c.sources(ctx, url.Values{"ParentId": {seriesID}, "IncludeItemTypes": {"Episode"}, "IsMissing": {"false"},
		"ParentIndexNumber": {fmt.Sprint(season)}})
}
