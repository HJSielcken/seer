package core

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

// HistoryLine is an event as the history shows it.
type HistoryLine struct {
	store.Event
	Release *HistoryRelease `json:"release,omitempty"`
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

// History lists what happened, newest first, as store.Events does.
func (s *Service) History(ctx context.Context, mediaID int64, limit, offset int, kinds ...string) ([]HistoryLine, error) {
	events, err := s.Store.Events(ctx, mediaID, limit, offset, kinds...)
	if err != nil {
		return nil, err
	}
	out := make([]HistoryLine, len(events))
	for i, e := range events {
		out[i] = HistoryLine{Event: e, Release: releaseOf(e.Kind, e.Detail)}
	}
	return out, nil
}

const (
	noteReplaces = " · replaces what you have"
	noteKept     = " · the file you have stays"
	noteGone     = " is no longer in qBittorrent"
)

var (
	reEpLabel = regexp.MustCompile(`^S(\d{2,})(?:E(\d{2,}))? · `)
	// Where the reason starts: a release name can have a colon of its own.
	reFailure = regexp.MustCompile(`: (?:import failed: |qBittorrent state: |stalled for |contains (?:blocked file: |no video))`)
)

// releaseOf reads the detail that grab, importOrStrike, fail and
// SyncDownloads write. It is nil for an event that isn't about a release.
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
