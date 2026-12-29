package core

import (
	"context"
	"path"
	"path/filepath"
	"strings"

	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/subs"
)

// PlayingFile finds the file that plays, by its path in Jellyfin. ok is false
// when seer doesn't have it.
func (s *Service) PlayingFile(ctx context.Context, mediaID int64, jellyfinPath string) (id int64, ok bool) {
	files, err := s.Store.Files(ctx, mediaID)
	if err != nil {
		s.Log.Warn("find the file that plays", "err", err)
		return 0, false
	}
	at := filepath.Clean(s.Settings().Paths.JellyfinMap.Back().Apply(jellyfinPath))
	for _, f := range files {
		if filepath.Clean(f.Path) == at {
			return f.ID, true
		}
	}
	return 0, false
}

// PlayingSubtitles lists the subtitles of a file for who plays it: those named
// after the video, and the tracks inside it in their order.
func (s *Service) PlayingSubtitles(ctx context.Context, fileID int64) ([]subs.Playing, error) {
	f, err := s.Store.File(ctx, fileID)
	if err != nil {
		return nil, err
	}
	out := []subs.Playing{}
	for _, c := range sidecars(f.Path) {
		read := s.hiFiles.read(c.path)
		if read.lines == 0 {
			continue
		}
		p := subs.Playing{Key: c.key, Lang: c.Lang, Forced: c.Forced, Version: read.at.UnixMilli()}
		if read.tags > 0 {
			p.Tags = subs.TagsIn
		}
		from := "Separate file"
		if o, err := s.Store.SubtitleOriginal(ctx, f.ID, originalKey(f, c.path, c.Lang)); err == nil {
			p.Tags, from = subs.TagsOut, "HI tags removed"
			if o.Edited {
				from = "Edited"
			}
		} else if f.Subtitles[c.Lang] == SubDownloaded && c.path == subtitlePath(f, c.Lang) || s.Store.SubtitleDownloaded(ctx, read.hash) {
			from = "Downloaded"
		}
		p.Name = from
		if label := subtitleLabel(f, c); label != "" && label != "Cleaned" && label != "Edited" {
			p.Name = label
			if p.Tags == subs.TagsOut {
				p.Name += ", " + from
			}
		}
		out = append(out, p)
	}
	tracks, err := subtitleTracks(f.Path)
	if err != nil {
		s.Log.Debug("read subtitle tracks", "file", f.Path, "err", err)
	}
	for _, t := range tracks {
		p := subs.Playing{Key: trackKey(t), Lang: s.trackLang(t), Forced: t.Forced, Embedded: true}
		if t.Text() {
			p.Tags = subs.TagsIn // it takes reading the video to know
		}
		out = append(out, p)
	}
	return out, nil
}

// tellSubtitle has a video that plays show the new text of a subtitle.
func (s *Service) tellSubtitle(f store.File, was, now string) {
	if s.SubtitleChanged != nil {
		s.SubtitleChanged(f.ID, was, now)
	}
}

// subtitleLabel is the word seer put between the name of the video and the
// language, like "SubVault" (see freeSubtitlePath).
func subtitleLabel(f store.File, c sidecar) string {
	rest, ok := strings.CutPrefix(trimExt(path.Base(c.key)), trimExt(filepath.Base(f.Path))+".")
	if !ok || c.Lang == "" {
		return ""
	}
	label, ok := strings.CutSuffix(rest, "."+c.Lang)
	if !ok || strings.Contains(label, ".") {
		return ""
	}
	return label
}

// PlayingText reads a subtitle next to a video.
func (s *Service) PlayingText(ctx context.Context, fileID int64, key string) ([]subs.Cue, error) {
	f, err := s.Store.File(ctx, fileID)
	if err != nil {
		return nil, err
	}
	t, err := s.subtitleText(ctx, f, key)
	if err != nil {
		return nil, err
	}
	if t.cleaned {
		return t.now, nil
	}
	return t.cues, nil
}
