package core

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/store"
)

const (
	problemsEvery = 5 * time.Minute
	// How long something has to be broken before anyone hears about it. Sites
	// are often away for a moment; what is in your own house isn't.
	problemAfter = 15 * time.Minute
	indexerAfter = time.Hour
	indexerFails = 3 // searches in a row, as an indexer isn't always asked
)

// probe is one thing that can break, as it is right now.
type probe struct {
	key, name string
	problem   string // "" when it works
	after     time.Duration
}

func (s *Service) watchOutages(ctx context.Context) {
	tick := time.NewTicker(problemsEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.checkOutages(ctx, s.probes(ctx))
		}
	}
}

// probes looks at everything seer depends on.
func (s *Service) probes(ctx context.Context) []probe {
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	why := func(err error) string {
		if err != nil {
			return err.Error()
		}
		return ""
	}
	_, err := s.Torrent().Torrents(cctx, "")
	out := []probe{{"qbittorrent", "qBittorrent", why(err), problemAfter}}
	if j := s.Jellyfin(); j.Configured() {
		_, err := j.Ping(cctx)
		out = append(out, probe{"jellyfin", "Jellyfin", why(err), problemAfter})
	}
	for _, ix := range s.IndexerHealth() {
		p := probe{key: "indexer:" + ix.Name, name: ix.Name, after: indexerAfter}
		if ix.Failures >= indexerFails {
			p.problem = ix.LastError
		} else if ix.Status != "ok" {
			// Not asked since seer started, or it failed only now.
			p.problem = unknownState
		}
		out = append(out, p)
	}
	st := s.Settings().Paths
	limit := s.minFree()
	for _, path := range slices.Compact([]string{st.MoviesLibrary, st.TVLibrary}) {
		if path == "" || limit == 0 {
			continue
		}
		p := probe{key: "disk:" + path, name: diskName + path, after: problemAfter}
		if free, _, err := s.DiskSpace(path); err != nil {
			p.problem = unknownState
		} else if free < limit {
			p.problem = fmt.Sprintf("%s free. Downloads wait until there is more than %s.", gigabytes(free), gigabytes(limit))
		}
		out = append(out, p)
	}
	return out
}

// unknownState stands for something that can't be told now: it changes nothing.
const unknownState = "?"

// checkOutages tells people once about what stays broken, and once when that
// works again. It is kept in the database, so a restart doesn't tell it twice.
func (s *Service) checkOutages(ctx context.Context, probes []probe) {
	known, err := s.Store.Outages(ctx)
	if err != nil {
		s.Log.Warn("problems", "err", err)
		return
	}
	now := s.Now().UTC()
	for _, p := range probes {
		was, broken := known[p.key]
		delete(known, p.key)
		switch {
		case p.problem == unknownState:
		case p.problem == "" && broken:
			_ = s.Store.DeleteOutage(ctx, p.key)
			s.Log.Info("works again", "what", p.name, "after", howLong(now.Sub(was.Since)))
			if was.Told {
				text := "It was down for " + howLong(now.Sub(was.Since)) + "."
				if strings.HasPrefix(p.name, diskName) {
					text = "Downloads go on."
				}
				s.event(ctx, EventSolved, store.Media{Title: p.name}, "Broken since "+was.Since.Format("2 January 15:04")+" UTC.", text)
			}
		case p.problem != "" && !broken:
			s.Log.Info("something doesn't work", "what", p.name, "err", p.problem)
			_ = s.Store.SaveOutage(ctx, store.Outage{Key: p.key, Name: p.name, Detail: p.problem, Since: now})
		case p.problem != "" && !was.Told && now.Sub(was.Since) >= p.after:
			was.Told, was.Detail = true, p.problem
			if err := s.Store.SaveOutage(ctx, was); err != nil {
				continue // rather later than every five minutes
			}
			s.Log.Warn("still broken", "what", p.name, "since", was.Since, "err", p.problem)
			// The reason in words, then what it really said.
			s.event(ctx, EventBroken, store.Media{Title: p.name}, p.problem, strings.TrimSpace(trouble(p.problem)+"\n"+p.problem))
		}
	}
	// No longer set up, so it can't be broken either.
	for key := range known {
		_ = s.Store.DeleteOutage(ctx, key)
	}
}
