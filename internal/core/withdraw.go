package core

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/HJSielcken/seer/internal/store"
)

// ErrNotOpen is returned for a request that is declined or withdrawn already.
var ErrNotOpen = errors.New("this request is already closed")

// Withdrawal is what withdrawing a request does.
type Withdrawal struct {
	Stops     bool     `json:"stops"`     // seer stops looking for something
	Seasons   []int    `json:"seasons"`   // of a series: the seasons it stops looking for
	Others    []string `json:"others"`    // who else asked for the same; that stays
	Downloads int      `json:"downloads"` // still coming in for what stops

	downloads []store.Download
	newToo    bool    // episodes that appear later are no longer wanted either
	same      []int64 // open requests of the same person that ask for nothing more
}

// PlanWithdrawal works out what withdrawing a request does, without doing it.
func (s *Service) PlanWithdrawal(ctx context.Context, req store.Request) (Withdrawal, error) {
	w := Withdrawal{Seasons: []int{}, Others: []string{}}
	switch req.Status {
	case store.RequestPending:
		return w, nil // nothing was started for it
	case store.RequestApproved:
	default:
		return w, ErrNotOpen
	}
	m, err := s.Store.Media(ctx, req.MediaID)
	if err != nil {
		return w, err
	}
	eps, err := s.Store.Episodes(ctx, m.ID)
	if err != nil {
		return w, err
	}
	// A request without seasons is about all of them.
	seasonsOf := func(r store.Request) []int {
		if len(r.Seasons) > 0 {
			return r.Seasons
		}
		about := eps
		if r.Monitor != "" && r.Monitor != MonitorMissing { // what was missing then can be here now
			about = chooseEpisodes(withoutFiles(eps), r.Monitor, r.CreatedAt.UTC().Format("2006-01-02"))
		}
		var all []int
		for _, e := range about {
			if e.Season > 0 && !slices.Contains(all, e.Season) {
				all = append(all, e.Season)
			}
		}
		return all
	}
	mine := seasonsOf(req)
	asked, err := s.Store.MediaRequests(ctx, m.ID, store.RequestApproved)
	if err != nil {
		return w, err
	}
	wanted := map[int]bool{} // by the requests that stay
	follows, followed := followsNew(req.Monitor), false
	for _, r := range asked {
		if r.ID == req.ID {
			continue
		}
		theirs := seasonsOf(r)
		overlap := m.Type == "movie" || follows && followsNew(r.Monitor) || slices.ContainsFunc(theirs, func(sn int) bool { return slices.Contains(mine, sn) })
		if !overlap {
			continue
		}
		more := slices.ContainsFunc(theirs, func(sn int) bool { return !slices.Contains(mine, sn) })
		if r.UserID == req.UserID && r.RequestedBy == req.RequestedBy && (m.Type == "movie" || !more) {
			w.same = append(w.same, r.ID)
			continue
		}
		followed = followed || followsNew(r.Monitor)
		if r.UserID == req.UserID && r.RequestedBy == req.RequestedBy {
			continue // their other seasons stay, the ones withdrawn here don't
		}
		if !slices.Contains(w.Others, r.RequestedBy) {
			w.Others = append(w.Others, r.RequestedBy)
		}
		for _, sn := range theirs {
			wanted[sn] = true
		}
	}
	if m.Type == "movie" {
		w.Stops = len(w.Others) == 0
	} else {
		for _, sn := range mine {
			if !wanted[sn] {
				w.Seasons = append(w.Seasons, sn)
			}
		}
		slices.Sort(w.Seasons)
		w.newToo = follows && !followed
		w.Stops = len(w.Seasons) > 0 || w.newToo
	}
	if !w.Stops {
		return w, nil
	}
	dls, err := s.Store.Downloads(ctx, m.ID, activeStatuses...)
	if err != nil {
		return w, err
	}
	for _, d := range dls {
		if m.Type == "movie" || d.Season != nil && slices.Contains(w.Seasons, *d.Season) {
			w.downloads = append(w.downloads, d)
		}
	}
	w.Downloads = len(w.downloads)
	return w, nil
}

// WithdrawRequest takes back a request. For an approved one seer stops
// looking for the title or seasons, except where someone else asked for the
// same. Files in the library stay; running downloads go when asked.
func (s *Service) WithdrawRequest(ctx context.Context, id int64, deleteDownloads bool, by string) (Withdrawal, error) {
	req, err := s.Store.Request(ctx, id)
	if err != nil {
		return Withdrawal{}, err
	}
	w, err := s.PlanWithdrawal(ctx, req)
	if err != nil {
		return w, err
	}
	m, err := s.Store.Media(ctx, req.MediaID)
	if err != nil {
		return w, err
	}
	if w.newToo {
		if err := s.Store.SetNewEpisodes(ctx, m.ID, store.NewNone); err != nil {
			return w, err
		}
	}
	if w.Stops {
		if err := s.stopLooking(ctx, m, w.Seasons); err != nil {
			return w, err
		}
	}
	if deleteDownloads {
		if err := s.cancel(ctx, w.downloads, by); err != nil {
			return w, fmt.Errorf("seer stopped searching, but could not cancel the download: %w", err)
		}
	}
	for _, id := range append(w.same, req.ID) {
		if err := s.Store.SetRequestStatus(ctx, id, store.RequestWithdrawn, by); err != nil {
			return w, err
		}
	}
	detail := "requested by " + req.RequestedBy + " · withdrawn by " + by
	text := "Requested by " + req.RequestedBy + ", withdrawn by " + by + "."
	if part := requestPart(req.Seasons, req.Monitor); part != "" {
		text = requestText(req.RequestedBy, part) + " Withdrawn by " + by + "."
	}
	if len(req.Seasons) > 0 {
		detail = seasonList(req.Seasons) + " · " + detail
	} else if req.Monitor != "" {
		detail = monitorNames[req.Monitor] + " · " + detail
	}
	s.event(ctx, EventWithdrawn, m, detail, text)
	return w, nil
}

// withoutFiles is eps as if nothing was downloaded yet.
func withoutFiles(eps []store.Episode) []store.Episode {
	out := slices.Clone(eps)
	for i := range out {
		out[i].HasFile = false
	}
	return out
}

// stopLooking switches monitoring off for a movie, or for seasons of a series
// and the series itself when nothing of it is left to look for.
func (s *Service) stopLooking(ctx context.Context, m store.Media, seasons []int) error {
	if m.Type == "movie" {
		return s.Store.SetMonitored(ctx, m.ID, false)
	}
	for _, sn := range seasons {
		// A season can be gone from TMDB since.
		if err := s.Store.SetSeasonMonitored(ctx, m.ID, sn, false); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	eps, err := s.Store.Episodes(ctx, m.ID)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(eps, func(e store.Episode) bool { return e.Season > 0 && e.Monitored }) {
		return nil
	}
	return s.Store.SetMonitored(ctx, m.ID, false)
}
