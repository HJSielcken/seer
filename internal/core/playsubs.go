package core

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strconv"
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
	same := map[string]int{} // how many look alike so far
	for _, c := range sidecars(f.Path) {
		read := s.hiFiles.read(c.path)
		if read.lines == 0 {
			continue
		}
		p := subs.Playing{Key: c.key, Lang: c.Lang, Forced: c.Forced, Rank: c.rank(f.Path, c.Lang), Version: read.at.UnixMilli()}
		if read.tags > 0 {
			p.Tags = subs.TagsIn
		}
		from := "Separate file"
		p.Source = SubSidecar
		if o, err := s.Store.SubtitleOriginal(ctx, f.ID, originalKey(f, c.path, c.Lang)); err == nil {
			p.Tags, p.Source, from = subs.TagsOut, SubCleaned, "HI tags removed"
			if o.Edited {
				p.Source, from = SubEdited, "Edited"
			}
		} else if f.Subtitles[c.Lang] == SubDownloaded && c.path == subtitlePath(f, c.Lang) || s.Store.SubtitleDownloaded(ctx, read.hash) {
			p.Source, from = SubDownloaded, "Downloaded"
		}
		p.Name = from
		label := subtitleLabel(f, c)
		if label == "Cleaned" || label == "Edited" {
			label = ""
		}
		if c.Lang != "" {
			p.Label = languageName(c.Lang)
			// A number says nothing by itself, and Jellyfin puts it first.
			if _, err := strconv.Atoi(label); err != nil && label != "" {
				p.Label += ", " + label
			}
			alike := fmt.Sprint(p.Label, p.Source, p.Tags, p.Forced)
			if same[alike]++; same[alike] > 1 {
				p.Label += fmt.Sprint(" ", same[alike])
			}
		}
		if label != "" {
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
		p := subs.Playing{Key: trackKey(t), Lang: s.trackLang(t), Forced: t.Forced, Source: SubEmbedded, Embedded: true}
		p.Rank = 1 // after the files, as in pickSubtitle
		if !t.MarkedHI() {
			p.Rank = 2
		}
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

// errSlowTrack is for a track that takes reading the whole video.
var errSlowTrack = errors.New("the subtitle can't be read quickly")

// PlayingText reads a subtitle next to a video, or a track inside it where the
// video says where its text is.
func (s *Service) PlayingText(ctx context.Context, fileID int64, key string) ([]subs.Cue, error) {
	f, err := s.Store.File(ctx, fileID)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(key, "track:") {
		tracks, err := subtitleTracks(f.Path)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(tracks, func(t subs.Track) bool { return trackKey(t) == key })
		if i < 0 {
			return nil, ErrNoSubtitle
		}
		if tracks[i].Codec != "tx3g" {
			return nil, errSlowTrack
		}
		return subs.MP4Text(ctx, f.Path, tracks[i])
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
