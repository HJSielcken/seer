package release

import (
	"strings"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
)

func TestLanguages(t *testing.T) {
	cases := []struct {
		name, langs   string
		multi, dubbed bool
	}{
		{"Dune.2021.1080p.BluRay.x264-GRP", "", false, false},
		{"Dune.2021.German.DL.1080p.BluRay.x264-GRP", "de", true, false},
		{"Dune.2021.GERMAN.DUBBED.1080p.WEB-DL.x264", "de", false, true},
		{"Dune.2021.MULTi.1080p.WEB.H264", "", true, false},
		{"Dune.2021.TRUEFRENCH.1080p.BluRay", "fr", false, false},
		{"Dune (2021) 1080p BluRay ITA ENG x264", "it,en", false, false},
		{"Dune.2021.1080p.WEB-DL.Hindi.Dubbed", "hi", false, true},
		{"Dune.2021.1080p.WEB-DL.Dual.Audio.Hin.Eng", "hi,en", true, false},
		// Languages of the subtitles say nothing about the sound.
		{"Dune.2021.1080p.WEBRip.ENG.SUBS", "", false, false},
		{"Dune.2021.1080p.BluRay.x264.Sub.ITA.ENG", "", false, false},
		{"Dune.2021.1080p.WEB-DL.Multi-Sub", "", false, false},
		{"Portrait.of.a.Lady.on.Fire.2019.VOSTFR.1080p.BluRay", "", false, false},
		// Nor do titles, of films and of episodes.
		{"The.Italian.Job.2003.1080p.BluRay.x264", "", false, false},
		{"Mr.Robot.S01E03.The.French.Teacher.1080p.WEB-DL", "", false, false},
		{"Dark.S01E01.GERMAN.DL.1080p.WEB.x264-GRP", "de", true, false},
		{"Dark.S01.1080p.NF.WEB-DL.DDP5.1.x264", "", false, false},
		{"Dune.2021.1080p.BluRay.x264-FiN", "", false, false},
	}
	for _, c := range cases {
		in := Parse(c.name)
		if got := strings.Join(in.Languages, ","); got != c.langs || in.Multi != c.multi || in.Dubbed != c.dubbed {
			t.Errorf("%s: %q multi=%v dubbed=%v", c.name, got, in.Multi, in.Dubbed)
		}
	}
}

func TestLanguageAccepted(t *testing.T) {
	p := config.Default().Profile
	cases := []struct {
		name, original, want string
	}{
		{"Dune.2021.1080p.BluRay", "en", ""},
		{"Dune.2021.German.1080p.BluRay", "en", "dubbed in German"},
		{"Dune.2021.German.1080p.BluRay", "de", ""},
		{"Dune.2021.German.1080p.BluRay", "", "in German"},
		{"Dune.2021.German.DL.1080p.BluRay", "en", ""},
		{"Dune.2021.ITA.ENG.1080p.BluRay", "ja", ""},
		{"Dune.2021.ITA.SPA.1080p.BluRay", "ja", "dubbed in Italian and Spanish"},
		{"Dune.2021.Chinese.1080p.BluRay", "cn", ""},
	}
	for _, c := range cases {
		sc := Evaluate(Release{Title: c.name, Size: 8 << 30, Seeders: 9}, Target{Type: "movie", Titles: []string{"Dune"}, Year: 2021, OriginalLanguage: c.original}, p)
		if got := strings.Join(sc.Rejected, "; "); got != c.want {
			t.Errorf("%s (%s): %q", c.name, c.original, got)
		}
	}
	p.Languages = nil // every language
	if sc := Evaluate(Release{Title: cases[1].name, Size: 8 << 30, Seeders: 9}, Target{Type: "movie", Titles: []string{"Dune"}}, p); !sc.Accepted() {
		t.Error(sc.Rejected)
	}
}

func TestBetter(t *testing.T) {
	p := config.Profile{Resolutions: []string{"2160p", "1080p", "720p"}, UpgradeUntil: "bluray"}
	cases := []struct {
		have, offer string
		want        bool
	}{
		{"M.2020.720p.WEB-DL", "M.2020.1080p.WEBRip", true},
		{"M.2020.1080p.WEBRip", "M.2020.1080p.WEB-DL", true},
		{"M.2020.1080p.WEB-DL", "M.2020.1080p.WEBRip", false},
		{"M.2020.1080p.WEB-DL", "M.2020.1080p.WEB-DL", false},
		{"M.2020.1080p.BluRay", "M.2020.2160p.WEB-DL", true},
		{"M.2020.2160p.WEB-DL", "M.2020.1080p.BluRay", false},
		{"M.2020.2160p.WEB-DL", "M.2020.2160p.BluRay", true},
		{"M.2020.2160p.BluRay", "M.2020.2160p.Remux", false}, // good enough
		{"M.2020.480p.DVDRip", "M.2020.720p.HDTV", true},
		{"M.2020.480p.DVDRip", "M.2020.576p.BluRay", false}, // not allowed
		{"M.2020.DVDRip", "M.2020.1080p.BluRay", false},     // quality not known
		{"M.2020.1080p.WEB.x264-GRP", "M.2020.REPACK.1080p.WEB.x264-GRP", true},
		{"M.2020.1080p.WEB.x264-GRP", "M.2020.REPACK.1080p.WEB.x264-OTHER", false},
		{"M.2020.REPACK.1080p.WEB.x264-GRP", "M.2020.1080p.WEB.x264-GRP", false},
	}
	tg := Target{Type: "movie"}
	for _, c := range cases {
		have, offer := Parse(c.have), Parse(c.offer)
		if got := Better(offer, have, tg, p); got != c.want {
			t.Errorf("%s over %s: %v", c.offer, c.have, got)
		}
		if Better(offer, have, tg, p) && Better(have, offer, tg, p) {
			t.Errorf("%s and %s are better than each other", c.offer, c.have)
		}
	}
	// A title that is only wanted in 1080p doesn't lose its 2160p.
	if Better(Parse("M.2020.1080p.BluRay"), Parse("M.2020.2160p.WEB-DL"), Target{Type: "movie", Resolutions: []string{"1080p"}}, p) {
		t.Error("replaced by a lower resolution")
	}
}
