package core

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/store"
)

// Status values shown in the UI.
const (
	StatusAvailable   = "available"   // everything wanted is on disk
	StatusPartial     = "partial"     // some episodes on disk
	StatusDownloading = "downloading" // at least one active download
	StatusWanted      = "wanted"      // monitored, out and not here: seer searches for it
	StatusNotFound    = "notfound"    // the same, and the last search found nothing that fits
	StatusSpace       = "space"       // the same, and it waits for disk space
	StatusWaiting     = "waiting"     // monitored, and nothing of it is out yet
	StatusUnmonitored = "unmonitored"
	StatusPending     = "pending"  // nothing here, and a request waits for approval
	StatusDeclined    = "declined" // nothing here, and the last request was declined
)

// Summary is a library item with computed state for the UI.
type Summary struct {
	store.Media
	Status       string `json:"status"`
	EpisodeCount int    `json:"episodeCount"` // aired, monitored (or owned)
	EpisodeFiles int    `json:"episodeFiles"`
	Downloading  int    `json:"downloading"`
	Links        Links  `json:"links"`
}

// Links to the item elsewhere.
type Links struct {
	TMDB     string `json:"tmdb"`
	IMDB     string `json:"imdb,omitempty"`
	Jellyfin string `json:"jellyfin,omitempty"`
}

func (s *Service) links(m store.Media) Links {
	l := Links{TMDB: fmt.Sprintf("https://www.themoviedb.org/%s/%d", m.Type, m.TMDBID)}
	if m.IMDBID != "" {
		l.IMDB = "https://www.imdb.com/title/" + m.IMDBID + "/"
	}
	if m.JellyfinID != "" {
		jf := s.Settings().Jellyfin
		base := jf.PublicURL
		if base == "" {
			base = jf.URL
		}
		if base != "" {
			l.Jellyfin = strings.TrimRight(base, "/") + "/web/#/details?id=" + m.JellyfinID
		}
	}
	return l
}

// jellyfinLookups remembers when each title was last looked for in Jellyfin.
type jellyfinLookups struct {
	mu sync.Mutex
	at map[int64]time.Time
}

// due reports whether it is time to look for a title, and whether this is the
// first time.
func (l *jellyfinLookups) due(mediaID int64) (due, first bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	at, seen := l.at[mediaID]
	if seen && time.Since(at) < time.Minute {
		return false, false
	}
	if l.at == nil {
		l.at = map[int64]time.Time{}
	}
	l.at[mediaID] = time.Now()
	return true, !seen
}

// ResolveJellyfinID looks up (and stores) the Jellyfin id of an item without
// one. Errors are ignored: links are best effort. Pages ask for the same title
// every few seconds, so only the first lookup is waited for; later ones happen
// in the background, once a minute.
func (s *Service) ResolveJellyfinID(ctx context.Context, m *store.Media) {
	j := s.Jellyfin()
	if m.JellyfinID != "" || !j.Configured() {
		return
	}
	due, first := s.lookups.due(m.ID)
	if !due {
		return
	}
	id, typ, tmdbID := m.ID, m.Type, m.TMDBID
	look := func(ctx context.Context) string {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		items, err := j.Find(ctx, typ, tmdbID, "")
		if err != nil {
			return ""
		}
		for _, it := range items {
			if !s.Gone(it.Paths()) {
				_ = s.Store.SetJellyfinID(ctx, id, it.ID)
				return it.ID
			}
		}
		return ""
	}
	if first {
		m.JellyfinID = look(ctx)
		return
	}
	go look(context.WithoutCancel(ctx))
}

func (s *Service) Summarize(ctx context.Context, m store.Media) (Summary, error) {
	sum := Summary{Media: m, Links: s.links(m)}
	active, err := s.Store.Downloads(ctx, m.ID, store.DownloadQueued, store.DownloadDownloading, store.DownloadCompleted)
	if err != nil {
		return sum, err
	}
	sum.Downloading = len(active)
	waiting := false
	if m.Type == "tv" {
		eps, err := s.Store.Episodes(ctx, m.ID)
		if err != nil {
			return sum, err
		}
		today := s.Now().UTC().Format("2006-01-02")
		waiting = m.NewEpisodes != store.NewNone
		for _, e := range eps {
			if e.Season == 0 {
				continue
			}
			// Counted below when it is out, so this one still has to come.
			waiting = waiting || e.Monitored && !e.HasFile
			if e.HasFile {
				sum.EpisodeFiles++
			}
			if e.HasFile || (e.Monitored && e.AirDate != "" && e.AirDate <= today) {
				sum.EpisodeCount++
			}
		}
	}
	switch {
	case m.Type == "movie" && m.HasFile:
		sum.Status = StatusAvailable
	case m.Type == "tv" && sum.EpisodeCount > 0 && sum.EpisodeFiles == sum.EpisodeCount:
		sum.Status = StatusAvailable
	case sum.Downloading > 0:
		sum.Status = StatusDownloading
	case m.Type == "tv" && sum.EpisodeFiles > 0:
		sum.Status = StatusPartial
	case m.Monitored && m.Type == "tv" && sum.EpisodeCount == 0 && waiting, m.Monitored && s.notOutYet(m):
		sum.Status = StatusWaiting
	case m.Monitored && (m.Type != "tv" || sum.EpisodeCount > 0):
		sum.Status = s.wantedStatus(m.ID)
	default:
		sum.Status, err = s.requestStatus(ctx, m.ID)
	}
	return sum, err
}

// requestStatus is the status of a title seer has nothing of and doesn't look
// for: a request that waits comes first, then what the last one came to.
func (s *Service) requestStatus(ctx context.Context, mediaID int64) (string, error) {
	pending, err := s.Store.MediaRequests(ctx, mediaID, store.RequestPending)
	if err != nil {
		return "", err
	}
	if len(pending) > 0 {
		return StatusPending, nil
	}
	declined, err := s.Store.MediaRequests(ctx, mediaID, store.RequestDeclined)
	if err != nil || len(declined) == 0 {
		return StatusUnmonitored, err
	}
	approved, err := s.Store.MediaRequests(ctx, mediaID, store.RequestApproved)
	if err != nil {
		return "", err
	}
	if n := len(approved); n > 0 && approved[n-1].ID > declined[len(declined)-1].ID {
		return StatusUnmonitored, nil
	}
	return StatusDeclined, nil
}

// LibraryItem is a Summary with what the library is sorted and filtered by.
type LibraryItem struct {
	Summary
	store.MediaInfo
	Size             int64 `json:"size"` // of the files seer knows
	MissingSubtitles bool  `json:"missingSubtitles"`
}

// Library lists the titles seer has or looks for. A title that was only asked
// for, and still waits or was declined, is not in it.
func (s *Service) Library(ctx context.Context) ([]LibraryItem, error) {
	media, err := s.Store.ListMedia(ctx)
	if err != nil {
		return nil, err
	}
	infos, err := s.Store.MediaInfos(ctx)
	if err != nil {
		return nil, err
	}
	disk, err := s.Store.OnDisk(ctx, s.SubtitleLanguages())
	if err != nil {
		return nil, err
	}
	out := make([]LibraryItem, 0, len(media))
	for _, m := range media {
		sum, err := s.Summarize(ctx, m)
		if err != nil {
			return nil, err
		}
		if sum.Status == StatusPending || sum.Status == StatusDeclined {
			continue
		}
		out = append(out, LibraryItem{Summary: sum, MediaInfo: infos[m.ID], Size: disk[m.ID].Size, MissingSubtitles: disk[m.ID].MissingSubtitles})
	}
	return out, nil
}
