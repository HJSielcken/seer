package core

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

const (
	maxUpgrades        = 2                  // downloads that replace files at once
	maxUpgradeSearches = 10                 // titles searched in one round
	upgradeEvery       = 3 * 24 * time.Hour // for one title
)

// SearchUpgrades looks for better releases of files that aren't as good as
// the profile asks for. It takes a few titles each round and leaves the rest
// for the next; what is missing goes first.
func (s *Service) SearchUpgrades(ctx context.Context) {
	if !s.Settings().Profile.Upgrades {
		return
	}
	due, err := s.Store.UpgradesDue(ctx, s.Now().Add(-upgradeEvery))
	if err != nil {
		s.Log.Error("list upgrades", "err", err)
		return
	}
	searched := 0
	for _, m := range due {
		if ctx.Err() != nil || searched >= maxUpgradeSearches || s.upgradeSlots(ctx) == 0 {
			return
		}
		s.searchMu.Lock()
		asked, err := s.upgradeMedia(ctx, m, nil)
		s.searchMu.Unlock()
		if err != nil {
			s.Log.Warn("upgrade search failed", "media", m.Title, "err", err)
		}
		if asked {
			searched++
		}
		if err := s.Store.TouchUpgrade(ctx, m.ID, s.Now()); err != nil {
			return
		}
	}
}

// pickedNew has a title upgraded from its first download on, when upgrades are
// on by then. Titles that already have files are only upgraded when somebody
// picks them in Settings.
func (s *Service) pickedNew(ctx context.Context, m store.Media) {
	if !s.Settings().Profile.Upgrades || m.Upgrades || m.HasFile {
		return
	}
	files, err := s.Store.Files(ctx, m.ID)
	if err == nil && len(files) == 0 {
		err = s.Store.SetUpgrades(ctx, []int64{m.ID}, true)
	}
	if err != nil {
		s.Log.Warn("upgrades of a new title", "media", m.Title, "err", err)
	}
}

// Upgradable is a title of which files aren't as good as its quality asks for.
type Upgradable struct {
	ID         int64  `json:"id"`
	Type       string `json:"type"`
	Title      string `json:"title"`
	Year       int    `json:"year"`
	PosterPath string `json:"posterPath"`
	On         bool   `json:"on"` // its files may be replaced
	// Resolution and Source are what the file of a movie is now.
	Resolution string `json:"resolution"`
	Source     string `json:"source"`
	Episodes   int    `json:"episodes"` // of a series, that could be better
	// What seer looks for. Without a source any will do.
	WantResolution string `json:"wantResolution"`
	WantSource     string `json:"wantSource"`
}

// Upgradables lists the titles that upgrades can do something for, by title:
// those with auto-download on and files seer may replace.
func (s *Service) Upgradables(ctx context.Context) ([]Upgradable, error) {
	media, err := s.Store.ListMedia(ctx)
	if err != nil {
		return nil, err
	}
	p := s.Settings().Profile
	out := []Upgradable{}
	for _, m := range media {
		if !m.Monitored {
			continue
		}
		files, err := s.filesOnDisk(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		t := s.target(m, 0, 0)
		u := Upgradable{ID: m.ID, Type: m.Type, Title: m.Title, Year: m.Year, PosterPath: m.PosterPath, On: m.Upgrades}
		u.WantResolution, u.WantSource = release.Wanted(t, p)
		if m.Type == "movie" {
			if len(files) != 1 || files[0].Found {
				continue
			}
			have := fileQuality(files[0])
			if release.GoodEnough(have, t, p) {
				continue
			}
			u.Resolution, u.Source = have.Resolution, have.Source
		} else {
			eps, err := s.Store.Episodes(ctx, m.ID)
			if err != nil {
				return nil, err
			}
			seasons, _ := s.upgradableEpisodes(files, eps, nil)
			for _, items := range seasons {
				for _, it := range items {
					if !release.GoodEnough(it.have, t, p) {
						u.Episodes += len(it.episodes)
					}
				}
			}
			if u.Episodes == 0 {
				continue
			}
		}
		out = append(out, u)
	}
	slices.SortFunc(out, func(a, b Upgradable) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)), a.Year-b.Year, cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

// filesOnDisk are the files of a title that are still there.
func (s *Service) filesOnDisk(ctx context.Context, mediaID int64) ([]store.File, error) {
	files, err := s.Store.Files(ctx, mediaID)
	return slices.DeleteFunc(files, func(f store.File) bool { _, err := os.Stat(f.Path); return err != nil }), err
}

// upgradeSlots is how many more upgrades may download now.
func (s *Service) upgradeSlots(ctx context.Context) int {
	dls, err := s.Store.Downloads(ctx, 0, activeStatuses...)
	if err != nil {
		return 0
	}
	n := maxUpgrades
	for _, d := range dls {
		if d.Upgrade {
			n--
		}
	}
	return max(n, 0)
}

// upgradable is a file with what is known of its quality.
type upgradable struct {
	episodes []int
	have     release.Info
}

// fileQuality reads the quality of a file from the release it came from, or
// else from its name.
func fileQuality(f store.File) release.Info {
	in := release.Parse(f.Release)
	if in.Resolution == "" || in.Source == "" {
		name := release.Parse(trimExt(filepath.Base(f.Path)))
		if in.Resolution == "" {
			in.Resolution = name.Resolution
		}
		if in.Source == "" {
			in.Source = name.Source
		}
		in.Proper = in.Proper || name.Proper
	}
	if in.Resolution == "" {
		in.Resolution = f.Resolution
	}
	return in
}

// upgradeMedia grabs better releases for the files of a title: from the ones
// found, or without those from what the indexers have. It reports whether the
// indexers were asked. The caller holds searchMu.
func (s *Service) upgradeMedia(ctx context.Context, m store.Media, found []release.Release) (asked bool, err error) {
	p := s.Settings().Profile
	slots := s.upgradeSlots(ctx)
	if !p.Upgrades || !m.Upgrades || !m.Monitored || slots == 0 || s.checkSpace(ctx, m.Type, 0) != nil {
		return false, nil
	}
	files, err := s.filesOnDisk(ctx, m.ID)
	if err != nil || len(files) == 0 {
		return false, err
	}
	active, err := s.Store.Downloads(ctx, m.ID, activeStatuses...)
	if err != nil {
		return false, err
	}
	m = s.withDetails(ctx, m)
	releases := func(season int) []release.Release {
		if found != nil {
			return found
		}
		asked = true
		rs, _ := s.SearchReleases(ctx, s.query(m, season, 0))
		return rs
	}
	if m.Type == "movie" {
		// With several files someone keeps more versions on purpose.
		if len(files) != 1 || files[0].Found || len(active) > 0 {
			return false, nil
		}
		have, t := fileQuality(files[0]), s.target(m, 0, 0)
		if found == nil && release.GoodEnough(have, t, p) {
			return false, nil
		}
		if best := s.bestUpgrade(ctx, releases(0), m.ID, t, nil, have); best != nil {
			_, err = s.grab(ctx, m, best.Release, best.Score, best.Info.Resolution, nil, nil, true)
		}
		return asked, ignoreFull(err)
	}

	eps, err := s.Store.Episodes(ctx, m.ID)
	if err != nil {
		return false, err
	}
	seasons, whole := s.upgradableEpisodes(files, eps, active)
	order := make([]int, 0, len(seasons))
	for sn := range seasons {
		order = append(order, sn)
	}
	slices.Sort(order)
	for _, sn := range order {
		items := seasons[sn]
		pack := s.target(m, sn, 0)
		if found == nil && !slices.ContainsFunc(items, func(u upgradable) bool { return !release.GoodEnough(u.have, pack, p) }) {
			continue
		}
		rs := releases(sn)
		season := sn
		if whole[sn] {
			var have []release.Info
			var all []int
			for _, u := range items {
				have, all = append(have, u.have), append(all, u.episodes...)
			}
			if best := s.bestUpgrade(ctx, rs, m.ID, pack, nil, have...); best != nil {
				if _, err := s.grab(ctx, m, best.Release, best.Score, best.Info.Resolution, &season, all, true); err != nil {
					return asked, ignoreFull(err)
				}
				if slots--; slots == 0 {
					return asked, nil
				}
				continue
			}
		}
		for _, u := range items {
			best := s.bestUpgrade(ctx, rs, m.ID, s.target(m, sn, u.episodes[0]), u.episodes, u.have)
			if best == nil {
				continue
			}
			if _, err := s.grab(ctx, m, best.Release, best.Score, best.Info.Resolution, &season, u.episodes, true); err != nil {
				return asked, ignoreFull(err)
			}
			if slots--; slots == 0 {
				return asked, nil
			}
		}
	}
	return asked, nil
}

// ignoreFull drops a SpaceError: a better version can wait for a next round.
func ignoreFull(err error) error {
	var full *SpaceError
	if errors.As(err, &full) {
		return nil
	}
	return err
}

// upgradableEpisodes lists by season the files that may be replaced: each the
// only one of its episodes, not just known from Jellyfin, all of them monitored and none on its way. whole
// tells for which seasons those are all episodes, and all have aired.
func (s *Service) upgradableEpisodes(files []store.File, eps []store.Episode, active []store.Download) (map[int][]upgradable, map[int]bool) {
	known, usable := map[EpisodeKey]bool{}, map[EpisodeKey]bool{}
	today := s.Now().UTC().Format("2006-01-02")
	whole, total := map[int]bool{}, map[int]int{}
	for _, e := range eps {
		k := EpisodeKey{e.Season, e.Episode}
		known[k], usable[k] = true, e.Monitored && e.Season > 0
		total[e.Season]++
		if _, seen := whole[e.Season]; !seen {
			whole[e.Season] = true
		}
		whole[e.Season] = whole[e.Season] && e.AirDate != "" && e.AirDate <= today
	}
	for _, d := range active {
		for _, ep := range d.Episodes {
			if d.Season != nil {
				usable[EpisodeKey{*d.Season, ep}] = false
			}
		}
	}
	held := map[EpisodeKey]int{}
	for _, f := range files {
		for _, k := range fileEpisodes(f, known) {
			held[k]++
		}
	}
	out, count := map[int][]upgradable{}, map[int]int{}
	for _, f := range files {
		keys := fileEpisodes(f, known)
		if f.Found || len(keys) == 0 || slices.ContainsFunc(keys, func(k EpisodeKey) bool { return !usable[k] || held[k] != 1 }) {
			continue
		}
		u := upgradable{have: fileQuality(f)}
		for _, k := range keys {
			u.episodes = append(u.episodes, k.Episode)
		}
		out[keys[0].Season] = append(out[keys[0].Season], u)
		count[keys[0].Season] += len(keys)
	}
	for sn := range whole {
		whole[sn] = whole[sn] && count[sn] == total[sn]
	}
	return out, whole
}

// bestUpgrade picks the best accepted release that is clearly better than
// every one of these files, or nil. One that was downloaded before isn't tried
// again. With episodes it has to have exactly those.
func (s *Service) bestUpgrade(ctx context.Context, rs []release.Release, mediaID int64, t release.Target, episodes []int, have ...release.Info) *release.Scored {
	p := s.Settings().Profile
	var best *release.Scored
	for _, sc := range s.evaluate(ctx, rs, mediaID, t) {
		if !sc.Accepted() {
			break
		}
		if t.Episode > 0 && !slices.Equal(sc.Info.Episodes, episodes) ||
			slices.ContainsFunc(have, func(h release.Info) bool { return !release.Better(sc.Info, h, t, p) }) {
			continue
		}
		if sc.InfoHash == "" {
			r, err := s.resolve(ctx, sc.Release)
			if err != nil {
				s.Log.Warn("release page", "indexer", sc.Indexer, "release", sc.Title, "err", err)
				continue
			}
			// The hash can turn out to be a blocked one.
			if sc.Release = r; !s.evaluate(ctx, []release.Release{r}, mediaID, t)[0].Accepted() {
				continue
			}
		}
		if had, err := s.Store.HasDownload(ctx, strings.ToLower(sc.InfoHash)); err != nil || had {
			continue
		}
		if best == nil || release.Quality(sc.Info, t, p) > release.Quality(best.Info, t, p) {
			best = &sc
		}
	}
	return best
}

// replaceFiles removes the files that an upgrade took the place of. The new
// ones, with the episodes in them, are in the library by then. Subtitles that
// seer didn't download itself move along, as someone may have put them there.
func (s *Service) replaceFiles(ctx context.Context, d store.Download, before []store.File, eps []store.Episode, added map[string][]EpisodeKey) {
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	known := map[EpisodeKey]bool{}
	for _, e := range eps {
		known[EpisodeKey{e.Season, e.Episode}] = true
	}
	for _, old := range before {
		if _, same := added[old.Path]; same || old.DownloadID != nil && *old.DownloadID == d.ID {
			continue
		}
		dst := ""
		if d.Season == nil {
			for p := range added {
				dst = p
			}
		} else {
			keys := fileEpisodes(old, known)
			for p, has := range added {
				if len(keys) > 0 && !slices.ContainsFunc(keys, func(k EpisodeKey) bool { return !slices.Contains(has, k) }) {
					dst = p
				}
			}
		}
		if dst == "" {
			continue
		}
		if _, err := os.Stat(dst); err != nil {
			s.Log.Warn("upgrade: the new file is not there, keeping the old one", "file", old.Path, "err", err)
			continue
		}
		f := ManagedFile{ID: old.ID, Path: old.Path}
		if trimExt(old.Path) != trimExt(dst) {
			if !s.moveSubtitles(ctx, old, dst) {
				continue
			}
			f.Extras = extrasOf(old.Path)
		}
		if err := s.deleteFile(f); err != nil {
			s.Log.Warn("upgrade: the old file stays", "file", old.Path, "err", err)
			continue
		}
		if err := s.Store.DeleteFile(ctx, old.ID); err != nil {
			s.Log.Warn("upgrade", "file", old.Path, "err", err)
		}
		s.Log.Info("replaced file", "old", old.Path, "new", dst)
		if dir := filepath.Dir(old.Path); dir != filepath.Dir(dst) {
			s.cleanFolder(dir)
			go s.jellyfinChanged([]string{dir})
		}
	}
}

// moveSubtitles gives the subtitles that seer didn't download the name of the
// new file. It reports whether they are all safe.
func (s *Service) moveSubtitles(ctx context.Context, old store.File, dst string) bool {
	base := trimExt(old.Path)
	for _, it := range s.FileSubtitles(ctx, old) {
		if it.Loose || it.Source == SubEmbedded || it.Downloaded {
			continue
		}
		c, ok := findSidecar(old, it.Key)
		if !ok {
			continue
		}
		data, err := os.ReadFile(c.path)
		if o, oerr := s.Store.SubtitleOriginal(ctx, old.ID, originalKey(old, c.path, c.Lang)); oerr == nil {
			if o.Source == SubEmbedded {
				continue // made from the old video
			}
			data, err = o.Data, nil // from before it was cleaned
		}
		to := trimExt(dst) + strings.TrimPrefix(c.path, base)
		if _, serr := os.Lstat(to); serr == nil {
			to = freeSubtitlePath(store.File{Path: dst}, "Kept", c.Lang)
			if c.Lang == "" {
				to = trimExt(dst) + ".Kept.srt"
			}
		}
		if err == nil {
			err = writeFileAtomic(to, data)
		}
		if err != nil {
			s.Log.Warn("upgrade: could not keep a subtitle, so the old file stays", "file", c.path, "err", err)
			return false
		}
	}
	return true
}
