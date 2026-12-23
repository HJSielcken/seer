package core

import (
	"context"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

// HistoryLine is an event as the history shows it.
type HistoryLine struct {
	store.Event
	Release  *HistoryRelease  `json:"release,omitempty"`
	Download *HistoryDownload `json:"download,omitempty"`
}

// HistoryRelease is the release an event is about, read back from its detail.
type HistoryRelease struct {
	Name       string `json:"name"`
	Season     *int   `json:"season"`
	Episodes   []int  `json:"episodes"` // empty for a season pack
	Resolution string `json:"resolution"`
	Source     string `json:"source"`
	Codec      string `json:"codec"`
	Note       string `json:"note"` // the indexer, or why it failed
}

// HistoryDownload is the download an event is about, with what came of it.
type HistoryDownload struct {
	store.Download
	Files   []HistoryFile `json:"files"`   // those still in the library
	Blocked bool          `json:"blocked"` // a failed one seer won't pick again
}

// HistoryFile is a file in the library.
type HistoryFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// History lists what happened, newest first, as store.Events does. With
// downloads the lines about one say more, for who manages them.
func (s *Service) History(ctx context.Context, downloads bool, mediaID int64, limit, offset int, kinds ...string) ([]HistoryLine, error) {
	events, err := s.Store.Events(ctx, mediaID, limit, offset, kinds...)
	if err != nil {
		return nil, err
	}
	out := make([]HistoryLine, len(events))
	for i, e := range events {
		out[i] = HistoryLine{Event: e, Release: releaseOf(e.Kind, e.Detail)}
	}
	if downloads {
		err = s.addDownloads(ctx, out)
	}
	return out, err
}

// addDownloads finds the download of each line about a release: the last one
// with that name that was added by then.
func (s *Service) addDownloads(ctx context.Context, lines []HistoryLine) error {
	var media []int64
	for _, l := range lines {
		if l.Release != nil && l.MediaID != 0 && !slices.Contains(media, l.MediaID) {
			media = append(media, l.MediaID)
		}
	}
	if len(media) == 0 {
		return nil
	}
	dls, err := s.Store.DownloadsOf(ctx, media)
	if err != nil {
		return err
	}
	files := map[int64][]HistoryFile{}
	for _, id := range media {
		fs, err := s.Store.Files(ctx, id)
		if err != nil {
			return err
		}
		for _, f := range fs {
			// A double episode is one file with a row for each.
			hf := HistoryFile{Name: filepath.Base(f.Path), Size: f.Size}
			if f.DownloadID != nil && !slices.Contains(files[*f.DownloadID], hf) {
				files[*f.DownloadID] = append(files[*f.DownloadID], hf)
			}
		}
	}
	for i := range lines {
		l := &lines[i]
		if l.Release == nil {
			continue
		}
		at := slices.IndexFunc(dls, func(d store.Download) bool {
			return d.MediaID == l.MediaID && d.Title == l.Release.Name && !d.AddedAt.After(l.At.Add(time.Minute))
		})
		if at < 0 {
			continue
		}
		d := HistoryDownload{Download: dls[at], Files: []HistoryFile{}}
		switch l.Kind {
		case EventImported, EventUpgraded:
			d.Files = append(d.Files, files[d.ID]...)
		case EventFailed:
			d.Blocked, _ = s.Store.Blocked(ctx, d.InfoHash)
		}
		l.Download = &d
	}
	return nil
}

const (
	noteReplaces = " · replaces what you have"
	noteKept     = " · the file you have stays"
	noteGone     = " is no longer in qBittorrent"
	noteBy       = " · by "
)

var (
	reEpLabel = regexp.MustCompile(`^S(\d{2,})(?:E(\d{2,}))? · `)
	// Where the reason starts: a release name can have a colon of its own.
	reFailure = regexp.MustCompile(`: (?:import failed: |qBittorrent state: |stalled for |contains (?:blocked file: |no video)|No progress for |Can't add this to the library: |qBittorrent (?:can't find|reports an error)|Contains (?:a blocked file: |no video))`)
)

// releaseOf reads the detail that grab, importOrStrike, fail, SyncDownloads
// and noteCancelled write. It is nil for an event that isn't about a release.
func releaseOf(kind, detail string) *HistoryRelease {
	r := HistoryRelease{Name: detail}
	if m := reEpLabel.FindStringSubmatch(detail); m != nil {
		season, _ := strconv.Atoi(m[1])
		r.Season = &season
		if m[2] != "" {
			episode, _ := strconv.Atoi(m[2])
			r.Episodes = []int{episode}
		}
		r.Name = detail[len(m[0]):]
	}
	switch kind {
	case EventGrabbed:
		name, replaces := strings.CutSuffix(r.Name, noteReplaces)
		r.Name = name
		if i := strings.LastIndex(name, " · "); i >= 0 {
			r.Name, r.Note = name[:i], name[i+len(" · "):]
		}
		if replaces {
			r.Note += noteReplaces
		}
	case EventImported, EventUpgraded:
	case EventCancelled:
		if i := strings.LastIndex(r.Name, noteBy); i >= 0 {
			r.Name, r.Note = r.Name[:i], "by "+r.Name[i+len(noteBy):]
		}
	case EventFailed:
		at := strings.LastIndex(r.Name, ": ")
		if m := reFailure.FindStringIndex(r.Name); m != nil {
			at = m[0]
		}
		if at >= 0 {
			r.Name, r.Note = r.Name[:at], r.Name[at+len(": "):]
		}
	case EventRemoved:
		r.Name = strings.TrimSuffix(r.Name, noteGone)
	default:
		return nil
	}
	in := release.Parse(r.Name)
	r.Resolution, r.Source, r.Codec = in.Resolution, in.Source, in.Codec
	if r.Season == nil && len(in.Seasons) == 1 {
		r.Season = &in.Seasons[0]
	}
	// A label with only a season can also be a double episode.
	if r.Season != nil && len(r.Episodes) == 0 && slices.Equal(in.Seasons, []int{*r.Season}) {
		r.Episodes = in.Episodes
	}
	return &r
}
