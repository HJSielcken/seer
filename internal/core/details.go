package core

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/store"
)

// FileDetails is what is in a video file. seer knows its name and size, and
// Jellyfin the rest.
type FileDetails struct {
	ID      int64     `json:"id"`
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	Release string    `json:"release"`
	AddedAt time.Time `json:"addedAt"`
	// Problem says why there is nothing more than this.
	Problem   string          `json:"problem,omitempty"`
	Container string          `json:"container"`
	Duration  float64         `json:"duration"` // seconds
	BitRate   int64           `json:"bitRate"`  // bits per second, as everywhere here
	Video     []VideoTrack    `json:"video"`
	Audio     []AudioTrack    `json:"audio"`
	Subtitles []SubtitleTrack `json:"subtitles"`
}

// VideoTrack has 0 or "" for what Jellyfin doesn't know, like the other tracks.
type VideoTrack struct {
	Codec     string  `json:"codec"` // "HEVC"
	Profile   string  `json:"profile"`
	Width     int     `json:"width"`
	Height    int     `json:"height"`
	Range     string  `json:"range"` // "SDR", "HDR10", "Dolby Vision 8.1 with HDR10"
	BitDepth  int     `json:"bitDepth"`
	FrameRate float64 `json:"frameRate"`
	BitRate   int64   `json:"bitRate"`
	Text      string  `json:"text"` // all of it in short
}

type AudioTrack struct {
	Language   string `json:"language"` // ISO 639-2, "eng"
	Title      string `json:"title"`
	Codec      string `json:"codec"`    // "Dolby Digital Plus with Atmos"
	Channels   string `json:"channels"` // "5.1"
	SampleRate int    `json:"sampleRate"`
	BitRate    int64  `json:"bitRate"`
	Default    bool   `json:"default"`
	Text       string `json:"text"`
}

type SubtitleTrack struct {
	Language string `json:"language"`
	Title    string `json:"title"`
	Codec    string `json:"codec"` // "SRT", "PGS"
	Default  bool   `json:"default"`
	Forced   bool   `json:"forced"`
	HI       bool   `json:"hi"`
	External bool   `json:"external"` // a file next to the video
	Picture  bool   `json:"picture"`  // pictures of text, not text
}

// FileDetails tells what is in a file: its codecs, sound and subtitle tracks.
func (s *Service) FileDetails(ctx context.Context, f store.File) (FileDetails, error) {
	d := FileDetails{ID: f.ID, Path: f.Path, Size: f.Size, Release: f.Release, AddedAt: f.AddedAt,
		Video: []VideoTrack{}, Audio: []AudioTrack{}, Subtitles: []SubtitleTrack{}}
	if fi, err := os.Stat(f.Path); err == nil {
		d.Size = fi.Size()
	}
	m, err := s.Store.Media(ctx, f.MediaID)
	if err != nil {
		return d, err
	}
	if !s.Jellyfin().Configured() {
		d.Problem = "seer reads the rest from Jellyfin, which isn't set up yet."
		return d, nil
	}
	src, err := s.fileSource(ctx, m, f)
	if err != nil {
		s.Log.Warn("file details: jellyfin", "file", f.Path, "err", err)
		d.Problem = "seer reads the rest from Jellyfin, which can't be reached now."
		return d, nil
	}
	if src == nil || len(src.Streams) == 0 {
		d.Problem = "Jellyfin hasn't read this file yet. Look again in a few minutes."
		return d, nil
	}
	d.Container, d.Duration, d.BitRate = src.Container, src.Seconds(), src.Bitrate
	for _, t := range src.Streams {
		switch t.Type {
		case "Video":
			d.Video = append(d.Video, VideoTrack{Codec: t.CodecName(), Profile: t.Profile, Width: t.Width, Height: t.Height, Range: t.Range(),
				BitDepth: t.BitDepth, FrameRate: t.FrameRate, BitRate: t.BitRate, Text: t.Words()})
		case "Audio":
			d.Audio = append(d.Audio, AudioTrack{Language: t.Language, Title: t.Title, Codec: t.CodecName(), Channels: t.ChannelName(),
				SampleRate: t.SampleRate, BitRate: t.BitRate, Default: t.Default, Text: t.Words()})
		case "Subtitle":
			d.Subtitles = append(d.Subtitles, SubtitleTrack{Language: t.Language, Title: t.Title, Codec: t.CodecName(), Default: t.Default,
				Forced: t.Forced, HI: t.HI, External: t.External, Picture: !t.Text})
		}
	}
	return d, nil
}

// fileSource finds a file in Jellyfin, or nil when it isn't there. Jellyfin
// can have it under another item than seer remembers, so it looks by TMDB id
// too.
func (s *Service) fileSource(ctx context.Context, m store.Media, f store.File) (*jellyfin.Source, error) {
	j, back := s.Jellyfin(), s.Settings().Paths.JellyfinMap.Back()
	look := func(id string) (*jellyfin.Source, error) {
		var list []jellyfin.Source
		var err error
		if m.Type == "movie" {
			list, err = j.MovieSources(ctx, id)
		} else if f.Season != nil {
			list, err = j.SeasonSources(ctx, id, *f.Season)
		}
		for _, src := range list {
			if filepath.Clean(back.Apply(src.Path)) == filepath.Clean(f.Path) {
				return &src, nil
			}
		}
		return nil, err
	}
	if m.JellyfinID != "" {
		if src, err := look(m.JellyfinID); src != nil || err != nil {
			return src, err
		}
	}
	items, err := j.Find(ctx, m.Type, m.TMDBID, "")
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		if it.ID == m.JellyfinID {
			continue
		}
		if src, err := look(it.ID); src != nil || err != nil {
			return src, err
		}
	}
	return nil, nil
}
