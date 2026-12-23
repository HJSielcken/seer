package core

import (
	"slices"
	"strings"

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
		if cut(keep.Title) && !cut(other.Title) {
			keep.Title = other.Title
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

// cut tells whether a site cut a name off ("Some Name 1080p WEB-DL x265 HE..").
func cut(title string) bool {
	return strings.HasSuffix(title, "..") || strings.HasSuffix(title, "…")
}
