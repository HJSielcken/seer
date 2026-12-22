package subs

import (
	"slices"
	"strconv"
	"testing"
)

func releases(names ...string) []Subtitle {
	var out []Subtitle
	for i, n := range names {
		out = append(out, Subtitle{ID: strconv.Itoa(i + 1), Release: n})
	}
	return out
}

func ids(list []Subtitle) []int64 {
	var out []int64
	for _, s := range list {
		id, _ := strconv.ParseInt(s.ID, 10, 64)
		out = append(out, id)
	}
	return out
}

func TestWeights(t *testing.T) {
	for _, c := range []struct {
		weights map[string]int
		top     int
	}{{episodeWeights, maxEpisodeScore}, {movieWeights, maxMovieScore}} {
		sum := 0
		for k, w := range c.weights {
			if k != "hash" {
				sum += w
			}
		}
		if sum != c.top || c.weights["hash"] != c.top-1 {
			t.Errorf("sum %d, top %d, hash %d", sum, c.top, c.weights["hash"])
		}
	}
}

func TestDescribe(t *testing.T) {
	for _, c := range []struct{ name, kind, want string }{
		{"Ugly.Betty.S01E07.1080p.AMZN.WEB-DL.DDP5.1.H.264-NTb", "source", "web"},
		{"Ugly.Betty.S01E07.1080p.AMZN.WEB-DL.DDP5.1.H.264-NTb", "group", "ntb"},
		{"Ugly.Betty.S01E07.1080p.AMZN.WEB-DL.DDP5.1.H.264-NTb", "service", "amazon"},
		{"Ugly.Betty.S01E07.1080p.AMZN.WEB-DL.DDP5.1.H.264-NTb", "audio", "eac3"},
		{"Ugly.Betty.S01E07.1080p.AMZN.WEB-DL.DDP5.1.H.264-NTb", "codec", "h264"},
		{"Ugly.Betty.S01E07.1080p.WEBRip.x265-ION265[rartv].mkv", "group", "ion265"},
		{"Ugly.Betty.S01E07.DVDRip.XviD-TOPAZ", "source", "dvd"},
		{"Godzilla.Minus.One.2023.2160p.4K.BluRay.x265.10bit.AAC5.1-[YTS.MX].mp4", "group", "yts"},
		{"Godzilla.Minus.One.2023.2160p.4K.BluRay.x265.10bit.AAC5.1-[YTS.MX].mp4", "resolution", "2160p"},
		{"Godzilla Minus One (2023) [1080p] [BluRay] [YTS.MX]", "group", "yts"},
		{"Movie.2020.1080p.WEB-DL", "group", ""},
		{"Movie.2020.1080p.Blu-Ray", "group", ""},
		{"Spider-Man", "group", ""},
		{"Uncut.Gems.2019.1080p.WEB.x264-GRP", "edition", ""},
		{"Dune.1984.Extended.1080p.BluRay.x264-GRP", "edition", "extended"},
		{"Charlottes.Web.2006.DVDRip", "source", "dvd"},
		{"Movie_2020_720p_HDTV_x264-GRP", "source", "tv"},
	} {
		got := describe(c.name)[c.kind]
		if c.want == "" && len(got) > 0 || c.want != "" && !slices.Equal(got, []string{c.want}) {
			t.Errorf("%s: %s = %v, want %q", c.name, c.kind, got, c.want)
		}
	}
}

func TestRankMovie(t *testing.T) {
	v := Video{Names: []string{"", "Godzilla.Minus.One.2023.2160p.BluRay.x265-GRP.mp4"}}
	cands := releases(
		"Godzilla.Minus.One.2023.1080p.WEB-DL.x264-AAA",
		"Godzilla.Minus.One.2023.1080p.BluRay.x264-AAA",
		"Godzilla.Minus.One.2023.2160p.BluRay.x265-BBB",
		"Godzilla.Minus.One.2023.2160p.BluRay.x265-GRP",
		"Godzilla.Minus.One.2023.2160p.BluRay.x265-GRP",
		"Godzilla.Minus.One.2023.1080p.BluRay.x264-CCC",
	)
	cands[0].Rating, cands[0].Votes = 10, 20 // a better rating never beats a better match
	cands[4].MachineMade = true
	cands[5].Rating = 8
	got := Rank(cands, v)
	if want := []int64{4, 3, 6, 2, 1, 5}; !slices.Equal(ids(got), want) {
		t.Fatalf("order = %v, want %v", ids(got), want)
	}
	if got[0].Score < 99 || got[4].Score >= got[3].Score {
		t.Fatalf("scores: %+v", got)
	}
}

func TestPickMinimum(t *testing.T) {
	web := Video{Names: []string{"Ugly.Betty.S01E07.1080p.AMZN.WEBRip.DDP5.1.x264-NTb"}, Episode: true}
	if s := Pick(releases("Ugly.Betty.S01E07.DVDRip.XviD-TOPAZ"), web); len(s) != 0 {
		t.Errorf("a DVD subtitle was picked for a web release: %+v", s)
	}
	if s := Pick(releases("Ugly.Betty.S01E07.DVDRip.XviD-TOPAZ", "Ugly.Betty.S01E07.WEB-DL"), web); len(s) != 1 || s[0].ID != "2" {
		t.Errorf("picked %+v", s)
	}
	movie := Video{Names: []string{"Dune.2021.1080p.BluRay.x264-GRP"}}
	if s := Pick(releases("Dune.2021.Extended.1080p.WEB.x264"), movie); len(s) != 0 {
		t.Error("another edition from another source was picked")
	}
	if s := Pick(releases("Dune.2021.1080p.AMZN.WEBRip.x264-AAA"), movie); len(s) != 0 {
		t.Errorf("a web subtitle was picked for a BluRay: %+v", s)
	}
	if s := Pick(releases("Dune.2021.720p.BluRay"), movie); len(s) != 1 {
		t.Error("the same source was not picked")
	}
	if s := Pick(nil, movie); len(s) != 0 {
		t.Error("picked from nothing")
	}
}

func TestRankHash(t *testing.T) {
	episode := Video{Names: []string{"Show.S01E01.1080p.WEB.h264-GRP"}, Episode: true}
	cands := releases("Show.S01E01.720p.WEB", "Show.S01E01.1080p.WEB.h264-GRP", "Show.S01E01.DVDRip")
	cands[0].HashMatch, cands[2].HashMatch = true, true
	got := Rank(cands, episode)
	if want := []int64{1, 2, 3}; !slices.Equal(ids(got), want) {
		t.Fatalf("order = %v, want %v", ids(got), want)
	}
	if !got[0].HashMatch || got[0].Score != 100 || got[2].HashMatch || got[2].Score >= MinEpisodeScore {
		t.Fatalf("%+v", got)
	}
	episode.Special = true
	if got := Rank(cands[2:], episode); !got[0].HashMatch {
		t.Fatal("the hash of a special should count")
	}
}
