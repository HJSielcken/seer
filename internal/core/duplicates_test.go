package core

import (
	"context"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/indexer"
	"github.com/HJSielcken/seer/internal/release"
)

func TestLooksSame(t *testing.T) {
	rel := func(title string, gb float64) release.Release {
		return release.Release{Title: title, Size: int64(gb * (1 << 30))}
	}
	cut := rel("Law & Order Special Victims Unit (1999) Season 14 S14 (1080p AMZN WEB-DL x265 HE..", 29.68)
	whole := rel("Law Order Special Victims Unit 1999 Season 14 S14 1080p AMZN WEB DL x265 HEVC 10bit EAC3 5 1 ImE-QxR", 29.7)
	for _, c := range []struct {
		name string
		a, b release.Release
		want bool
	}{
		{"cut off name", cut, whole, true},
		{"the other way round", whole, cut, true},
		{"another size", cut, rel(whole.Title, 31.2), false},
		{"no size", cut, rel(whole.Title, 0), false},
		{"another season", rel("Law & Order Special Victims Unit (1999) Season 13 S13 (1080p AMZN WEB-DL x265 HE..", 29.7), whole, false},
		{"another group", rel("Dune.2021.1080p.WEB.x265-AAA", 4), rel("Dune.2021.1080p.WEB.x265-BBB", 4), false},
		{"longer but not cut off", rel("Dune 2021 1080p", 4), rel("Dune 2021 1080p WEB", 4), false},
	} {
		if got := looksSame(c.a, c.b); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestSameTorrentOnTwoSites(t *testing.T) {
	const page, other = "https://x.test/1", "https://x.test/2"
	rs := func() []release.Release {
		return []release.Release{
			{Title: "Some Show S14 1080p WEB-DL x265 HE..", Indexer: "Lime", InfoHash: "aaa", InfoURL: "https://lime.test/1", Size: 9 << 30, Seeders: 31},
			{Title: "Some Show S14 1080p WEB DL x265 HEVC-QxR", Indexer: "fake", PageURL: page, InfoURL: page, Size: 9 << 30, Seeders: 11},
			{Title: "Some Show S14 720p WEB DL x265 HEVC-QxR", Indexer: "fake", PageURL: other, Size: 4 << 30, Seeders: 11},
		}
	}
	for _, c := range []struct {
		name, hash string
		want       int
	}{{"same hash", "aaa", 2}, {"another hash", "bbb", 3}, {"page down", "", 3}} {
		p := &pagedIndexer{hashes: map[string]string{}}
		if c.hash != "" {
			p.hashes[page] = c.hash
		}
		s, _ := newService(t, nil)
		s.NewIndexers = func(config.Settings) []indexer.Indexer { return []indexer.Indexer{p} }
		if err := s.Load(context.Background()); err != nil {
			t.Fatal(err)
		}
		var scored []release.Scored
		for _, r := range rs() {
			scored = append(scored, release.Scored{Release: r})
		}
		got := s.lookUpTwins(context.Background(), scored)
		if got == nil {
			got = rs()
		}
		got = dedupe(got)
		if len(got) != c.want {
			t.Errorf("%s: %d releases: %+v", c.name, len(got), got)
		}
		if len(p.read) != 1 || p.read[0] != page {
			t.Errorf("%s: read %v", c.name, p.read)
		}
		if c.hash == "aaa" {
			r := got[0]
			if r.Indexer != "Lime" || r.Seeders != 31 || len(r.Also) != 1 || r.Also[0] != (release.Place{Indexer: "fake", InfoURL: page}) || r.Title != "Some Show S14 1080p WEB DL x265 HEVC-QxR" {
				t.Errorf("merged: %+v", r)
			}
		}
	}
}
