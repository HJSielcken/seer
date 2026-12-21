package release

import (
	"reflect"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
)

func TestParse(t *testing.T) {
	cases := []struct {
		name string
		want Info
	}{
		{"The.Matrix.1999.1080p.BluRay.x264-GROUP", Info{Title: "the matrix", Year: 1999, Resolution: "1080p", Source: "bluray", Codec: "x264"}},
		{"Blade Runner 2049 (2017) [2160p] [WEB-DL] [x265]", Info{Title: "blade runner 2049", Year: 2017, Resolution: "2160p", Source: "webdl", Codec: "x265"}},
		{"1917.2019.720p.WEBRip.x264", Info{Title: "1917", Year: 2019, Resolution: "720p", Source: "webrip", Codec: "x264"}},
		{"Breaking.Bad.S05E14.Ozymandias.720p.HDTV.x264", Info{Title: "breaking bad", Resolution: "720p", Source: "hdtv", Codec: "x264", Seasons: []int{5}, Episodes: []int{14}}},
		{"Severance S02E01E02 1080p ATVP WEB-DL DDP5.1 H.264", Info{Title: "severance", Resolution: "1080p", Source: "webdl", Codec: "x264", Seasons: []int{2}, Episodes: []int{1, 2}}},
		{"The Office (US) S03 1080p BluRay x265", Info{Title: "the office us", Resolution: "1080p", Source: "bluray", Codec: "x265", Seasons: []int{3}}},
		{"Friends Season 1-10 Complete 1080p", Info{Title: "friends", Resolution: "1080p", Seasons: []int{1}, Complete: true}},
		{"Dark S01-S03 1080p NF WEB-DL", Info{Title: "dark", Resolution: "1080p", Source: "webdl", Seasons: []int{1, 2, 3}}},
		{"Some.Movie.2023.HDCAM.x264", Info{Title: "some movie", Year: 2023, Codec: "x264", Cam: true}},
		{"Show.Name.3x07.HDTV", Info{Title: "show name", Source: "hdtv", Seasons: []int{3}, Episodes: []int{7}}},
	}
	for _, c := range cases {
		got := Parse(c.name)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("Parse(%q)\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

var profile = config.Profile{
	Resolutions: []string{"1080p", "2160p", "720p"}, MinSeeders: 2,
	MovieMinMB: 500, MovieMaxMB: 30000, EpisodeMinMB: 100, EpisodeMaxMB: 6000,
	BlockedWords: []string{"hdcam"},
}

func TestEvaluateMovie(t *testing.T) {
	tg := Target{Type: "movie", Titles: []string{"The Matrix"}, Year: 1999, IMDBID: "tt0133093"}
	good := Evaluate(Release{Title: "The.Matrix.1999.1080p.BluRay.x264", Size: 8 << 30, Seeders: 100}, tg, profile)
	uhd := Evaluate(Release{Title: "The.Matrix.1999.2160p.BluRay.x265", Size: 20 << 30, Seeders: 100}, tg, profile)
	if !good.Accepted() || !uhd.Accepted() {
		t.Fatalf("expected both accepted: %v %v", good.Rejected, uhd.Rejected)
	}
	if good.Score <= uhd.Score {
		t.Errorf("1080p should be preferred: %d vs %d", good.Score, uhd.Score)
	}
	for _, r := range []Release{
		{Title: "The.Matrix.Reloaded.2003.1080p.BluRay", Size: 8 << 30, Seeders: 100},
		{Title: "The.Matrix.1999.480p.DVDRip", Size: 1 << 30, Seeders: 100},
		{Title: "The.Matrix.1999.1080p.BluRay", Size: 100 << 20, Seeders: 100},
		{Title: "The.Matrix.1999.1080p.BluRay", Size: 8 << 30, Seeders: 0},
		{Title: "The.Matrix.1999.1080p.BluRay", Size: 8 << 30, Seeders: 50, IMDBID: "tt0234215"},
	} {
		if s := Evaluate(r, tg, profile); s.Accepted() {
			t.Errorf("%q (%d seeders, imdb %q) should be rejected", r.Title, r.Seeders, r.IMDBID)
		}
	}
	// IMDb match accepts a release whose name differs.
	yts := Evaluate(Release{Title: "Matrix (1999) [1080p]", IMDBID: "tt0133093", Resolution: "1080p", Size: 2 << 30, Seeders: 10}, tg, profile)
	if !yts.Accepted() {
		t.Errorf("imdb match should be accepted: %v", yts.Rejected)
	}
}

func TestEvaluateTV(t *testing.T) {
	ep := Target{Type: "tv", Titles: []string{"Breaking Bad"}, Season: 5, Episode: 14}
	pack := Target{Type: "tv", Titles: []string{"Breaking Bad"}, Season: 5}
	r := Release{Title: "Breaking.Bad.S05E14.1080p.WEB-DL", Size: 2 << 30, Seeders: 30}
	if s := Evaluate(r, ep, profile); !s.Accepted() {
		t.Errorf("episode should match: %v", s.Rejected)
	}
	if s := Evaluate(r, pack, profile); s.Accepted() {
		t.Error("episode should not satisfy a season pack")
	}
	p := Release{Title: "Breaking.Bad.S05.1080p.BluRay.x264", Size: 30 << 30, Seeders: 30}
	if s := Evaluate(p, pack, profile); !s.Accepted() {
		t.Errorf("pack should match: %v", s.Rejected)
	}
	if s := Evaluate(Release{Title: "Breaking.Bad.S04E14.1080p.WEB-DL", Size: 2 << 30, Seeders: 30}, ep, profile); s.Accepted() {
		t.Error("wrong season accepted")
	}
}
