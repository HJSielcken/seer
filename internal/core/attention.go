package core

import (
	"context"
	"slices"

	"github.com/HJSielcken/seer/internal/store"
)

// Why seer doesn't replace a failed download by itself.
const (
	StuckNothing = "nothing" // it searched, and found no other
	StuckOff     = "off"     // auto-download is off
	StuckSpace   = "space"   // it waits for disk space
)

// Attention is a movie or season of which a download failed, and that seer
// won't get without help.
type Attention struct {
	MediaID    int64   `json:"mediaId"`
	Title      string  `json:"title"`
	PosterPath string  `json:"posterPath"`
	Season     *int    `json:"season"`
	Episodes   []int   `json:"episodes"`  // those still missing
	Downloads  []int64 `json:"downloads"` // the failed ones, to dismiss
	Why        string  `json:"why"`
}

// Attention lists what failed and still needs someone, newest first. The last
// download counts: a movie or episode that is there, comes in, or was
// cancelled after it failed is not on the list. Neither is one seer has yet to
// search again.
func (s *Service) Attention(ctx context.Context) ([]Attention, error) {
	out := []Attention{}
	failed, err := s.Store.FailedDownloads(ctx)
	if err != nil || len(failed) == 0 {
		return out, err
	}
	var ids []int64
	for _, d := range failed {
		if !slices.Contains(ids, d.MediaID) {
			ids = append(ids, d.MediaID)
		}
	}
	all, err := s.Store.DownloadsOf(ctx, ids)
	if err != nil {
		return out, err
	}
	for _, id := range ids {
		m, err := s.Store.Media(ctx, id)
		if err != nil {
			return out, err
		}
		of := func(d store.Download) bool { return d.MediaID == id }
		// stuck gives the failed download that is the last for something.
		stuck := func(is func(store.Download) bool) (store.Download, bool) {
			i := slices.IndexFunc(all, func(d store.Download) bool { return of(d) && is(d) })
			if i < 0 || !slices.ContainsFunc(failed, func(d store.Download) bool { return d.ID == all[i].ID }) {
				return store.Download{}, false
			}
			return all[i], true
		}
		// add puts it on the list, unless seer still has to search.
		add := func(d store.Download, episode int, monitored bool) {
			why := StuckNothing
			switch {
			case !monitored:
				why = StuckOff
			case s.space.waits(id):
				why = StuckSpace
			case m.LastSearchAt == nil || m.LastSearchAt.Before(d.UpdatedAt):
				return
			}
			i := slices.IndexFunc(out, func(a Attention) bool {
				return a.MediaID == id && a.Why == why && (d.Season == nil || *a.Season == *d.Season)
			})
			if i < 0 {
				i = len(out)
				out = append(out, Attention{MediaID: id, Title: m.Title, PosterPath: m.PosterPath, Season: d.Season, Episodes: []int{}, Why: why})
			}
			a := &out[i]
			if episode > 0 {
				a.Episodes = append(a.Episodes, episode)
			}
			if !slices.Contains(a.Downloads, d.ID) {
				a.Downloads = append(a.Downloads, d.ID)
			}
		}
		if m.Type == "movie" {
			if d, ok := stuck(func(store.Download) bool { return true }); ok && !m.HasFile {
				add(d, 0, m.Monitored)
			}
			continue
		}
		eps, err := s.Store.Episodes(ctx, id)
		if err != nil {
			return out, err
		}
		for _, e := range eps {
			if e.HasFile {
				continue
			}
			if d, ok := stuck(func(d store.Download) bool { return inDownload(d, e) }); ok {
				add(d, e.Episode, m.Monitored && e.Monitored)
			}
		}
	}
	return out, nil
}
