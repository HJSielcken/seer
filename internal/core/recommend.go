package core

import (
	"context"
	"sort"
	"sync"

	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/tmdb"
)

const (
	recommendSeeds = 10 // titles the recommendations are based on
	recommendMin   = 6  // with fewer than this, trending titles take their place
	recommendMax   = 24
)

type titleKey struct {
	typ string
	id  int64
}

// Recommend suggests titles that are not in the library yet, based on what
// the user requested last and then on the newest titles in the library. What
// the user hid is neither suggested nor what suggestions are based on.
// typ is "movie", "tv" or "" for both. personal is false when there was too
// little to go on, and the titles are this week's trending ones.
func (s *Service) Recommend(ctx context.Context, userID, typ string) (rs []tmdb.Result, personal bool, err error) {
	library, err := s.Store.ListMedia(ctx)
	if err != nil {
		return nil, false, err
	}
	requests, err := s.Store.Requests(ctx, userID, "", 0)
	if err != nil {
		return nil, false, err
	}

	hidden, err := s.Store.HiddenTitles(ctx, userID)
	if err != nil {
		return nil, false, err
	}

	skip := map[titleKey]bool{} // in the library, asked for before, or hidden
	byID := map[int64]titleKey{}
	for _, m := range library {
		byID[m.ID] = titleKey{m.Type, m.TMDBID}
		skip[byID[m.ID]] = true
	}
	var seeds []titleKey
	seeded := map[titleKey]bool{} // or not to be a seed
	for _, h := range hidden {
		k := titleKey{h.Type, h.TMDBID}
		skip[k], seeded[k] = true, true
	}
	seed := func(k titleKey) {
		if len(seeds) < recommendSeeds && !seeded[k] && (typ == "" || k.typ == typ) {
			seeded[k] = true
			seeds = append(seeds, k)
		}
	}
	for _, r := range requests {
		if r.Removed != nil {
			skip[titleKey{r.Removed.Type, r.Removed.TMDBID}] = true
		} else if k, ok := byID[r.MediaID]; ok && (r.Status == store.RequestApproved || r.Status == store.RequestPending) {
			seed(k)
		}
	}
	for _, m := range library {
		seed(byID[m.ID])
	}

	client := s.TMDB()
	lists := make([][]tmdb.Result, len(seeds))
	var wg sync.WaitGroup
	for i, k := range seeds {
		wg.Go(func() {
			// A title TMDB can't answer for only leaves its own list out.
			lists[i], _ = client.Recommendations(ctx, k.typ, k.id)
		})
	}
	wg.Wait()
	if rs = rankRecommendations(lists, skip); len(rs) >= recommendMin {
		return rs, true, nil
	}

	list := "trending"
	switch typ {
	case "movie":
		list = "trending-movies"
	case "tv":
		list = "trending-tv"
	}
	trending, _, err := client.List(ctx, list, 1)
	if err != nil {
		return nil, false, err
	}
	return rankRecommendations([][]tmdb.Result{trending}, skip), false, nil
}

// rankRecommendations merges the lists: titles in several of them come
// first, then those high in their own list.
func rankRecommendations(lists [][]tmdb.Result, skip map[titleKey]bool) []tmdb.Result {
	out := []tmdb.Result{}
	score := map[titleKey]float64{}
	for _, list := range lists {
		for place, r := range list {
			k := titleKey{r.Type, r.TMDBID}
			if skip[k] || r.PosterPath == "" {
				continue
			}
			if _, ok := score[k]; !ok {
				out = append(out, r)
			}
			score[k] += 1 / float64(place+5)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return score[titleKey{out[i].Type, out[i].TMDBID}] > score[titleKey{out[j].Type, out[j].TMDBID}]
	})
	return out[:min(len(out), recommendMax)]
}
