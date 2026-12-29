package core

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

// setQuality gives episodes of season 1 a quality; 0 is the season itself.
func setQuality(t *testing.T, svc *Service, m store.Media, own map[int][]string) {
	t.Helper()
	ctx := context.Background()
	eps, _ := svc.Store.Episodes(ctx, m.ID)
	for ep, list := range own {
		err := svc.Store.SetSeasonResolutions(ctx, m.ID, 1, list)
		if ep > 0 {
			_ = svc.Store.SetSeasonResolutions(ctx, m.ID, 1, own[0])
			err = svc.Store.SetEpisodeResolutions(ctx, m.ID, eps[ep-1].ID, list)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestQualityFollows(t *testing.T) {
	svc, _ := newService(t, nil)
	ctx := context.Background()
	m := seedShow(t, svc, "2008-01-20", "2008-01-27")
	check := func(step string, episode int, want ...string) {
		t.Helper()
		if got := svc.target(m, 1, episode).Resolutions; !slices.Equal(got, want) {
			t.Errorf("%s: episode %d wants %v, not %v", step, episode, got, want)
		}
	}
	check("Settings", 1, "1080p", "720p")
	m.Resolutions = []string{"720p"}
	check("series", 1, "720p")
	setQuality(t, svc, m, map[int][]string{0: {"1080p"}, 2: {"2160p"}})
	check("season", 0, "1080p")
	check("season", 1, "1080p")
	check("episode", 2, "2160p")
	if got := svc.target(m, 2, 1).Resolutions; !slices.Equal(got, []string{"720p"}) {
		t.Errorf("another season wants %v", got)
	}
	// One that comes out later follows its season.
	if err := svc.Store.UpsertEpisode(ctx, &store.Episode{MediaID: m.ID, Season: 1, Episode: 3}); err != nil {
		t.Fatal(err)
	}
	check("new", 3, "1080p")
	setQuality(t, svc, m, map[int][]string{0: nil, 2: nil})
	check("back", 2, "720p")
}

func TestSearchWithQualityPerEpisode(t *testing.T) {
	const e1, e2, e2in4K, hdPack, pack4K = "Breaking.Bad.S01E01.1080p.WEB-DL", "Breaking.Bad.S01E02.1080p.WEB-DL", "Breaking.Bad.S01E02.2160p.WEB-DL.x265", "Breaking.Bad.S01.1080p.BluRay.x264", "Breaking.Bad.S01.2160p.BluRay.x265"
	for name, c := range map[string]struct {
		releases []string
		own      map[int][]string
		want     []string
	}{
		"season in 4K takes the 4K pack":            {[]string{hdPack, pack4K}, map[int][]string{0: {"2160p"}}, []string{pack4K}},
		"one episode in 4K, so one by one":          {[]string{hdPack, pack4K, e1, e2, e2in4K}, map[int][]string{2: {"2160p"}}, []string{e1, e2in4K}},
		"no pack that is wrong for an episode":      {[]string{hdPack, pack4K}, map[int][]string{2: {"2160p"}}, nil},
		"without episodes a pack good for all":      {[]string{hdPack, pack4K}, map[int][]string{2: {"2160p", "1080p"}}, []string{hdPack}},
		"double episode has to be good for both":    {[]string{"Breaking.Bad.S01E01E02.1080p.WEB-DL"}, map[int][]string{2: {"2160p"}}, nil},
		"double episode that is good for both":      {[]string{"Breaking.Bad.S01E01E02.1080p.WEB-DL"}, map[int][]string{2: {"1080p"}}, []string{"Breaking.Bad.S01E01E02.1080p.WEB-DL"}},
		"every episode the same, not as the season": {[]string{hdPack, pack4K}, map[int][]string{1: {"2160p"}, 2: {"2160p"}}, []string{pack4K}},
	} {
		t.Run(name, func(t *testing.T) {
			var rs []release.Release
			for _, r := range c.releases {
				rs = append(rs, rel(r, 6, 50))
			}
			svc, ft := newService(t, rs)
			change(t, svc, func(st *config.Settings) { st.Profile.EpisodeMaxHour = 0 })
			m := seedShow(t, svc, "2008-01-20", "2008-01-27")
			setQuality(t, svc, m, c.own)
			if err := svc.SearchMedia(context.Background(), m.ID); err != nil {
				t.Fatal(err)
			}
			var want []string
			for _, w := range c.want {
				want = append(want, "magnet:"+w)
			}
			slices.Sort(ft.added)
			slices.Sort(want)
			if !slices.Equal(ft.added, want) {
				t.Errorf("added %v, want %v", ft.added, want)
			}
		})
	}
}

func TestUpgradeWithQualityPerEpisode(t *testing.T) {
	const pack4K, e1in4K, e2in4K = "Breaking.Bad.S01.2160p.BluRay.x265-PACK", "Breaking.Bad.S01E01.2160p.BluRay.x265-NEW", "Breaking.Bad.S01E02.2160p.BluRay.x265-NEW"
	for name, c := range map[string]struct {
		own  map[int][]string
		want []string
	}{
		"nothing of its own":  {nil, nil},
		"one episode in 4K":   {map[int][]string{2: {"2160p"}}, []string{"magnet:" + e2in4K}},
		"the season in 4K":    {map[int][]string{0: {"2160p"}}, []string{"magnet:" + pack4K}},
		"all but one episode": {map[int][]string{0: {"2160p"}, 2: {"1080p"}}, []string{"magnet:" + e1in4K}},
	} {
		t.Run(name, func(t *testing.T) {
			svc, ft := newService(t, []release.Release{rel(pack4K, 12, 50), rel(e1in4K, 6, 50), rel(e2in4K, 6, 50)})
			_, lib := withLibrary(t, svc)
			ctx := context.Background()
			change(t, svc, func(st *config.Settings) {
				upgradesOn(st)
				st.Profile.TVResolutions, st.Profile.EpisodeMaxHour = nil, 0
			})
			m := seedShow(t, svc, "2008-01-20", "2008-01-27")
			own := ownDownload(t, svc, m.ID)
			for ep, name := range map[int]string{1: "Breaking.Bad.S01E01.1080p.BluRay.x264-OLD", 2: "Breaking.Bad.S01E02.1080p.BluRay.x264-OLD"} {
				sn := 1
				f := store.File{MediaID: m.ID, Season: &sn, Episode: &ep, Path: filepath.Join(lib, "Series", name+".mkv"), Release: name, DownloadID: own}
				write(t, f.Path, 100)
				_ = svc.Store.AddFile(ctx, &f)
				_ = svc.Store.SetEpisodeFile(ctx, m.ID, 1, ep, true)
			}
			setQuality(t, svc, m, c.own)
			svc.SearchUpgrades(ctx)
			if !slices.Equal(ft.added, c.want) {
				t.Errorf("added %v, want %v", ft.added, c.want)
			}
		})
	}
}
