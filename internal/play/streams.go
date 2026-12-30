package play

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/HJSielcken/seer/internal/cast"
	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/stream"
	"github.com/HJSielcken/seer/internal/subs"
)

// This file plays torrents while they come in (internal/stream). Jellyfin has no part
// in that: a screen gets the file as it is, or what seer makes of it (converting.go).

// UnfitError is why a screen can't play a torrent.
type UnfitError struct{ Why string }

func (e UnfitError) Error() string { return e.Why }

// startStream makes a playback of a torrent. It has the same remote, can move to
// another device and so on, but where somebody is in it is kept by seer (streamed.go), not in
// Jellyfin.
func (p *Player) startStream(ctx context.Context, u store.User, r Request, tv, base string) (*session, error) {
	st, err := p.Streams.Get(r.Stream)
	if err != nil {
		return nil, err
	}
	if err := st.Started(ctx); err != nil {
		return nil, err
	}
	t, src := st.Source.Title, st.Media()
	s := &session{UserID: u.ID, UserName: u.Name, Item: "stream:" + st.ID, TV: tv, Screen: r.Device, App: r.App, from: r.From, moved: r.Move, seen: time.Now(), stream: st}
	s.ID, s.Stream, s.MediaID, s.Season, s.Episode, s.Title, s.Line, s.Poster, s.Backdrop = newID(), st.ID, t.MediaID, t.Season, t.Episode, t.Name, t.Line, t.Poster, t.Backdrop
	s.TitleType, s.TMDBID = t.Type, t.TMDBID
	s.On = cmp.Or(tv, r.Device.name())
	s.Source, s.Duration, s.Subtitle, s.Subtitles, s.Audio, s.AudioTracks = src.Path, src.Seconds(), -1, []Track{}, -1, tracks(src, "Audio")
	audio := r.Audio
	if audio == nil && r.AudioLang != nil && *r.AudioLang != "" {
		if t, ok := byLang(s.AudioTracks, *r.AudioLang); ok {
			audio = &t.Index
		}
	}
	how, why := planFor(r.Device, r.App, src, audio, quality(r.Quality), p.canConvert(), st.Whole)
	if why != "" && audio != nil && r.Audio == nil { // rather another language than nothing
		how, why = planFor(r.Device, r.App, src, nil, quality(r.Quality), p.canConvert(), st.Whole)
	}
	if why != "" {
		return nil, UnfitError{named(why, s.On)}
	}
	if how.sound != nil {
		s.Audio = how.sound.Index
	}
	if !r.Device.Mpv && !p.canConvert() {
		// It is only this one, as nothing can take out another.
		s.AudioTracks = slices.DeleteFunc(s.AudioTracks, func(x Track) bool { return x.Index != s.Audio })
	}
	for _, v := range src.Streams {
		if v.Type == "Video" {
			s.Width, s.Height, s.HDR = v.Width, v.Height, v.VideoRangeType != "" && v.VideoRangeType != "SDR"
			break
		}
	}
	s.Resolution = resolution(s.Width, s.Height)
	s.Quality, s.Qualities = qualities[0].Name, []string{qualities[0].Name}
	if !r.Device.Mpv && p.canConvert() {
		s.Quality = how.quality.Name
		for _, q := range qualities[1:] {
			if q.height <= lines(s.Width, s.Height) {
				s.Qualities = append(s.Qualities, q.Name)
			}
		}
	}
	s.only = !p.canConvert()
	s.Direct, s.Type, s.Converts = true, contentType(src.Container), how.converts
	s.Details = details(src, s.Audio, how.address(), how.converts, s.On)
	if how.converts != "" {
		w := how.want
		w.Name, w.Starts = t.Name, st.Goes
		if w.Input, err = st.Input(); err != nil {
			return nil, err
		}
		if s.video, err = p.Convert.Open(w); err != nil {
			return nil, err
		}
		s.Direct, s.Type, s.sent, s.colours = false, cast.HLS, [2]int{w.Width, w.Height}, how.colours
		if w.CopyPicture {
			s.sent = [2]int{s.Width, s.Height}
		}
	}
	if r.Position != nil {
		s.Position = max(*r.Position, 0)
	} else if x, ok := p.streamedOf(ctx, u.ID, t); ok && x.Title.Season == t.Season && x.Title.Episode == t.Episode {
		s.Position = x.Position // also with another torrent
	}
	if s.Duration > 0 && s.Position > s.Duration-5 {
		s.Position = 0
	}
	s.Style = p.Style(ctx, u.ID)
	s.steerable(r.Here)
	p.mu.Lock()
	s.Bars = p.bars[s.Item]
	p.mu.Unlock()
	s.address(base)
	inside := []Track{}
	if !r.plain {
		inside = streamTracks(src)
	}
	s.Subtitles = merge(inside, streamSubtitles(st))
	tagTracks(st, s.Subtitles)
	s.Subtitle = p.subtitleFor(ctx, s, r, s.Subtitles)
	p.complete(ctx, s, s.Subtitles)
	st.Use()
	p.add(s)
	return s, nil
}

// another is the torrent with which a device goes on after the one that plays there now,
// once it is sure that the device plays it.
func (p *Player) another(ctx context.Context, s *session, id string, d Device, app bool, name string) (*stream.Stream, error) {
	if s.stream == nil {
		return nil, errControl
	}
	st, err := p.Streams.Get(id)
	if err != nil {
		return nil, err
	}
	if err := st.Started(ctx); err != nil {
		return nil, err
	}
	if _, why := planFor(d, app, st.Media(), nil, qualities[0], p.canConvert(), st.Whole); why != "" {
		return nil, UnfitError{named(why, name)}
	}
	return st, nil
}

// streamTracks are the subtitles in the video of a stream.
func streamTracks(src jellyfin.Source) []Track {
	list := tracks(src, "Subtitle")
	for i, x := range list {
		n := slices.IndexFunc(src.Streams, func(y jellyfin.Stream) bool { return y.Index == x.Index })
		if src.Streams[n].Title == "" {
			list[i].Name = cmp.Or(spokenName(x.Lang), x.Name) // and not "eng"
		}
		list[i].Key, list[i].Source, list[i].Live = stream.TrackKey(x.Index), "embedded", true
		if !src.Streams[n].HI {
			list[i].rank = 1
		}
	}
	return list
}

// tagTracks tells of the tracks in the video whether they are cleaned.
func tagTracks(st *stream.Stream, list []Track) {
	for i, t := range list {
		if !t.Live {
			continue
		}
		out, version := st.Cleaned(t.Key)
		list[i].Tags, list[i].Source, list[i].version = subs.TagsIn, "embedded", version // it takes reading it to know
		if out {
			list[i].Tags, list[i].Source = subs.TagsOut, "cleaned"
		}
	}
}

// streamSubtitles are those beside it: files of the torrent, and what somebody added.
func streamSubtitles(st *stream.Stream) []subs.Playing {
	out := []subs.Playing{}
	same := map[string]int{}
	for _, x := range st.Subtitles() {
		p := subs.Playing{Key: x.Key, Name: x.Name, Lang: x.Lang, Forced: x.Forced, Source: "downloaded", Rank: 4, Tags: x.Tags, Version: x.Version}
		if x.Torrent {
			p.Source, p.Rank = "torrent", 3
		} else if x.Name == "" { // their own file
			p.Source = "sidecar"
		}
		if x.Tags == subs.TagsOut {
			p.Source = "cleaned"
		} else if x.HI {
			p.Rank -= 2
		}
		p.Label = cmp.Or(spokenName(x.Lang), x.Name)
		alike := fmt.Sprint(p.Label, p.Source, p.Tags, p.Forced)
		if same[alike]++; same[alike] > 1 {
			p.Label += fmt.Sprint(" ", same[alike])
		}
		out = append(out, p)
	}
	return out
}

// spokenName is what a language is called, "" when there is none.
func spokenName(lang string) string {
	tag, err := language.Parse(lang)
	if lang == "" || err != nil {
		return ""
	}
	return display.English.Tags().Name(tag)
}

// In what fits gives, %s is the name of the device.
const (
	noContainer = "%s doesn't play %c files"
	noPicture   = "%s can't show %c"
	noSound     = "%s can't play %c sound"
	noHDR       = "%s can't show this kind of HDR"
	noSize      = "The picture is larger than %s takes"
	noColours   = "%s can't show this colour depth"
	noConvert   = "seer can't convert this for %s"
)

func why(text, what string) string { return strings.ReplaceAll(text, "%c", what) }

// fits looks whether a device plays a file as it is, and with which sound track. why
// is empty when it does. app is for the Android app, which takes the first sound
// that the phone can play. The others only know the first of the file.
func fits(d Device, app bool, src jellyfin.Source) (sound *jellyfin.Stream, no string) {
	var audio []jellyfin.Stream
	for _, x := range src.Streams {
		if x.Type == "Audio" {
			audio = append(audio, x)
		}
	}
	if d.Mpv {
		if len(audio) > 0 {
			sound = &audio[0]
		}
		return sound, ""
	}
	if !slices.Contains(d.Containers, src.Container) {
		return nil, why(noContainer, strings.ToUpper(src.Container))
	}
	for _, v := range src.Streams {
		if v.Type != "Video" {
			continue
		}
		hdr := v.VideoRangeType != "" && v.VideoRangeType != "SDR" && v.VideoRangeType != "DOVIWithSDR"
		switch {
		case !slices.Contains(d.Video, v.Codec):
			return nil, why(noPicture, v.CodecName())
		case v.Codec == "h264" && v.BitDepth > 8:
			return nil, noColours
		case v.VideoRangeType == "DOVI" && !d.DolbyVision, hdr && !d.HDR:
			return nil, noHDR
		case d.MaxHeight > 0 && lines(v.Width, v.Height) > d.MaxHeight:
			return nil, noSize
		}
		break
	}
	for i, a := range audio {
		if codec := a.Codec; slices.Contains(d.Audio, codec) {
			return &audio[i], ""
		}
		if !app {
			break
		}
	}
	if len(audio) > 0 {
		return nil, why(noSound, jellyfin.Stream{Type: "Audio", Codec: audio[0].Codec}.CodecName())
	}
	return nil, ""
}

var (
	reMP4    = regexp.MustCompile(`(?i)\b(mp4|m4v|yts|yify)\b|\[YTS`)
	reHDR    = regexp.MustCompile(`(?i)\b(hdr|hdr10|hdr10plus|hlg|dv|dovi|dolby[ ._-]?vision)\b`)
	reTenBit = regexp.MustCompile(`(?i)\b(10[ ._-]?bits?|hi10p?)\b`)
	sounds   = []struct {
		re    *regexp.Regexp
		codec string
	}{ // the one that comes first in a file goes first
		{regexp.MustCompile(`(?i)\b(true[ ._-]?hd)`), "truehd"},
		{regexp.MustCompile(`(?i)\b(dts)`), "dts"},
		{regexp.MustCompile(`(?i)\b(ddp|dd\+|e[ ._-]?ac[ ._-]?3|ddpa)`), "eac3"},
		{regexp.MustCompile(`(?i)\b(dd[ ._-]?[257]|ac[ ._-]?3)`), "ac3"},
		{regexp.MustCompile(`(?i)\b(flac)`), "flac"},
		{regexp.MustCompile(`(?i)\b(opus)`), "opus"},
		{regexp.MustCompile(`(?i)\b(aac)`), "aac"},
	}
)

// guess is what a release most likely is made of, going by its name.
func guess(title, indexer string, in release.Info) jellyfin.Source {
	src := jellyfin.Source{Container: "mkv"}
	if reMP4.MatchString(title) || strings.EqualFold(indexer, "YTS") {
		src.Container = "mp4"
	}
	v := jellyfin.Stream{Type: "Video", Codec: "h264", BitDepth: 8, VideoRangeType: "SDR"}
	switch {
	case in.Codec == "x265", in.Codec == "" && in.Resolution == "2160p":
		v.Codec = "hevc"
	case in.Codec == "av1":
		v.Codec = "av1"
	case in.Codec == "xvid":
		v.Codec, src.Container = "mpeg4", "avi"
	}
	if reTenBit.MatchString(title) {
		v.BitDepth = 10
	}
	if reHDR.MatchString(title) {
		v.VideoRangeType = "HDR10"
	}
	switch in.Resolution {
	case "2160p":
		v.Width, v.Height = 3840, 2160
	case "1080p":
		v.Width, v.Height = 1920, 1080
	}
	src.Streams = []jellyfin.Stream{v}
	for _, x := range sounds {
		if x.re.MatchString(title) {
			src.Streams = append(src.Streams, jellyfin.Stream{Type: "Audio", Codec: x.codec, Index: 1})
			break
		}
	}
	return src
}

// Offer tells how a device most likely gets a release: converts is as Playback.Converts, and
// unfit is why it can't play it at all, "" when it can. seer only knows for sure once the
// start of it has come in.
func (p *Player) Offer(d Device, app bool, title, indexer string, in release.Info) (converts, unfit string) {
	how, no := planFor(d, app, guess(title, indexer, in), nil, qualities[0], p.canConvert(), nil)
	if no != "" {
		return "", named(no, d.name())
	}
	return how.converts, ""
}

// Slow tells whether converting the picture of a release may go slower than it plays: when
// the processor has to do it.
func (p *Player) Slow() bool { return p.canConvert() && p.Convert.Chip().Device == "" }

// DeviceOf is what a TV, phone or browser in the list of devices plays, to look what
// fits it before it plays anything. app is as for fits. A phone or browser only says it
// when it plays, so of those it is what every one of them can.
//
// AnyCast is a TV that only Chrome or the phone of somebody finds: seer hears what it
// is once it plays there.
func (p *Player) DeviceOf(u store.User, id string) (d Device, app bool, err error) {
	if id == AnyCast {
		return tvDevice("", sendBest), false, nil
	}
	if there, ok := strings.CutPrefix(id, onScreen); ok {
		o := p.openScreen(u, there)
		switch {
		case o == nil:
			return Device{}, false, errNotOpen
		case o.kind() == Desktop:
			return Device{Name: o.name(), Mpv: true}, false, nil
		case o.kind() == Android:
			return Device{Name: o.name(), Containers: []string{"mp4", "webm", "mkv", "ts"}, Video: []string{"h264", "hevc", "vp9", "vp8"}, Audio: []string{"aac", "mp3", "opus", "vorbis", "flac"}}, true, nil
		}
		return Device{Name: o.name()}.clean(), false, nil
	}
	tv, ok := p.device(id)
	if !ok {
		p.mu.Lock()
		c := p.casts[id] // one that a phone or browser casts to itself
		p.mu.Unlock()
		if c == nil {
			return Device{}, false, ErrNoTV
		}
		tv = c.tv
	}
	d = tvDevice(p.modelOf(tv), sendBest)
	if lg, ok := p.lg.at(tv.Host(), ""); ok && len(lg.Device.Containers) > 0 {
		d = lg.Device
	}
	d.Name = tv.Name
	return d, false, nil
}

// AnyCast is the id of a Chromecast that seer doesn't know itself.
const AnyCast = "chrome"

// Clean leaves of what a device says of itself only what seer knows.
func (d Device) Clean() Device { return d.clean() }
