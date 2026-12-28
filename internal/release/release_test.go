package release

import (
	"cmp"
	"reflect"
	"slices"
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
		{"Friends Season 1-10 Complete 1080p", Info{Title: "friends", Resolution: "1080p", Seasons: []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, Complete: true}},
		{"Dark S01-S03 1080p NF WEB-DL", Info{Title: "dark", Resolution: "1080p", Source: "webdl", Seasons: []int{1, 2, 3}}},
		{"Some.Movie.2023.HDCAM.x264", Info{Title: "some movie", Year: 2023, Codec: "x264", Cam: true}},
		{"Show.Name.3x07.HDTV", Info{Title: "show name", Source: "hdtv", Seasons: []int{3}, Episodes: []int{7}}},
	}
	for _, c := range cases {
		got := Parse(c.name)
		got.Group = "" // only for upgrades, see TestBetter
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("Parse(%q)\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

var profile = config.Profile{
	Resolutions: []string{"1080p", "2160p", "720p"}, MinSeeders: 2,
	MovieMinHour: 250, MovieMaxHour: 15000, EpisodeMinHour: 150, EpisodeMaxHour: 8000,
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

func TestLiveFindings(t *testing.T) {
	// EZTV maps Breaking Bad's IMDb id to "Breaking Brad": the title must still match.
	bb := Target{Type: "tv", Titles: []string{"Breaking Bad"}, IMDBID: "tt0903747", Season: 1, Episode: 1}
	if s := Evaluate(Release{Title: "Breaking Brad S01E01 1080p WEB-DL", IMDBID: "tt0903747", Size: 1 << 30, Seeders: 50}, bb, profile); s.Accepted() {
		t.Error("Breaking Brad accepted for Breaking Bad")
	}
	// Collections are not the movie.
	mx := Target{Type: "movie", Titles: []string{"The Matrix"}, Year: 1999, IMDBID: "tt0133093"}
	if s := Evaluate(Release{Title: "The Matrix 1-4 Pack 1999-2021 1080p BluRay", IMDBID: "tt0133093", Size: 9 << 30, Seeders: 50}, mx, profile); s.Accepted() {
		t.Error("collection accepted")
	}
	// Multi-season packs and oversized packs are rejected for a season.
	pack := Target{Type: "tv", Titles: []string{"Breaking Bad"}, Season: 1, Runtime: 7 * 48}
	if s := Evaluate(Release{Title: "Breaking.Bad.S01-S02-S03-S04-S05.1080p.BluRay", Size: 143 << 30, Seeders: 50}, pack, profile); s.Accepted() {
		t.Error("multi-season pack accepted")
	}
	if s := Evaluate(Release{Title: "Breaking.Bad.S01.2160p.REMUX", Size: 143 << 30, Seeders: 50}, pack, config.Profile{Resolutions: []string{"2160p"}, EpisodeMaxHour: 8000}); s.Accepted() {
		t.Error("oversized pack accepted")
	}
	if got := Parse("Breaking.Bad.S01-S02-S03-S04-S05.1080p").Seasons; !reflect.DeepEqual(got, []int{1, 2, 3, 4, 5}) {
		t.Errorf("season chain = %v", got)
	}
}

func TestTiny2160pRejected(t *testing.T) {
	p := config.Default().Profile
	tg := Target{Type: "movie", Titles: []string{"The Cat in the Hat"}, Year: 2026}
	fake := Evaluate(Release{Title: "The Cat In The Hat 2026 2160p WEB 5HDR1-4av10vb39", Size: 850 << 20, Seeders: 2}, tg, p)
	if fake.Accepted() {
		t.Fatalf("850 MB 2160p accepted: %+v", fake)
	}
	real := Evaluate(Release{Title: "The Cat In The Hat 2026 2160p WEB H265-SUPPLY", Size: 16 << 30, Seeders: 6}, tg, p)
	if !real.Accepted() {
		t.Fatalf("real 2160p rejected: %v", real.Rejected)
	}
}

func TestSizePerHour(t *testing.T) {
	p := config.Profile{Resolutions: []string{"1080p", "2160p"}, MovieMinHour: 1000, MovieMaxHour: 10000, EpisodeMinHour: 1000, EpisodeMaxHour: 4000}
	movie := func(minutes int) Target {
		return Target{Type: "movie", Titles: []string{"Heat"}, Year: 1995, Runtime: minutes}
	}
	tv := func(episode, minutes int) Target {
		return Target{Type: "tv", Titles: []string{"Lost"}, Season: 1, Episode: episode, Runtime: minutes}
	}
	for _, c := range []struct {
		name string
		mb   int64
		t    Target
		want bool
	}{
		{"Heat.1995.1080p.BluRay", 25000, movie(170), true},
		{"Heat.1995.1080p.BluRay", 25000, movie(90), false},
		{"Heat.1995.1080p.BluRay", 1700, movie(90), true},
		{"Heat.1995.1080p.BluRay", 1700, movie(170), false},
		{"Heat.1995.1080p.BluRay", 19000, movie(0), true}, // two hours
		{"Heat.1995.1080p.BluRay", 21000, movie(0), false},
		{"Heat.1995.2160p.WEB-DL", 2000, movie(120), false}, // too small for real 4K
		{"Lost.S01E02.1080p.WEB-DL", 3000, tv(2, 60), true},
		{"Lost.S01E02.1080p.WEB-DL", 3000, tv(2, 22), false},
		{"Lost.S01E02E03.1080p.WEB-DL", 6000, tv(2, 60), true},
		{"Lost.S01.1080p.WEB-DL", 30000, tv(0, 600), true},
		{"Lost.S01.1080p.WEB-DL", 30000, tv(0, 220), false},
		{"Lost.S01.1080p.WEB-DL", 30000, tv(0, 0), true}, // unknown season
		{"Lost.S01.1080p.WEB-DL", 500, tv(0, 0), false},
	} {
		if s := Evaluate(Release{Title: c.name, Size: c.mb << 20, Seeders: 9}, c.t, p); s.Accepted() != c.want {
			t.Errorf("%s, %d MB in %d minutes: rejected %v", c.name, c.mb, c.t.Runtime, s.Rejected)
		}
	}
}

func TestBlurayAndWebDLAreEqual(t *testing.T) {
	tg := Target{Type: "movie", Titles: []string{"Heat"}, Year: 1995}
	p := config.Profile{Resolutions: []string{"1080p", "720p"}, UpgradeUntil: "webdl"}
	score := func(name string) int { return Evaluate(Release{Title: name, Seeders: 9}, tg, p).Score }
	if a, b := score("Heat.1995.1080p.BluRay"), score("Heat.1995.1080p.WEB-DL"); a != b {
		t.Errorf("Blu-ray %d, WEB-DL %d", a, b)
	}
	disc, web := Parse("Heat.1995.720p.BluRay"), Parse("Heat.1995.720p.WEB-DL")
	for until, want := range map[string]bool{"any": false, "webdl": false, "bluray": true, "remux": false} {
		p.UpgradeUntil = until
		if got := Better(disc, web, tg, p); got != want {
			t.Errorf("until %s: Blu-ray replaces WEB-DL: %v", until, got)
		}
		if Better(web, disc, tg, p) {
			t.Errorf("until %s: WEB-DL replaces Blu-ray", until)
		}
	}
}

func TestNeverALowerResolution(t *testing.T) {
	p := config.Profile{Upgrades: true, UpgradeUntil: "remux"}
	for _, list := range [][]string{{"1080p", "2160p"}, {"720p", "1080p", "2160p"}, {"2160p", "720p", "1080p"}, {"2160p", "1080p", "720p"}} {
		tg := Target{Type: "movie", Resolutions: list}
		for _, from := range Resolutions {
			for _, to := range Resolutions {
				if Better(Info{Resolution: to, Source: "remux", Proper: true, Group: "G"}, Info{Resolution: from, Source: "hdtv", Group: "G"}, tg, p) && lower(to, from) {
					t.Errorf("list %v: %s replaces %s", list, to, from)
				}
			}
		}
	}
	tg := Target{Type: "movie", Resolutions: []string{"1080p", "2160p"}}
	if !GoodEnough(Info{Resolution: "2160p", Source: "webdl"}, tg, p) {
		t.Error("a higher resolution than asked for should be good enough")
	}
}

func TestSmallReleasesLosePoints(t *testing.T) {
	p := config.Default().Profile
	movie := Target{Type: "movie", Titles: []string{"Heat"}, Year: 1995, Runtime: 120}
	score := func(name string, mb int64, seeders int) int {
		return Evaluate(Release{Title: name, Size: mb << 20, Seeders: seeders}, movie, p).Score
	}
	base := score("Heat.1995.1080p.WEB-DL.x264", 8000, 9)
	for _, c := range []struct {
		name string
		mb   int64
		lost int
	}{
		{"Heat.1995.1080p.WEB-DL.x264", 30000, 0},
		{"Heat.1995.1080p.WEB-DL.x264", 4000, 100},
		{"Heat.1995.1080p.WEB-DL.x264", 1500, 163},
		{"Heat.1995.1080p.WEB-DL.x265", 4800, 0},
		{"Heat.1995.1080p.WEB-DL.x265", 2400, 100},
	} {
		if got := base - score(c.name, c.mb, 9); got != c.lost {
			t.Errorf("%s of %d MB loses %d, want %d", c.name, c.mb, got, c.lost)
		}
	}
	if score("Heat.1995.1080p.BluRay.x264", 1500, 500) >= base {
		t.Error("a tiny rip with many seeders beats a good release")
	}
	if score("Heat.1995.2160p.WEB-DL.x265", 3000, 1) <= base {
		t.Error("a small release in the first resolution should still win")
	}
	pack := Target{Type: "tv", Titles: []string{"Lost"}, Season: 1}
	r := Release{Title: "Lost.S01.1080p.WEB-DL", Size: 2 << 30, Seeders: 9}
	if s := Evaluate(r, pack, p); s.PerHour != 0 {
		t.Errorf("season of unknown length: %d MB per hour", s.PerHour)
	}
	pack.Runtime = 600
	if s := Evaluate(r, pack, p); s.PerHour != 204 {
		t.Errorf("season of 10 hours: %d MB per hour", s.PerHour)
	}
}

func TestSeasonNames(t *testing.T) {
	for name, want := range map[string][]int{
		"Breaking Bad Season 1-5 1080p BluRay":                    {1, 2, 3, 4, 5},
		"Breaking.Bad.Season.1.-.Season.3.1080p":                  {1, 2, 3},
		"Breaking Bad Seasons 1 to 5 1080p BluRay":                {1, 2, 3, 4, 5},
		"Breaking Bad Season 1 & 2 720p":                          {1, 2},
		"Breaking Bad Season 01 1080p":                            {1},
		"Breaking Bad Season 1 - 10bit 1080p":                     {1},
		"Breaking.Bad.Season.2.2009.1080p":                        {2},
		"Breaking Bad The Complete First Season 1080p BluRay":     {1},
		"Breaking.Bad.Complete.2nd.Season.1080p":                  {2},
		"Breaking Bad Season Three 1080p":                         {3},
		"Breaking Bad The Complete Season 4 1080p":                {4},
		"Breaking Bad S01-S05 1080p":                              {1, 2, 3, 4, 5},
		"Breaking Bad (2008) Season 1 S01 (1080p BluRay x265 GH)": {1},
	} {
		if in := Parse(name); in.Title != "breaking bad" || !slices.Equal(in.Seasons, want) || len(in.Episodes) > 0 {
			t.Errorf("%s: %q %v %v", name, in.Title, in.Seasons, in.Episodes)
		}
	}
}

func TestTitleSpellings(t *testing.T) {
	for title, names := range map[string][]string{
		"Law & Order: Special Victims Unit": {"Law & Order Special Victims Unit S16 1080p", "Law.and.Order.Special.Victims.Unit.S16.1080p", "Law Order Special Victims Unit S16 1080p"},
		"Pokémon":                           {"Pokemon.S16.1080p", "Pokémon S16 1080p"},
		"Grey’s Anatomy":                    {"Greys.Anatomy.S16.1080p", "Grey's Anatomy S16 1080p"},
	} {
		for _, n := range names {
			if !titleMatches(Parse(n).Title, []string{title}) {
				t.Errorf("%s is not %s", n, title)
			}
		}
	}
	if got := Fold("Žižek Łódź Čapek Свой"); got != "Zizek Lodz Capek Свой" {
		t.Errorf("Fold = %q", got)
	}
}

func TestAltTitles(t *testing.T) {
	p := config.Default().Profile
	movie := Target{Type: "movie", Titles: []string{"Live Die Repeat"}, AltTitles: []string{"Edge of Tomorrow"}, Year: 2014, IMDBID: "tt1"}
	show := Target{Type: "tv", Titles: []string{"Law & Order: Special Victims Unit"}, AltTitles: []string{"Law and Order SVU", "SVU"}, Year: 1999, Season: 14}
	for _, c := range []struct {
		name   string
		r      Release
		t      Target
		reason string // "" when neither the title nor the year is a problem
	}{
		{"alternative with year", Release{Title: "Edge.of.Tomorrow.2014.1080p.BluRay"}, movie, ""},
		{"alternative with another year", Release{Title: "Edge.of.Tomorrow.2003.1080p.BluRay"}, movie, "title does not match"},
		{"alternative without year", Release{Title: "Edge.of.Tomorrow.1080p.BluRay"}, movie, "title does not match"},
		{"title without year", Release{Title: "Live.Die.Repeat.1080p.BluRay"}, movie, "no year in name"},
		{"title without year, same IMDb id", Release{Title: "Live.Die.Repeat.1080p.BluRay", IMDBID: "tt1"}, movie, ""},
		{"series of several words", Release{Title: "Law.and.Order.SVU.S14.1080p.WEB"}, show, ""},
		{"with & and season", Release{Title: "Law & Order SVU Season 14 1080p WEB"}, show, ""},
		{"series of one word", Release{Title: "SVU.S14.1080p.WEB"}, show, "title does not match"},
		{"series of one word with year", Release{Title: "SVU.1999.S14.1080p.WEB"}, show, ""},
	} {
		got := ""
		for _, why := range Evaluate(c.r, c.t, p).Rejected {
			switch why {
			case "title does not match", "no year in name":
				got = cmp.Or(got, why)
			}
		}
		if got != c.reason {
			t.Errorf("%s: %q, want %q", c.name, got, c.reason)
		}
	}
}
