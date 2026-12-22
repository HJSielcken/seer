package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/HJSielcken/seer/internal/subs"
)

// Step is one check of a settings test.
type Step struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok, warn, fail
	Detail string `json:"detail"`
}

type steps []Step

func (s *steps) ok(name, detail string, a ...any) {
	*s = append(*s, Step{name, "ok", fmt.Sprintf(detail, a...)})
}
func (s *steps) warn(name, detail string, a ...any) {
	*s = append(*s, Step{name, "warn", fmt.Sprintf(detail, a...)})
}
func (s *steps) fail(name, detail string, a ...any) {
	*s = append(*s, Step{name, "fail", fmt.Sprintf(detail, a...)})
}

// Diagnose runs the checks behind a settings section's Test button.
func (s *Service) Diagnose(ctx context.Context, section string) ([]Step, error) {
	var out steps
	switch section {
	case "tmdb":
		s.diagTMDB(ctx, &out)
	case "qbittorrent":
		s.diagQbit(ctx, &out)
	case "library":
		s.diagLibrary(&out)
	case "jellyfin":
		s.diagJellyfin(ctx, &out)
	case "indexers":
		s.diagIndexers(ctx, &out)
	case "subtitles":
		s.diagSubtitles(ctx, &out)
	default:
		return nil, fmt.Errorf("unknown section %q", section)
	}
	return out, nil
}

func (s *Service) diagTMDB(ctx context.Context, out *steps) {
	st := s.Settings().TMDB
	if st.APIKey == "" {
		out.fail("API key", "No key entered. Get one free at themoviedb.org → Settings → API.")
		return
	}
	c := s.TMDB()
	if _, _, err := c.Trending(ctx, 1); err != nil {
		out.fail("API key", "%v", err)
		return
	}
	kind := "API key"
	if strings.Count(st.APIKey, ".") == 2 {
		kind = "read access token"
	}
	out.ok("API key", "TMDB accepts the %s.", kind)
	mv, err := c.Movie(ctx, 603)
	switch {
	case err != nil:
		out.fail("Movie details", "%v", err)
	case mv.IMDBID == "":
		out.warn("Movie details", "Loaded The Matrix, but without its IMDb id.")
	default:
		out.ok("Movie details", "Loaded %s (%d), IMDb %s.", mv.Title, mv.Year(), mv.IMDBID)
	}
	region := strings.ToUpper(st.Region)
	if region == "" {
		region = "NL"
	}
	if err == nil {
		if mv.Rich.Providers != nil {
			out.ok("Region", "Streaming providers and release dates for %s.", region)
		} else {
			out.warn("Region", "TMDB has no streaming providers for %s on this title; check the region code.", region)
		}
		if mv.Rich.Certification != "" {
			out.ok("Language", "Titles in %s; rating %s.", orDefault(st.Language, "en-US"), mv.Rich.Certification)
		}
	}
}

func orDefault(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

func (s *Service) diagQbit(ctx context.Context, out *steps) {
	st := s.Settings()
	q := st.QBittorrent
	type qbitLike interface {
		Version(context.Context) (string, error)
		CategoryPaths(context.Context) (map[string]string, string, error)
	}
	c, ok := s.Torrent().(qbitLike)
	if !ok {
		out.fail("Connection", "No qBittorrent client.")
		return
	}
	ver, err := c.Version(ctx)
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "403") || strings.Contains(strings.ToLower(msg), "fails") {
			msg += " (wrong user name or password?)"
		}
		out.fail("Connection", "%s: %s", q.URL, msg)
		return
	}
	out.ok("Connection", "Signed in to qBittorrent %s at %s.", ver, q.URL)
	paths, def, err := c.CategoryPaths(ctx)
	if err != nil {
		out.fail("Categories", "%v", err)
		return
	}
	for _, cat := range []struct{ name, label, override string }{
		{q.MovieCategory, "Movies", st.Paths.MoviesSavePath}, {q.TVCategory, "Series", st.Paths.TVSavePath},
	} {
		p, exists := paths[cat.name]
		if cat.override != "" {
			p = cat.override
		} else if !exists {
			p = def + "/" + cat.name
			out.warn(cat.label+" category", "Category %q doesn't exist yet; seer creates it on the first download (folder %s).", cat.name, p)
		} else {
			out.ok(cat.label+" category", "Category %q saves to %s (as qBittorrent sees it).", cat.name, p)
		}
		local := st.Paths.DownloadMap.Apply(p)
		fi, err := os.Stat(local)
		switch {
		case err != nil && !exists && cat.override == "":
			// Nothing downloaded there yet; check the parent instead.
			if _, perr := os.Stat(filepath.Dir(local)); perr != nil {
				out.fail(cat.label+" folder", "seer can't see %s or its parent folder. Mount the downloads into seer at the same path, or set the path mapping under Library and import.", local)
			} else {
				out.ok(cat.label+" folder", "seer can see the parent folder %s.", filepath.Dir(local))
			}
		case err != nil:
			out.fail(cat.label+" folder", "seer can't see %s: %v. Mount the downloads into seer at the same path, or set the path mapping under Library and import.", local, err)
		case !fi.IsDir():
			out.fail(cat.label+" folder", "%s is not a folder.", local)
		default:
			note := ""
			if local != p {
				note = fmt.Sprintf(" (mapped from %s)", p)
			}
			out.ok(cat.label+" folder", "seer can read %s%s.", local, note)
		}
	}
}

func (s *Service) diagLibrary(out *steps) {
	st := s.Settings()
	q := st.QBittorrent
	type pair struct{ label, lib, dl, cat string }
	paths, def, _ := func() (map[string]string, string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if c, ok := s.Torrent().(interface {
			CategoryPaths(context.Context) (map[string]string, string, error)
		}); ok {
			return c.CategoryPaths(ctx)
		}
		return nil, "", nil
	}()
	dlFor := func(override, cat string) string {
		if override != "" {
			return st.Paths.DownloadMap.Apply(override)
		}
		if p, ok := paths[cat]; ok {
			return st.Paths.DownloadMap.Apply(p)
		}
		if def != "" {
			return st.Paths.DownloadMap.Apply(def)
		}
		return ""
	}
	for _, p := range []pair{
		{"Movies", st.Paths.MoviesLibrary, dlFor(st.Paths.MoviesSavePath, q.MovieCategory), q.MovieCategory},
		{"Series", st.Paths.TVLibrary, dlFor(st.Paths.TVSavePath, q.TVCategory), q.TVCategory},
	} {
		if p.lib == "" {
			out.fail(p.label+" library", "No folder set.")
			continue
		}
		fi, err := os.Stat(p.lib)
		if err != nil || !fi.IsDir() {
			out.fail(p.label+" library", "%s doesn't exist or isn't a folder.", p.lib)
			continue
		}
		probe := filepath.Join(p.lib, ".seer-write-test")
		if err := os.WriteFile(probe, []byte("seer"), 0o644); err != nil {
			out.fail(p.label+" library", "Can't write to %s: %v", p.lib, err)
			continue
		}
		var fs syscall.Statfs_t
		free := ""
		if syscall.Statfs(p.lib, &fs) == nil {
			free = fmt.Sprintf(", %.0f GB free", float64(fs.Bavail*uint64(fs.Bsize))/(1<<30))
		}
		out.ok(p.label+" library", "%s exists and is writable%s.", p.lib, free)
		// Hardlink from the download folder: instant and no extra space.
		if p.dl == "" {
			out.warn(p.label+" hardlinks", "Couldn't work out the download folder to test hardlinks.")
		} else if _, err := os.Stat(p.dl); err != nil {
			out.warn(p.label+" hardlinks", "Download folder %s isn't visible to seer yet, so hardlinks can't be tested.", p.dl)
		} else {
			src := filepath.Join(p.dl, ".seer-link-test")
			dst := filepath.Join(p.lib, ".seer-link-test")
			if err := os.WriteFile(src, []byte("seer"), 0o644); err != nil {
				out.warn(p.label+" hardlinks", "Can't write a test file in %s (%v); imports will still work if seer can read it.", p.dl, err)
			} else {
				if err := os.Link(src, dst); err != nil {
					out.warn(p.label+" hardlinks", "Can't hardlink from %s to %s (%v). Imports will copy instead, which uses double the space. Put downloads and library on the same filesystem and mount them as one volume.", p.dl, p.lib, linkReason(err))
				} else {
					out.ok(p.label+" hardlinks", "Hardlinks from %s work: imports are instant and use no extra space.", p.dl)
				}
				os.Remove(dst)
				os.Remove(src)
			}
		}
		os.Remove(probe)
	}
	if m := st.Paths.JellyfinMap; m.From != "" {
		out.ok("Jellyfin paths", "%s here is %s in Jellyfin (e.g. %s → %s).", m.From, m.To, st.Paths.MoviesLibrary, m.Apply(st.Paths.MoviesLibrary))
	}
}

func linkReason(err error) string {
	if le, ok := err.(*os.LinkError); ok && le.Err == syscall.EXDEV {
		return "different filesystems"
	}
	return err.Error()
}

func (s *Service) diagJellyfin(ctx context.Context, out *steps) {
	st := s.Settings()
	j := s.Jellyfin()
	if st.Jellyfin.URL == "" {
		out.fail("Connection", "No URL set.")
		return
	}
	if st.Jellyfin.APIKey == "" {
		out.fail("API key", "No API key. Create one in Jellyfin → Dashboard → API Keys.")
		return
	}
	ver, err := j.Ping(ctx)
	if err != nil {
		out.fail("Connection", "%s: %v", st.Jellyfin.URL, err)
		return
	}
	out.ok("Connection", "%s, API key accepted.", strings.TrimSpace(ver))
	libs, err := j.Libraries(ctx)
	if err != nil {
		out.warn("Libraries", "Couldn't list libraries: %v", err)
		return
	}
	names := make([]string, 0, len(libs))
	for _, l := range libs {
		names = append(names, l.Name)
	}
	out.ok("Libraries", "%s.", strings.Join(names, ", "))
	for _, p := range []struct{ label, path string }{{"Movies", st.Paths.MoviesLibrary}, {"Series", st.Paths.TVLibrary}} {
		want := strings.TrimRight(st.Paths.JellyfinMap.Apply(p.path), "/")
		found := ""
		for _, l := range libs {
			for _, loc := range l.Locations {
				loc = strings.TrimRight(loc, "/")
				if want == loc || strings.HasPrefix(want+"/", loc+"/") {
					found = l.Name
				}
			}
		}
		if found != "" {
			out.ok(p.label+" folder", "Jellyfin's %q library covers %s.", found, want)
		} else {
			out.fail(p.label+" folder", "No Jellyfin library contains %s, so imports won't show up. Add that folder to a library in Jellyfin, or fix the path mapping under Library and import.", want)
		}
	}
	if users, _, err := j.Users(ctx); err == nil {
		out.ok("Users", "%d Jellyfin accounts can sign in to seer.", len(users))
	}
	if st.Jellyfin.PublicURL == "" {
		out.warn("Links", "No public URL: \"Open in Jellyfin\" links use %s, which only works if your browser can reach it.", st.Jellyfin.URL)
	} else {
		out.ok("Links", "\"Open in Jellyfin\" links go to %s.", st.Jellyfin.PublicURL)
	}
}

func (s *Service) diagIndexers(ctx context.Context, out *steps) {
	ixs := s.Indexers()
	if len(ixs) == 0 {
		out.fail("Indexers", "None enabled.")
		return
	}
	for _, h := range s.TestIndexers(ctx) {
		switch {
		case h.Failures > 0:
			out.fail(h.Name, "%s", h.LastError)
		default:
			out.ok(h.Name, "%d results in %s.", h.LastResults, h.LastDuration)
		}
	}
	movies, tv := false, false
	for _, ix := range ixs {
		movies = movies || ix.Supports("movie")
		tv = tv || ix.Supports("tv")
	}
	if !movies {
		out.warn("Coverage", "No indexer searches movies.")
	}
	if !tv {
		out.warn("Coverage", "No indexer searches series.")
	}
}

func (s *Service) diagSubtitles(ctx context.Context, out *steps) {
	st := s.Settings().Subtitles
	if !st.Enabled {
		out.warn("Subtitles", "Turned off.")
		return
	}
	var bad []string
	for _, l := range st.Languages {
		if len(strings.TrimSpace(l)) != 2 {
			bad = append(bad, l)
		}
	}
	switch {
	case len(st.Languages) == 0:
		out.fail("Languages", "No languages set; add e.g. en or en, nl.")
	case len(bad) > 0:
		out.warn("Languages", "Use two-letter codes; not sure about %s.", strings.Join(bad, ", "))
	default:
		out.ok("Languages", "%s. A track inside the video or an .srt next to it counts.", strings.Join(st.Languages, ", "))
	}
	if !s.Subtitles().Configured() {
		out.warn("Providers", "None is turned on: missing languages can't be downloaded.")
		return
	}
	var wg sync.WaitGroup
	var acc subs.Account
	var osErr, svErr, yErr error
	if st.OpenSubtitlesAPIKey != "" {
		wg.Go(func() {
			acc, osErr = subs.NewOpenSubtitles(st.OpenSubtitlesAPIKey, st.OpenSubtitlesUsername, st.OpenSubtitlesPassword).Check(ctx)
		})
	}
	if st.SubVault {
		wg.Go(func() { svErr = subs.NewSubVault(true).Check(ctx) })
	}
	if st.YIFY {
		wg.Go(func() { yErr = subs.NewYIFY(true).Check(ctx) })
	}
	wg.Wait()
	switch {
	case st.OpenSubtitlesAPIKey == "":
		out.warn(subs.NameOpenSubtitles, "No API key, so it is not used. Create one at opensubtitles.com → API consumers.")
	case osErr != nil:
		out.fail(subs.NameOpenSubtitles, "%v", osErr)
	case !acc.LoggedIn:
		out.ok(subs.NameOpenSubtitles, "API key works. Without an account you get only a few downloads a day; add your user name and password for more.")
	default:
		out.ok(subs.NameOpenSubtitles, "Signed in (%s): %d of %d downloads left today.", acc.Level, acc.Remaining, acc.Allowed)
	}
	if svErr != nil {
		out.fail(subs.NameSubVault, "%v", svErr)
	} else if st.SubVault {
		out.ok(subs.NameSubVault, "Reachable. Used for series.")
	}
	if yErr != nil {
		out.fail(subs.NameYIFY, "%v", yErr)
	} else if st.YIFY {
		out.ok(subs.NameYIFY, "Reachable. Used for movies.")
	}
}
