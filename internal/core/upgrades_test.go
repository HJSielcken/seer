package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/indexer"
	"github.com/HJSielcken/seer/internal/qbit"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

func change(t *testing.T, svc *Service, f func(*config.Settings)) {
	t.Helper()
	st := svc.Settings()
	f(&st)
	if err := svc.SaveSettings(context.Background(), st); err != nil {
		t.Fatal(err)
	}
}

func upgradesOn(st *config.Settings) {
	st.Profile.Upgrades, st.Profile.UpgradeUntil = true, "bluray"
	st.Profile.Resolutions = []string{"1080p", "720p"}
	st.Subtitles.Enabled = false
}

// ownDownload is a download that seer picked by itself, for files that may be
// upgraded.
func ownDownload(t *testing.T, svc *Service, mediaID int64) *int64 {
	t.Helper()
	d := store.Download{MediaID: mediaID, Title: "own", InfoHash: "own", Status: store.DownloadImported, Upgradable: true}
	if err := svc.Store.AddDownload(context.Background(), &d); err != nil {
		t.Fatal(err)
	}
	return &d.ID
}

// movieWithFile is a monitored movie that is in the library.
func movieWithFile(t *testing.T, svc *Service, lib, rel string) (store.Media, store.File) {
	t.Helper()
	ctx := context.Background()
	m := store.Media{Type: "movie", TMDBID: 438631, Title: "Dune", Year: 2021, ReleaseDate: "2021-09-15", Monitored: true}
	if err := svc.Store.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	f := store.File{MediaID: m.ID, Path: filepath.Join(lib, "Movies", "Dune (2021)", rel+".mkv"), Release: rel, DownloadID: ownDownload(t, svc, m.ID)}
	write(t, f.Path, 1000)
	if err := svc.Store.AddFile(ctx, &f); err != nil {
		t.Fatal(err)
	}
	if err := svc.Store.SetMediaFile(ctx, m.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	return m, f
}

func TestUpgradeMovie(t *testing.T) {
	const old, better = "Dune.2021.720p.WEBRip.x264-OLD", "Dune.2021.1080p.BluRay.x264-NEW"
	svc, ft := newService(t, []release.Release{rel(better, 9, 80), rel("Dune.2021.1080p.WEB-DL.x264-GRP", 9, 900)})
	dl, lib := withLibrary(t, svc)
	ctx := context.Background()
	m, f := movieWithFile(t, svc, lib, old)
	base := trimExt(f.Path)
	write(t, base+".nl.srt", 12)
	write(t, base+".nfo", 1)

	// Off unless someone turns it on.
	svc.SearchUpgrades(ctx)
	if len(ft.added) != 0 {
		t.Fatalf("added %v", ft.added)
	}
	change(t, svc, upgradesOn)
	svc.SearchUpgrades(ctx)
	if len(ft.added) != 1 || ft.added[0] != "magnet:"+better {
		t.Fatalf("added %v", ft.added)
	}
	dls, _ := svc.Store.Downloads(ctx, m.ID)
	if !dls[0].Upgrade {
		t.Fatalf("%+v", dls[0])
	}

	// The old file stays until the new one is in the library.
	content := filepath.Join(dl, better)
	ft.torrents = []qbit.Torrent{{Hash: dls[0].InfoHash, State: "uploading", Progress: 1, ContentPath: content}}
	if err := svc.PollDownloads(ctx); err != nil {
		t.Fatal(err)
	}
	if !exists(f.Path) {
		t.Fatal("the old file is gone before the new one is there")
	}
	d, _ := svc.Store.Download(ctx, dls[0].ID)
	d.StrikeCheckedAt = nil
	_ = svc.Store.UpdateDownload(ctx, &d)
	write(t, filepath.Join(content, better+".mkv"), 2000)
	if err := svc.PollDownloads(ctx); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(filepath.Dir(f.Path), better)
	if exists(f.Path) || exists(base+".nfo") || exists(base+".nl.srt") || !exists(dst+".mkv") || !exists(dst+".nl.srt") {
		left, _ := os.ReadDir(filepath.Dir(f.Path))
		t.Fatalf("left: %v", left)
	}
	files, _ := svc.Store.Files(ctx, m.ID)
	if len(files) != 1 || files[0].Release != better {
		t.Fatalf("files %+v", files)
	}
	ev, _ := svc.Store.Events(ctx, m.ID, 10, 0, EventUpgraded)
	if len(ev) != 1 {
		t.Fatalf("events %+v", ev)
	}

	// Good enough now, so nothing more happens.
	_ = svc.Store.TouchUpgrade(ctx, m.ID, svc.Now().Add(-10*upgradeEvery))
	svc.SearchUpgrades(ctx)
	if len(ft.added) != 1 {
		t.Fatalf("added %v", ft.added)
	}
}

func TestFailedUpgradeKeepsFile(t *testing.T) {
	const better = "Dune.2021.1080p.BluRay.x264-NEW"
	svc, ft := newService(t, []release.Release{rel(better, 9, 80)})
	_, lib := withLibrary(t, svc)
	ctx := context.Background()
	change(t, svc, upgradesOn)
	m, f := movieWithFile(t, svc, lib, "Dune.2021.720p.WEBRip.x264-OLD")
	svc.SearchUpgrades(ctx)
	dls, _ := svc.Store.Downloads(ctx, m.ID)
	if len(dls) != 2 {
		t.Fatal(dls)
	}
	ft.torrents = []qbit.Torrent{{Hash: dls[0].InfoHash, State: "error"}}
	_ = svc.PollDownloads(ctx)
	if now, _ := svc.Store.Media(ctx, m.ID); !now.HasFile || !exists(f.Path) {
		t.Fatal("the file is gone")
	}
	// The same release isn't tried again.
	_ = svc.Store.TouchUpgrade(ctx, m.ID, svc.Now().Add(-10*upgradeEvery))
	svc.SearchUpgrades(ctx)
	if len(ft.added) != 1 {
		t.Fatalf("added %v", ft.added)
	}
}

func TestUpgradeRespectsTitle(t *testing.T) {
	svc, ft := newService(t, []release.Release{rel("Dune.2021.1080p.BluRay.x264-NEW", 9, 80)})
	_, lib := withLibrary(t, svc)
	ctx := context.Background()
	change(t, svc, upgradesOn)
	m, _ := movieWithFile(t, svc, lib, "Dune.2021.720p.BluRay.x264-OLD")
	_ = svc.Store.SetResolutions(ctx, m.ID, []string{"720p"}) // that is what was asked for
	svc.SearchUpgrades(ctx)
	_ = svc.Store.SetResolutions(ctx, m.ID, nil)
	_ = svc.Store.SetMonitored(ctx, m.ID, false)
	svc.SearchUpgrades(ctx)
	if len(ft.added) != 0 {
		t.Fatalf("added %v", ft.added)
	}
}

func TestUpgradeNeverDowngrades(t *testing.T) {
	rs := []release.Release{rel("Dune.2021.1080p.BluRay.x264-NEW", 9, 80)}
	svc, ft := newService(t, rs)
	_, lib := withLibrary(t, svc)
	ctx := context.Background()
	change(t, svc, func(st *config.Settings) { upgradesOn(st); st.Profile.Resolutions = []string{"2160p", "1080p"} })
	m, _ := movieWithFile(t, svc, lib, "Dune.2021.2160p.WEB-DL.x265-OLD")
	_ = svc.Store.SetResolutions(ctx, m.ID, []string{"1080p", "2160p"}) // as an import from Radarr has it
	svc.SearchUpgrades(ctx)
	if err := svc.useFeed(ctx, m.ID, rs); err != nil {
		t.Fatal(err)
	}
	if len(ft.added) != 0 {
		t.Fatalf("added %v", ft.added)
	}
}

// Files from before, and those of a download that somebody picked, stay as
// they are, for a search and for what is new at the indexers alike.
func TestUpgradeOnlyOwnDownloads(t *testing.T) {
	rs := []release.Release{rel("Dune.2021.1080p.BluRay.x264-NEW", 9, 80)}
	svc, ft := newService(t, rs)
	_, lib := withLibrary(t, svc)
	ctx := context.Background()
	change(t, svc, upgradesOn)
	m, f := movieWithFile(t, svc, lib, "Dune.2021.720p.WEBRip.x264-OLD")
	picked := store.Download{MediaID: m.ID, Title: "picked", InfoHash: "picked", Status: store.DownloadImported}
	if err := svc.Store.AddDownload(ctx, &picked); err != nil {
		t.Fatal(err)
	}
	own := f.DownloadID
	for _, from := range []*int64{nil, &picked.ID, own} {
		f.DownloadID = from
		_ = svc.Store.AddFile(ctx, &f)
		svc.SearchUpgrades(ctx)
		if from != own {
			if err := svc.useFeed(ctx, m.ID, rs); err != nil {
				t.Fatal(err)
			}
		}
		if (len(ft.added) == 1) != (from == own) {
			t.Fatalf("from %v: added %v", from, ft.added)
		}
	}
	// What replaces it may be replaced too, until it is good enough.
	if dls, _ := svc.Store.Downloads(ctx, m.ID, store.DownloadDownloading); len(dls) != 1 || !dls[0].Upgradable {
		t.Fatalf("%+v", dls)
	}
}

// What a title has of its own goes before Settings: on also replaces files
// from before.
func TestUpgradesOfOneTitle(t *testing.T) {
	for _, c := range []struct {
		settings, own bool
		title         string
		want          int
	}{{false, false, "on", 1}, {true, false, "on", 1}, {true, true, "off", 0}, {false, true, "", 0}, {true, true, "", 1}} {
		rs := []release.Release{rel("Dune.2021.1080p.BluRay.x264-NEW", 9, 80)}
		svc, ft := newService(t, rs)
		_, lib := withLibrary(t, svc)
		ctx := context.Background()
		change(t, svc, func(st *config.Settings) { upgradesOn(st); st.Profile.Upgrades = c.settings })
		m, f := movieWithFile(t, svc, lib, "Dune.2021.720p.WEBRip.x264-OLD")
		if !c.own {
			f.DownloadID = nil
			_ = svc.Store.AddFile(ctx, &f)
		}
		_ = svc.Store.SetUpgrades(ctx, m.ID, c.title)
		svc.SearchUpgrades(ctx)
		if c.want == 0 {
			_ = svc.useFeed(ctx, m.ID, rs)
		}
		if len(ft.added) != c.want {
			t.Errorf("%+v: added %v", c, ft.added)
		}
	}
}

// An episode of a series from before that seer gets now may be upgraded, and
// the ones that were there may not.
func TestUpgradeNewEpisodeOfOldSeries(t *testing.T) {
	svc, ft := newService(t, []release.Release{rel("Breaking.Bad.S01E01.1080p.BluRay-NEW", 1, 50), rel("Breaking.Bad.S01E02.1080p.BluRay-NEW", 1, 50), rel("Breaking.Bad.S01.1080p.BluRay-PACK", 4, 50)})
	_, lib := withLibrary(t, svc)
	ctx := context.Background()
	change(t, svc, func(st *config.Settings) { upgradesOn(st); st.Profile.TVResolutions = nil })
	m := seedShow(t, svc, "2008-01-20", "2008-01-27")
	for ep, from := range map[int]*int64{1: nil, 2: ownDownload(t, svc, m.ID)} {
		sn, e := 1, ep
		f := store.File{MediaID: m.ID, Season: &sn, Episode: &e, Path: filepath.Join(lib, "Series", epLabelName(ep)+".mkv"), Release: epLabelName(ep), DownloadID: from}
		write(t, f.Path, 100)
		_ = svc.Store.AddFile(ctx, &f)
		_ = svc.Store.SetEpisodeFile(ctx, m.ID, 1, ep, true)
	}
	svc.SearchUpgrades(ctx)
	if len(ft.added) != 1 || ft.added[0] != "magnet:Breaking.Bad.S01E02.1080p.BluRay-NEW" {
		t.Fatalf("added %v", ft.added)
	}
}

func TestWhichDownloadsAreUpgradable(t *testing.T) {
	for _, c := range []struct{ on, picked, want bool }{{true, false, true}, {false, false, false}, {true, true, false}} {
		r := rel("Dune.2021.720p.WEBRip.x264-GRP", 9, 80)
		svc, _ := newService(t, []release.Release{r})
		withLibrary(t, svc)
		ctx := context.Background()
		change(t, svc, func(st *config.Settings) { upgradesOn(st); st.Profile.Upgrades = c.on })
		m := store.Media{Type: "movie", TMDBID: 438631, Title: "Dune", Year: 2021, ReleaseDate: "2021-09-15", Monitored: true}
		_ = svc.Store.UpsertMedia(ctx, &m)
		var err error
		if c.picked {
			_, err = svc.GrabRelease(ctx, m.ID, r, 0, 0, false)
		} else {
			err = svc.SearchMedia(ctx, m.ID)
		}
		dls, _ := svc.Store.Downloads(ctx, m.ID)
		if err != nil || len(dls) != 1 || dls[0].Upgradable != c.want {
			t.Errorf("%+v: %+v, %v", c, dls, err)
		}
	}
}

func TestUpgradeEpisodesIsLimited(t *testing.T) {
	var rs []release.Release
	for _, ep := range []string{"E01", "E02", "E03", "E04"} {
		rs = append(rs, rel("Breaking.Bad.S01"+ep+".1080p.BluRay-NEW", 1, 50))
	}
	svc, ft := newService(t, rs)
	dl, lib := withLibrary(t, svc)
	ctx := context.Background()
	change(t, svc, func(st *config.Settings) { upgradesOn(st); st.Profile.TVResolutions = nil })
	m := seedShow(t, svc, "2008-01-20", "2008-01-27", "2008-02-10", "2008-02-17")
	own := ownDownload(t, svc, m.ID)
	paths := map[int]string{}
	for ep := 1; ep <= 4; ep++ {
		sn, e := 1, ep
		name := epLabelName(ep)
		f := store.File{MediaID: m.ID, Season: &sn, Episode: &e, Path: filepath.Join(lib, "Series", "Breaking Bad", "Season 1", name+".mkv"), Release: name, DownloadID: own}
		write(t, f.Path, 100)
		_ = svc.Store.AddFile(ctx, &f)
		_ = svc.Store.SetEpisodeFile(ctx, m.ID, 1, ep, true)
		paths[ep] = f.Path
	}
	svc.SearchUpgrades(ctx)
	if len(ft.added) != maxUpgrades {
		t.Fatalf("added %v", ft.added)
	}
	// One of them comes in: only that episode's file makes way.
	dls, _ := svc.Store.Downloads(ctx, m.ID)
	d := dls[0] // the newest
	src := filepath.Join(dl, d.Title+".mkv")
	write(t, src, 300)
	ft.torrents = []qbit.Torrent{{Hash: d.InfoHash, State: "uploading", Progress: 1, ContentPath: src}}
	if err := svc.PollDownloads(ctx); err != nil {
		t.Fatal(err)
	}
	d, _ = svc.Store.Download(ctx, d.ID)
	if d.Status != store.DownloadImported {
		t.Fatalf("%+v", d)
	}
	for ep, p := range paths {
		if exists(p) == (ep == d.Episodes[0]) {
			t.Errorf("episode %d: old file there: %v", ep, exists(p))
		}
	}
}

func TestUpgradeWholeSeason(t *testing.T) {
	svc, ft := newService(t, []release.Release{rel("Breaking.Bad.S01.1080p.BluRay.x264-PACK", 4, 50)})
	_, lib := withLibrary(t, svc)
	ctx := context.Background()
	change(t, svc, func(st *config.Settings) { upgradesOn(st); st.Profile.TVResolutions = nil })
	m := seedShow(t, svc, "2008-01-20", "2008-01-27")
	own := ownDownload(t, svc, m.ID)
	for ep := 1; ep <= 2; ep++ {
		if ep == 2 {
			// With an episode missing, the pack isn't an upgrade of the season.
			svc.SearchUpgrades(ctx)
			if len(ft.added) != 0 {
				t.Fatalf("added %v", ft.added)
			}
			_ = svc.Store.TouchUpgrade(ctx, m.ID, svc.Now().Add(-10*upgradeEvery))
		}
		sn, e := 1, ep
		f := store.File{MediaID: m.ID, Season: &sn, Episode: &e, Path: filepath.Join(lib, "Series", epLabelName(ep)+".mkv"), Release: epLabelName(ep), DownloadID: own}
		write(t, f.Path, 100)
		_ = svc.Store.AddFile(ctx, &f)
		_ = svc.Store.SetEpisodeFile(ctx, m.ID, 1, ep, true)
	}
	svc.SearchUpgrades(ctx)
	if len(ft.added) != 1 {
		t.Fatalf("added %v", ft.added)
	}
	dls, _ := svc.Store.Downloads(ctx, m.ID)
	if len(dls[0].Episodes) != 2 {
		t.Fatalf("%+v", dls[0])
	}
}

func epLabelName(ep int) string {
	return "Breaking.Bad.S01E0" + string(rune('0'+ep)) + ".720p.HDTV.x264-OLD"
}

// feedIndexer has a list of what is new, and counts what it is asked.
type feedIndexer struct {
	fakeIndexer
	latest         []release.Release
	asked, searchs int
}

func (f *feedIndexer) Latest(context.Context) ([]release.Release, error) {
	f.asked++
	return f.latest, nil
}
func (f *feedIndexer) Search(ctx context.Context, q indexer.Query) ([]release.Release, error) {
	f.searchs++
	return f.fakeIndexer.Search(ctx, q)
}

func TestFeed(t *testing.T) {
	svc, ft := newService(t, nil)
	ctx := context.Background()
	fi := &feedIndexer{latest: []release.Release{
		rel("Dune.2021.German.1080p.BluRay.x264-GER", 9, 99),
		rel("Dune.2021.1080p.BluRay.x264-GRP", 9, 80),
		rel("Breaking.Bad.S01E02.1080p.WEB.x264-GRP", 1, 80),
		rel("Something.Else.2021.1080p.BluRay.x264-GRP", 9, 80),
	}}
	svc.NewIndexers = func(config.Settings) []indexer.Indexer { return []indexer.Indexer{fi, &fakeIndexer{}} }
	change(t, svc, func(*config.Settings) {})
	m := store.Media{Type: "movie", TMDBID: 438631, Title: "Dune", Year: 2021, ReleaseDate: "2021-09-15", Monitored: true, OriginalLanguage: "en"}
	_ = svc.Store.UpsertMedia(ctx, &m)
	seedShow(t, svc, "2008-01-20", "2008-01-27", "2030-01-01")
	svc.PollFeeds(ctx)
	if fi.asked != 1 || fi.searchs != 0 {
		t.Fatalf("asked %d times, searched %d times", fi.asked, fi.searchs)
	}
	if len(ft.added) != 2 {
		t.Fatalf("added %v", ft.added)
	}
	for _, want := range []string{"magnet:Dune.2021.1080p.BluRay.x264-GRP", "magnet:Breaking.Bad.S01E02.1080p.WEB.x264-GRP"} {
		if ft.added[0] != want && ft.added[1] != want {
			t.Errorf("%s is not in %v", want, ft.added)
		}
	}
	svc.PollFeeds(ctx) // both are on their way
	if len(ft.added) != 2 {
		t.Fatalf("added %v", ft.added)
	}
}

func TestDiskSpace(t *testing.T) {
	svc, ft := newService(t, []release.Release{rel("Dune.2021.1080p.BluRay.x264-GRP", 9, 80)})
	withLibrary(t, svc)
	ctx := context.Background()
	free := uint64(18) << 30 // 10 stay free, so 9 doesn't fit
	svc.DiskSpace = func(string) (uint64, uint64, error) { return free, 1 << 40, nil }
	m := store.Media{Type: "movie", TMDBID: 438631, Title: "Dune", Year: 2021, ReleaseDate: "2021-09-15", Monitored: true}
	_ = svc.Store.UpsertMedia(ctx, &m)
	for range 2 {
		if err := svc.SearchMedia(ctx, m.ID); err != nil {
			t.Fatal(err)
		}
	}
	if len(ft.added) != 0 {
		t.Fatalf("added %v", ft.added)
	}
	if ev, _ := svc.Store.Events(ctx, m.ID, 10, 0, EventWaiting); len(ev) != 1 {
		t.Fatalf("events %+v", ev)
	}
	svc.spaceFreed(ctx)
	if len(svc.queue) != 0 {
		t.Fatal("searches without space")
	}
	free = 20 << 30
	svc.spaceFreed(ctx)
	svc.spaceFreed(ctx)
	if len(svc.queue) != 1 {
		t.Fatalf("%d searches queued", len(svc.queue))
	}
	_ = svc.SearchMedia(ctx, <-svc.queue)
	if len(ft.added) != 1 {
		t.Fatalf("added %v", ft.added)
	}
	// What is still to come counts too, also for a release picked by hand.
	other := store.Media{Type: "movie", TMDBID: 2, Title: "Heat", Year: 1995}
	_ = svc.Store.UpsertMedia(ctx, &other)
	if _, err := svc.GrabRelease(ctx, other.ID, rel("Heat.1995.1080p.BluRay", 5, 9), 0, 0, false); err == nil {
		t.Fatal("two downloads for the space of one")
	}
	change(t, svc, func(st *config.Settings) { st.Import.MinFreeGB = 0 })
	if _, err := svc.GrabRelease(ctx, other.ID, rel("Heat.1995.1080p.BluRay", 5, 9), 0, 0, false); err != nil {
		t.Fatal(err)
	}
}
