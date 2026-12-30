package play

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/convert"
	"github.com/HJSielcken/seer/internal/jellyfin"
)

// A torrent that a screen can't play as it is gets converted by seer itself
// (internal/convert), as Jellyfin doesn't know it. Only what the screen can't play changes:
// the kind of file, the sound, or the picture.

// plan is how a screen gets a torrent.
type plan struct {
	converts string           // as Playback.Converts, "" for the file as it is
	sound    *jellyfin.Stream // nil without
	want     convert.Want
	reasons  []string // Jellyfin's names for them, see reasonTexts
	quality  Quality
	colours  string // of a picture that stays as it is: "PQ", "HLG" or "" without HDR
}

// noIndex is seer's own reason to convert a picture that a screen can show: it can be cut
// in pieces only where the file tells that there is a whole picture.
const noIndex = "NoIndex"

const (
	bestBits   = 12_000_000 // of a picture that seer converts
	bestHeight = 1080       // more is too much work, and can't be HDR any more
)

// planFor chooses how a device gets a file, and changes as little as it can. unfit tells why
// it can't have it in any way. whole gives the times at which the picture can be cut, and is
// nil when it is only a guess. can is false when seer has nothing to convert with.
func planFor(d Device, app bool, src jellyfin.Source, audio *int, quality Quality, can bool, whole func() []float64) (p plan, unfit string) {
	p.quality = quality
	sound, no := fits(d, app, src)
	p.sound = sound
	var v jellyfin.Stream
	var sounds []jellyfin.Stream
	for _, x := range src.Streams {
		switch {
		case x.Type == "Video" && v.Type == "":
			v = x
		case x.Type == "Audio":
			sounds = append(sounds, x)
		}
	}
	another := false // than the one it would play by itself
	if audio != nil {
		if i := slices.IndexFunc(sounds, func(x jellyfin.Stream) bool { return x.Index == *audio }); i >= 0 {
			another = sound == nil || sound.Index != *audio
			p.sound = &sounds[i]
		}
	}
	if d.Mpv {
		return p, no // it takes every file, with any of its sounds
	}
	if app && no == "" && another && slices.Contains(d.Audio, p.sound.Codec) {
		another = false // it can choose that in the file itself
	}
	less := quality.height > 0 && (quality.height < lines(v.Width, v.Height) || src.Bitrate > int64(quality.bits))
	if no == "" && !less && !another && !d.pieces && !d.Redraw {
		return p, ""
	}
	if !can || v.Type == "" || src.RunTimeTicks == 0 && whole != nil {
		if no == "" && !less && !another {
			return p, "" // only slower to start
		}
		return p, cmp.Or(no, noConvert)
	}
	if p.sound == nil && len(sounds) > 0 {
		p.sound = &sounds[0]
	}

	because := func(code string) { p.reasons = append(p.reasons, code) }
	if !slices.Contains(d.Containers, src.Container) {
		because("ContainerNotSupported")
	}
	w := convert.Want{Duration: src.Seconds(), Video: v.Index, Audio: -1, Channels: 2, TenBit: v.BitDepth > 8}
	p.converts = "container"
	hdr := v.VideoRangeType != "" && v.VideoRangeType != "SDR" && v.VideoRangeType != "DOVIWithSDR"
	redraw := func(code string) { p.converts = "picture"; because(code) }
	switch {
	case d.Redraw:
		redraw("DirectPlayError")
	case !slices.Contains(both(piecesVideo, d.Video), v.Codec):
		redraw("VideoCodecNotSupported")
	case v.Codec == "h264" && v.BitDepth > 8:
		redraw("VideoBitDepthNotSupported")
	case hdr && !d.HDR:
		redraw("VideoRangeTypeNotSupported")
	case d.MaxHeight > 0 && lines(v.Width, v.Height) > d.MaxHeight:
		redraw("VideoResolutionNotSupported")
	case less:
		redraw("ContainerBitrateExceedsLimit")
	case whole != nil:
		cuts, ok := convert.Cuts(whole(), w.Duration)
		if !ok {
			if no == "" && !another {
				return plan{sound: sound, quality: quality}, "" // only slower to start
			}
			redraw(noIndex)
		}
		w.Cuts = cuts
	}
	if v.VideoRangeType == "DOVI" && (p.converts == "picture" || !d.DolbyVision) {
		// Its colours are right only with Dolby Vision.
		return plan{quality: quality}, noHDR
	}
	if p.converts != "picture" {
		w.CopyPicture = true
		if hdr {
			p.colours = "PQ"
			if strings.HasSuffix(v.VideoRangeType, "HLG") {
				p.colours = "HLG"
			}
		}
		if v.Codec == "hevc" {
			w.Tag = "hvc1"
			if v.VideoRangeType == "DOVI" {
				w.Tag = "dvh1"
			} else if strings.HasPrefix(v.VideoRangeType, "DOVI") && !d.DolbyVision {
				w.PlainHDR = true
			}
		}
	} else {
		height := bestHeight
		if d.MaxHeight > 0 {
			height = min(height, d.MaxHeight)
		}
		w.Bits = bestBits
		if quality.height > 0 {
			height, w.Bits = min(height, quality.height), quality.bits
		}
		w.Width, w.Height = convert.Fit(v.Width, v.Height, height*16/9, height)
		if hdr {
			w.Colours = "HDR10"
			if strings.HasSuffix(v.VideoRangeType, "HLG") {
				w.Colours = "HLG"
			}
		}
	}
	if p.sound != nil {
		w.Audio = p.sound.Index
		// The first of these is in every device, but its own MP3 may not be in pieces.
		if codec := p.sound.Codec; codec != "mp3" && slices.Contains(both(piecesAudio, d.Audio), codec) {
			w.CopySound = true
		} else {
			w.Channels = min(max(p.sound.Channels, 1), max(d.Channels, 2))
			if p.converts == "container" {
				p.converts = "sound"
			}
			because("AudioCodecNotSupported")
		}
		if another && no == "" {
			because("SecondaryAudioNotSupported")
		}
	}
	if len(p.reasons) == 0 {
		because(startsFaster)
	}
	p.want = w
	return p, ""
}

// address says the same as the one of Jellyfin does for a file of the library (see
// details).
func (p plan) address() string {
	q := url.Values{"TranscodeReasons": {strings.Join(p.reasons, ",")}, "SegmentContainer": {"mp4"}}
	if !p.want.CopyPicture {
		q.Set("VideoCodec", "h264")
		q.Set("MaxWidth", strconv.Itoa(p.want.Width))
		q.Set("MaxHeight", strconv.Itoa(p.want.Height))
		q.Set("VideoBitrate", strconv.Itoa(p.want.Bits))
	}
	if p.sound != nil {
		q.Set("AudioCodec", p.sound.Codec)
		if !p.want.CopySound {
			q.Set("AudioCodec", "aac")
			q.Set("AudioBitrate", strconv.Itoa(p.want.Channels*96_000))
			q.Set("TranscodingMaxAudioChannels", strconv.Itoa(p.want.Channels))
		}
	}
	return "/?" + q.Encode()
}

// canConvert tells whether seer has what it takes.
func (p *Player) canConvert() bool { return p.Convert != nil && p.Convert.Ready() }

// The names of the parts are those of a video from Jellyfin, so that a screen can't tell.
const (
	masterPart = "master.m3u8"
	listPart   = "v0.m3u8"
	initPart   = "v0-init.mp4"
)

func piecePart(n int) string {
	if n < 0 {
		return initPart
	}
	return fmt.Sprintf("v0-%d.mp4", n)
}

// serveConverted sends a part of a torrent that seer converts.
func (p *Player) serveConverted(w http.ResponseWriter, r *http.Request, s *session, part string) {
	var b []byte
	var err error
	kind := "application/vnd.apple.mpegurl"
	switch n, ok := pieceNumber(part); {
	case part == masterPart:
		// What the codecs are called is known once the first of it is there.
		if _, err = s.video.Init(r.Context(), s.where()); err == nil {
			b = []byte(s.master())
		}
	case part == listPart:
		b = []byte(s.video.List(piecePart))
		planned := map[string]float64{}
		for i, at := range s.video.Pieces() {
			planned[piecePart(i)] = at
		}
		s.mu.Lock()
		s.planned = planned
		s.mu.Unlock()
	case part == initPart:
		kind = "video/mp4"
		b, err = s.video.Init(r.Context(), s.where())
	case ok && strings.HasPrefix(part, "v0-"):
		kind = "video/mp4"
		b, err = s.video.Piece(r.Context(), n)
	default:
		err = convert.ErrNoPiece
	}
	switch {
	case r.Context().Err() != nil:
		return // the screen didn't wait for it
	case errors.Is(err, convert.ErrNoPiece):
		http.NotFound(w, r)
		return
	case err != nil:
		p.Log.Warn("can't send a stream", "title", s.Title, "part", part, "err", err)
		http.Error(w, "seer can't make this part of the video", http.StatusBadGateway)
		return
	}
	if s.TV != "" && kind == "video/mp4" {
		s.keepStart(part, b[:min(len(b), timesHead)])
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Accel-Buffering", "no") // nginx would first save it
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
}

// master is the playlist of what there is to choose: one video.
func (s *session) master() string {
	d := s.Details.Sent
	line := fmt.Sprintf("#EXT-X-STREAM-INF:BANDWIDTH=%d", max(cmp.Or(d.Bitrate, s.Details.File.Bitrate), 1_000_000))
	if c := s.video.Codecs(); c != "" {
		line += fmt.Sprintf(",CODECS=%q", c)
	}
	if w, h := s.sent[0], s.sent[1]; w > 0 && h > 0 {
		line += fmt.Sprintf(",RESOLUTION=%dx%d", w, h)
	}
	if s.colours != "" {
		line += ",VIDEO-RANGE=" + s.colours
	}
	return "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-INDEPENDENT-SEGMENTS\n" + line + "\n" + listPart + "\n"
}
