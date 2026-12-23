package core

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/release"
)

// dedupe makes one release of those with the same info hash. It keeps the one
// with the most seeders and remembers the other sites.
func dedupe(rs []release.Release) []release.Release {
	byKey := map[string]int{}
	var out []release.Release
	for _, r := range rs {
		key := strings.ToLower(r.InfoHash)
		if key == "" {
			key = r.Indexer + "|" + r.Title
		}
		i, ok := byKey[key]
		if !ok {
			byKey[key] = len(out)
			out = append(out, r)
			continue
		}
		keep, other := out[i], r
		if r.Seeders > keep.Seeders {
			keep, other = r, keep
		}
		if _, cut := uncut(keep.Title); cut {
			if _, too := uncut(other.Title); !too {
				keep.Title = other.Title
			}
		}
		keep.Also = also(keep, other)
		out[i] = keep
	}
	return out
}

// also lists the sites of both releases, without the one keep is from.
func also(keep, other release.Release) []release.Place {
	var out []release.Place
	places := append(slices.Clone(keep.Also), release.Place{Indexer: other.Indexer, InfoURL: other.InfoURL})
	for _, p := range append(places, other.Also...) {
		if p.Indexer != keep.Indexer && !slices.ContainsFunc(out, func(o release.Place) bool { return o.Indexer == p.Indexer }) {
			out = append(out, p)
		}
	}
	return out
}

const (
	maxTwins    = 6
	twinTimeout = 15 * time.Second
)

// lookUpTwins gets the info hash of releases without one that look the same as
// a release of another site. Only the hash tells for sure that they are the same
// torrent. Each takes a page of the site, so it is for the best few, and what
// isn't there in time stays apart. It returns nil when it found nothing.
func (s *Service) lookUpTwins(ctx context.Context, scored []release.Scored) []release.Release {
	rs := make([]release.Release, len(scored))
	for i, sc := range scored {
		rs[i] = sc.Release
	}
	var twins []int
	for i, r := range rs {
		if len(twins) < maxTwins && r.InfoHash == "" && r.PageURL != "" &&
			slices.ContainsFunc(rs, func(o release.Release) bool { return o.Indexer != r.Indexer && looksSame(r, o) }) {
			twins = append(twins, i)
		}
	}
	if len(twins) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, twinTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for _, i := range twins {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := s.resolve(ctx, rs[i])
			if err != nil {
				s.Log.Debug("same release on another site", "indexer", rs[i].Indexer, "release", rs[i].Title, "err", err)
				return
			}
			rs[i] = r
		}()
	}
	wg.Wait()
	if !slices.ContainsFunc(twins, func(i int) bool { return rs[i].InfoHash != "" }) {
		return nil
	}
	return rs
}

// looksSame tells whether two releases may be the same torrent: the same words
// in the name, which some sites cut off, and the same size as far as sites
// show it (often with one decimal).
func looksSame(a, b release.Release) bool {
	small, big := min(a.Size, b.Size), max(a.Size, b.Size)
	unit := int64(1 << 20)
	if big >= 1<<30 {
		unit = 1 << 30
	}
	if small <= 0 || big-small > unit/10 {
		return false
	}
	x, xCut := uncut(a.Title)
	y, yCut := uncut(b.Title)
	switch {
	case x == "" || y == "":
		return false
	case xCut && yCut:
		return strings.HasPrefix(x, y) || strings.HasPrefix(y, x)
	case xCut:
		return strings.HasPrefix(y, x)
	case yCut:
		return strings.HasPrefix(x, y)
	}
	return x == y
}

// uncut is a release name as only its letters and digits, without "and", and
// whether the site cut it off ("Some Name 1080p WEB-DL x265 HE..").
func uncut(title string) (string, bool) {
	t := strings.TrimSpace(title)
	cut := strings.HasSuffix(t, "..") || strings.HasSuffix(t, "…")
	words := slices.DeleteFunc(strings.Fields(release.Normalize(t)), func(w string) bool { return w == "and" })
	return strings.Join(words, ""), cut
}
