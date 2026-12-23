package core

import (
	"context"
	"slices"

	"github.com/HJSielcken/seer/internal/store"
)

// What to monitor of a series. Specials are never part of a choice.
const (
	MonitorAll     = "all"     // every episode, and new ones
	MonitorFuture  = "future"  // episodes that air from today on, and new ones
	MonitorMissing = "missing" // episodes without a file, and new ones
	MonitorFirst   = "first"   // the first season only
	MonitorLatest  = "latest"  // the latest season that started airing, and new ones
)

var monitorNames = map[string]string{
	MonitorAll: "all episodes", MonitorFuture: "future episodes", MonitorMissing: "missing episodes",
	MonitorFirst: "first season", MonitorLatest: "latest season",
}

// ValidMonitor reports whether choice is one of the above.
func ValidMonitor(choice string) bool { return monitorNames[choice] != "" }

// followsNew reports whether a choice includes episodes that don't exist yet.
func followsNew(choice string) bool { return ValidMonitor(choice) && choice != MonitorFirst }

// chooseEpisodes returns the episodes a choice is about on a day.
func chooseEpisodes(eps []store.Episode, choice, today string) []store.Episode {
	first, latest := 0, 0
	for _, e := range eps {
		if e.Season <= 0 {
			continue
		}
		if first == 0 || e.Season < first {
			first = e.Season
		}
		if e.AirDate != "" && e.AirDate <= today {
			latest = max(latest, e.Season)
		}
	}
	var out []store.Episode
	for _, e := range eps {
		if e.Season <= 0 {
			continue
		}
		var ok bool
		switch choice {
		case MonitorAll:
			ok = true
		case MonitorFuture:
			ok = !e.HasFile && (e.AirDate == "" || e.AirDate >= today)
		case MonitorMissing:
			ok = !e.HasFile
		case MonitorFirst:
			ok = e.Season == first
		case MonitorLatest:
			ok = e.Season >= latest
		}
		if ok {
			out = append(out, e)
		}
	}
	return out
}

func (s *Service) today() string { return s.Now().UTC().Format("2006-01-02") }

// MonitorSeries monitors a series for a choice, in place of what was
// monitored of it before, and searches for what that leaves missing.
func (s *Service) MonitorSeries(ctx context.Context, mediaID int64, choice string, who Requester) error {
	m, err := s.Store.Media(ctx, mediaID)
	if err != nil {
		return err
	}
	if m.Type != "tv" {
		return s.MonitorMedia(ctx, mediaID, who)
	}
	eps, err := s.applyChoice(ctx, m.ID, choice, true)
	if err != nil {
		return err
	}
	// Recorded as a request, so who hears about it when something is ready.
	wants := followsNew(choice) || slices.ContainsFunc(eps, func(e store.Episode) bool { return !e.HasFile })
	asked, err := s.Store.MediaRequests(ctx, m.ID, store.RequestApproved)
	if err != nil {
		return err
	}
	if wants && !slices.ContainsFunc(asked, func(r store.Request) bool { return r.UserID == who.ID && r.Monitor == choice }) {
		req := store.Request{MediaID: m.ID, Monitor: choice, RequestedBy: who.Name, UserID: who.ID,
			Status: store.RequestApproved, CreatedAt: s.Now().UTC()}
		if err := s.Store.AddRequest(ctx, &req); err != nil {
			return err
		}
		s.event(ctx, EventRequested, m, monitorNames[choice]+" · by "+who.Name, requestText(who.Name, requestPart(nil, choice)))
	}
	s.Enqueue(m.ID)
	return nil
}

// applyChoice switches a series on for a choice. With replace, episodes
// outside the choice are no longer monitored.
func (s *Service) applyChoice(ctx context.Context, mediaID int64, choice string, replace bool) ([]store.Episode, error) {
	all, err := s.Store.Episodes(ctx, mediaID)
	if err != nil {
		return nil, err
	}
	eps := chooseEpisodes(all, choice, s.today())
	ids := make([]int64, len(eps))
	for i, e := range eps {
		ids[i] = e.ID
	}
	follow := store.NewNone
	if followsNew(choice) {
		follow = store.NewEpisodes
	}
	return eps, s.Store.MonitorEpisodes(ctx, mediaID, ids, follow, replace)
}

// monitorsNew decides if an episode that just appeared in the metadata of a
// monitored series is monitored. latest is the highest season known so far.
func (s *Service) monitorsNew(m store.Media, e store.Episode, seasonMonitored bool, latest int) bool {
	switch {
	case e.Season <= 0:
		return false
	case seasonMonitored:
		return true
	case m.NewEpisodes == store.NewNone:
		return false
	case e.Season > latest:
		return true
	}
	// The metadata can be late, so an episode of the last weeks is new too.
	return m.NewEpisodes == store.NewEpisodes && e.Season == latest &&
		(e.AirDate == "" || e.AirDate >= s.Now().UTC().AddDate(0, 0, -30).Format("2006-01-02"))
}
