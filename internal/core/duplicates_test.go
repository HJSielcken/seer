package core

import (
	"testing"

	"github.com/HJSielcken/seer/internal/release"
)

func TestSameTorrentOnTwoSites(t *testing.T) {
	got := dedupe([]release.Release{
		{Title: "Some Show S14 1080p WEB DL x265 HEVC-QxR", Indexer: "TPB", InfoHash: "AAA", InfoURL: "https://tpb.test/1", Seeders: 11},
		{Title: "Some Show S14 1080p WEB-DL x265 HE..", Indexer: "Lime", InfoHash: "aaa", InfoURL: "https://lime.test/1", Seeders: 31},
		{Title: "Some Show S14 1080p WEB-DL x265 HE..", Indexer: "Lime", InfoHash: "aaa", InfoURL: "https://lime.test/1", Seeders: 31}, // of another query
		{Title: "Some Show S14 1080p WEB DL x265 HEVC-QxR", Indexer: "1337x", Seeders: 11},
	})
	if len(got) != 2 {
		t.Fatalf("%d releases: %+v", len(got), got)
	}
	r := got[0]
	if r.Indexer != "Lime" || r.Seeders != 31 || r.Title != "Some Show S14 1080p WEB DL x265 HEVC-QxR" ||
		len(r.Also) != 1 || r.Also[0] != (release.Place{Indexer: "TPB", InfoURL: "https://tpb.test/1"}) {
		t.Errorf("joined: %+v", r)
	}
}
