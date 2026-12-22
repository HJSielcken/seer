package core

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/HJSielcken/seer/internal/arr"
	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/tmdb"
)

// The import from Sonarr and Radarr has two steps. PreviewArr reads both
// apps and keeps what it read; StartArrImport writes exactly that. The API
// keys are only used for the preview and never stored.

var (
	ErrArrInput   = errors.New("fill in the URL and API key of Sonarr, Radarr or both")
	ErrArrRunning = errors.New("an import is already running")
	ErrArrExpired = errors.New("this preview is no longer current, make a new one")
)

// ArrSource is where Sonarr or Radarr runs.
type ArrSource struct {
	URL    string `json:"url"`
	APIKey string `json:"apiKey"`
}

func (a ArrSource) empty() bool {
	return strings.TrimSpace(a.URL) == "" && strings.TrimSpace(a.APIKey) == ""
}

func (a ArrSource) partial() bool {
	return !a.empty() && (strings.TrimSpace(a.URL) == "" || strings.TrimSpace(a.APIKey) == "")
}

// ArrProfile is a quality profile that at least one title uses.
type ArrProfile struct {
	Key    string `json:"key"` // e.g. "sonarr:4"
	Name   string `json:"name"`
	Titles int    `json:"titles"`
	// Suggested resolutions, best first; empty means seer's own setting for
	// this type allows the same.
	Suggested []string `json:"suggested"`
}

// ArrApp summarises what one app holds.
type ArrApp struct {
	App           string       `json:"app"`  // Sonarr | Radarr
	Type          string       `json:"type"` // tv | movie
	Version       string       `json:"version"`
	Titles        int          `json:"titles"`
	Monitored     int          `json:"monitored"`
	Known         int          `json:"known"`       // already in seer
	Missing       int          `json:"missing"`     // titles seer will search for
	Upcoming      int          `json:"upcoming"`    // titles only waiting for a release
	Files         int          `json:"files"`       // files the app has
	FilesFound    int          `json:"filesFound"`  // of those, on disk where seer looks
	FileExample   string       `json:"fileExample"` // one that was not found
	Blocked       int          `json:"blocked"`
	BlockedByName int          `json:"blockedByName"` // no hash known
	NotFound      []string     `json:"notFound"`      // titles TMDB does not know
	Profiles      []ArrProfile `json:"profiles"`
}

type ArrPreview struct {
	ID   string   `json:"id"`
	Apps []ArrApp `json:"apps"`
}

// ArrProblem is a title that did not come over (completely).
type ArrProblem struct {
	Title  string `json:"title"`
	Reason string `json:"reason"`
}

// ArrStatus is the progress of the running import, or the outcome of the
// last one since seer started.
type ArrStatus struct {
	Running  bool         `json:"running"`
	Finished bool         `json:"finished"`
	Done     int          `json:"done"`
	Total    int          `json:"total"`
	Current  string       `json:"current"`
	Series   int          `json:"series"`
	Movies   int          `json:"movies"`
	Files    int          `json:"files"`
	Requests int          `json:"requests"`
	Blocked  int          `json:"blocked"`
	Problems []ArrProblem `json:"problems"`
	Error    string       `json:"error"`
}

type arrFile struct {
	arr.File
	local string // path seer can read, or empty
}

type arrSeries struct {
	arr.Series
	tmdbID   int64
	episodes []arr.Episode
	files    map[int64]arrFile
}

type arrMovie struct {
	arr.Movie
	tmdbID int64
	file   *arrFile
}

type arrSnapshot struct {
	preview ArrPreview
	series  []arrSeries
	movies  []arrMovie
	blocked []arrBlocked
}

type arrBlocked struct {
	arr.Blocked
	app string
}

type arrImport struct {
	mu     sync.Mutex
	snap   *arrSnapshot
	status ArrStatus
}

// CheckResolutions validates the quality of one title.
func CheckResolutions(list []string) error {
	for i, r := range list {
		if !slices.Contains(release.Resolutions, r) {
			return fmt.Errorf("unknown resolution %q", r)
		}
		if slices.Contains(list[:i], r) {
			return fmt.Errorf("resolution %s is listed twice", r)
		}
	}
	return nil
}

// ---------------------------------------------------------------- preview

// PreviewArr reads Sonarr and/or Radarr. It writes nothing, there or here.
func (s *Service) PreviewArr(ctx context.Context, sonarr, radarr ArrSource) (ArrPreview, error) {
	if sonarr.empty() && radarr.empty() || sonarr.partial() || radarr.partial() {
		return ArrPreview{}, ErrArrInput
	}
	if s.TMDB().APIKey == "" {
		return ArrPreview{}, tmdb.ErrNoKey
	}
	snap := &arrSnapshot{preview: ArrPreview{ID: rand.Text(), Apps: []ArrApp{}}}
	if !sonarr.empty() {
		if err := s.previewSonarr(ctx, arr.New("Sonarr", sonarr.URL, sonarr.APIKey), snap); err != nil {
			return ArrPreview{}, err
		}
	}
	if !radarr.empty() {
		if err := s.previewRadarr(ctx, arr.New("Radarr", radarr.URL, radarr.APIKey), snap); err != nil {
			return ArrPreview{}, err
		}
	}
	s.arr.mu.Lock()
	defer s.arr.mu.Unlock()
	s.arr.snap = snap
	return snap.preview, nil
}

func (s *Service) previewSonarr(ctx context.Context, c *arr.Client, snap *arrSnapshot) error {
	app := ArrApp{App: "Sonarr", Type: "tv", NotFound: []string{}}
	version, err := c.Check(ctx)
	if err != nil {
		return err
	}
	app.Version = version
	list, err := c.Series(ctx)
	if err != nil {
		return err
	}
	library := s.Settings().Paths.TVLibrary
	all := make([]arrSeries, len(list))
	err = parallel(ctx, len(list), func(ctx context.Context, i int) error {
		it := arrSeries{Series: list[i], files: map[int64]arrFile{}}
		var err error
		if it.tmdbID, err = s.findTMDB(ctx, "tv", it.TMDBID, it.TVDBID, it.IMDBID); err != nil {
			return err
		}
		if it.episodes, err = c.Episodes(ctx, it.ID); err != nil {
			return err
		}
		if slices.ContainsFunc(it.episodes, func(e arr.Episode) bool { return e.HasFile }) {
			files, err := c.EpisodeFiles(ctx, it.ID)
			if err != nil {
				return err
			}
			for _, f := range files {
				it.files[f.ID] = arrFile{f, localPath(f.Path, it.RootFolder, library)}
			}
		}
		all[i] = it
		return nil
	})
	if err != nil {
		return err
	}
	profiles := map[int64]int{}
	now := s.Now()
	for _, it := range all {
		if !s.countTitle(ctx, &app, it.tmdbID, it.Title, it.Year, it.Monitored) {
			continue
		}
		profiles[it.ProfileID]++
		for _, f := range it.files {
			app.countFile(f)
		}
		missing, upcoming := false, false
		for _, e := range it.episodes {
			if !it.Monitored || !e.Monitored || e.HasFile || e.Season == 0 {
				continue
			}
			if e.AirDateUTC.IsZero() || e.AirDateUTC.After(now) {
				upcoming = true
			} else {
				missing = true
			}
		}
		app.countWanted(missing, upcoming)
		snap.series = append(snap.series, it)
	}
	return s.finishPreview(ctx, c, app, profiles, snap)
}

func (s *Service) previewRadarr(ctx context.Context, c *arr.Client, snap *arrSnapshot) error {
	app := ArrApp{App: "Radarr", Type: "movie", NotFound: []string{}}
	version, err := c.Check(ctx)
	if err != nil {
		return err
	}
	app.Version = version
	list, err := c.Movies(ctx)
	if err != nil {
		return err
	}
	library := s.Settings().Paths.MoviesLibrary
	all := make([]arrMovie, len(list))
	err = parallel(ctx, len(list), func(ctx context.Context, i int) error {
		it := arrMovie{Movie: list[i]}
		var err error
		if it.tmdbID, err = s.findTMDB(ctx, "movie", it.TMDBID, 0, it.IMDBID); err != nil {
			return err
		}
		if it.HasFile && it.File != nil {
			it.file = &arrFile{*it.File, localPath(it.File.Path, it.RootFolder, library)}
		}
		all[i] = it
		return nil
	})
	if err != nil {
		return err
	}
	profiles := map[int64]int{}
	for _, it := range all {
		if !s.countTitle(ctx, &app, it.tmdbID, it.Title, it.Year, it.Monitored) {
			continue
		}
		profiles[it.ProfileID]++
		if it.file != nil {
			app.countFile(*it.file)
		}
		wanted := it.Monitored && !it.HasFile
		app.countWanted(wanted && it.Available, wanted && !it.Available)
		snap.movies = append(snap.movies, it)
	}
	return s.finishPreview(ctx, c, app, profiles, snap)
}

// countTitle reports whether a title can be imported.
func (s *Service) countTitle(ctx context.Context, app *ArrApp, tmdbID int64, title string, year int, monitored bool) bool {
	if tmdbID == 0 {
		app.NotFound = append(app.NotFound, titleYear(title, year))
		return false
	}
	app.Titles++
	if monitored {
		app.Monitored++
	}
	if _, err := s.Store.MediaByTMDB(ctx, app.Type, tmdbID); err == nil {
		app.Known++
	}
	return true
}

func (a *ArrApp) countFile(f arrFile) {
	a.Files++
	if f.local != "" {
		a.FilesFound++
	} else if a.FileExample == "" {
		a.FileExample = f.Path
	}
}

func (a *ArrApp) countWanted(missing, upcoming bool) {
	if missing {
		a.Missing++
	} else if upcoming {
		a.Upcoming++
	}
}

// finishPreview adds the quality profiles in use and the blocklist.
func (s *Service) finishPreview(ctx context.Context, c *arr.Client, app ArrApp, used map[int64]int, snap *arrSnapshot) error {
	profiles, err := c.Profiles(ctx)
	if err != nil {
		return err
	}
	own := defaultResolutions(s.Settings().Profile, app.Type)
	app.Profiles = []ArrProfile{}
	for _, p := range profiles {
		if used[p.ID] == 0 {
			continue
		}
		res := slices.DeleteFunc(p.Resolutions(), func(r string) bool { return !slices.Contains(release.Resolutions, r) })
		if slices.Equal(res, own) {
			res = []string{}
		}
		app.Profiles = append(app.Profiles, ArrProfile{Key: profileKey(app.App, p.ID), Name: p.Name, Titles: used[p.ID], Suggested: res})
	}
	blocked, err := c.Blocklist(ctx)
	if err != nil {
		return err
	}
	for _, b := range blocked {
		app.Blocked++
		if b.InfoHash == "" {
			app.BlockedByName++
		}
		snap.blocked = append(snap.blocked, arrBlocked{b, app.App})
	}
	snap.preview.Apps = append(snap.preview.Apps, app)
	return nil
}

// DefaultResolutions is the quality in Settings for movies or series, which a
// title without one of its own follows.
func (s *Service) DefaultResolutions(typ string) []string {
	return defaultResolutions(s.Settings().Profile, typ)
}

func defaultResolutions(p config.Profile, typ string) []string {
	if typ == "tv" && len(p.TVResolutions) > 0 {
		return p.TVResolutions
	}
	return p.Resolutions
}

func profileKey(app string, id int64) string {
	return strings.ToLower(app) + ":" + strconv.FormatInt(id, 10)
}

func titleYear(title string, year int) string {
	if year > 0 {
		return fmt.Sprintf("%s (%d)", title, year)
	}
	return title
}

// findTMDB returns the TMDB id of a title, or 0 when TMDB does not have it.
func (s *Service) findTMDB(ctx context.Context, typ string, tmdbID, tvdbID int64, imdbID string) (int64, error) {
	if tmdbID > 0 {
		return tmdbID, nil
	}
	if tvdbID > 0 {
		id, err := s.TMDB().Find(ctx, typ, "tvdb_id", strconv.FormatInt(tvdbID, 10))
		if err != nil || id > 0 {
			return id, err
		}
	}
	if imdbID != "" {
		return s.TMDB().Find(ctx, typ, "imdb_id", imdbID)
	}
	return 0, nil
}

// localPath finds a file of Sonarr or Radarr on seer's disk: at the same
// path, or below seer's library when their root folder is mounted elsewhere.
func localPath(path, root, library string) string {
	candidates := []string{path}
	if root = strings.TrimRight(root, "/"); root != "" && library != "" {
		if rest, ok := strings.CutPrefix(path, root+"/"); ok {
			candidates = append(candidates, filepath.Join(library, rest))
		}
	}
	for _, p := range candidates {
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// parallel runs fn for 0..n-1, a few at a time, and stops at the first error.
func parallel(ctx context.Context, n int, fn func(ctx context.Context, i int) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var wg sync.WaitGroup
	slots := make(chan struct{}, 6)
	for i := range n {
		slots <- struct{}{}
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() {
			defer func() { <-slots }()
			if err := fn(ctx, i); err != nil {
				cancel(err)
			}
		})
	}
	wg.Wait()
	return context.Cause(ctx)
}

// ---------------------------------------------------------------- import

// ArrStatus returns the state of the import.
func (s *Service) ArrStatus() ArrStatus {
	s.arr.mu.Lock()
	defer s.arr.mu.Unlock()
	st := s.arr.status
	st.Problems = append([]ArrProblem{}, st.Problems...)
	return st
}

func (s *Service) arrUpdate(fn func(*ArrStatus)) {
	s.arr.mu.Lock()
	defer s.arr.mu.Unlock()
	fn(&s.arr.status)
}

// StartArrImport writes a preview to the library in the background.
// qualities maps profile keys to resolutions, where empty follows the
// settings; profiles left out get the suggestion.
func (s *Service) StartArrImport(ctx context.Context, previewID string, qualities map[string][]string, who Requester) error {
	for _, q := range qualities {
		if err := CheckResolutions(q); err != nil {
			return err
		}
	}
	s.arr.mu.Lock()
	defer s.arr.mu.Unlock()
	if s.arr.status.Running {
		return ErrArrRunning
	}
	snap := s.arr.snap
	if snap == nil || snap.preview.ID != previewID {
		return ErrArrExpired
	}
	s.arr.snap = nil // one import per preview
	byProfile := map[string][]string{}
	for _, app := range snap.preview.Apps {
		for _, p := range app.Profiles {
			byProfile[p.Key] = p.Suggested
			if q, ok := qualities[p.Key]; ok {
				byProfile[p.Key] = q
			}
		}
	}
	s.arr.status = ArrStatus{Running: true, Total: len(snap.series) + len(snap.movies)}
	go s.runArrImport(ctx, snap, byProfile, who)
	return nil
}

func (s *Service) runArrImport(ctx context.Context, snap *arrSnapshot, qualities map[string][]string, who Requester) {
	var search []int64
	err := s.importBlocked(ctx, snap.blocked)
	// step imports one title. It holds the search lock, so a search never
	// sees a title whose files are not marked yet.
	step := func(title string, fn func() (int64, error)) {
		if err != nil {
			return
		}
		if err = ctx.Err(); err != nil {
			return
		}
		s.arrUpdate(func(st *ArrStatus) { st.Current = title })
		s.searchMu.Lock()
		id, ierr := fn()
		s.searchMu.Unlock()
		if ierr != nil {
			s.Log.Warn("arr import", "title", title, "err", ierr)
			s.arrProblem(title, ierr.Error())
		} else if id != 0 {
			search = append(search, id)
		}
		s.arrUpdate(func(st *ArrStatus) { st.Done++ })
	}
	for _, it := range snap.series {
		step(titleYear(it.Title, it.Year), func() (int64, error) {
			return s.importSeries(ctx, it, qualities[profileKey("Sonarr", it.ProfileID)], who)
		})
	}
	for _, it := range snap.movies {
		step(titleYear(it.Title, it.Year), func() (int64, error) {
			return s.importMovie(ctx, it, qualities[profileKey("Radarr", it.ProfileID)], who)
		})
	}
	s.arrUpdate(func(st *ArrStatus) {
		st.Running, st.Finished, st.Current = false, true, ""
		if err != nil {
			st.Error = err.Error()
		}
		s.Log.Info("imported from Sonarr and Radarr", "series", st.Series, "movies", st.Movies, "files", st.Files,
			"requests", st.Requests, "blocked", st.Blocked, "problems", len(st.Problems), "err", st.Error)
	})
	for _, id := range search {
		s.Enqueue(id) // what does not fit in the queue waits for the periodic search
	}
}

func (s *Service) arrProblem(title, reason string) {
	s.arrUpdate(func(st *ArrStatus) { st.Problems = append(st.Problems, ArrProblem{title, reason}) })
}

func (s *Service) importBlocked(ctx context.Context, list []arrBlocked) error {
	for _, b := range list {
		reason := "blocked in " + b.app
		if b.Message != "" {
			reason += ": " + b.Message
		}
		added := false
		if b.InfoHash != "" {
			known, err := s.Store.Blocked(ctx, b.InfoHash)
			if err != nil {
				return err
			}
			if !known {
				if err := s.Store.Block(ctx, b.InfoHash, 0, b.Title, reason); err != nil {
					return err
				}
				added = true
			}
		}
		if name := release.Normalize(b.Title); name != "" {
			known, err := s.Store.NameBlocked(ctx, name)
			if err != nil {
				return err
			}
			if !known {
				if err := s.Store.BlockName(ctx, name, 0, b.Title, reason); err != nil {
					return err
				}
				added = true
			}
		}
		if added {
			s.arrUpdate(func(st *ArrStatus) { st.Blocked++ })
		}
	}
	return nil
}

// importSeries adds one series. Monitoring is only ever switched on, so
// what was already requested in seer stays requested. It returns the media
// id when there is something to search for.
func (s *Service) importSeries(ctx context.Context, it arrSeries, quality []string, who Requester) (int64, error) {
	m, _, err := s.refreshShow(ctx, it.tmdbID)
	if err != nil {
		return 0, err
	}
	if err := s.Store.SetResolutions(ctx, m.ID, quality); err != nil {
		return 0, err
	}
	eps, err := s.Store.Episodes(ctx, m.ID)
	if err != nil {
		return 0, err
	}
	known := map[[2]int]bool{}
	for _, e := range eps {
		known[[2]int{e.Season, e.Episode}] = true
	}
	paths, err := s.knownPaths(ctx, m.ID)
	if err != nil {
		return 0, err
	}

	// Files first, so nothing that exists is ever wanted.
	theirs := map[[2]int]arr.Episode{}
	lastSeason, lostFiles, lostWanted := 0, 0, 0
	for _, e := range it.episodes {
		k := [2]int{e.Season, e.Episode}
		theirs[k] = e
		lastSeason = max(lastSeason, e.Season)
		if !known[k] {
			if e.HasFile {
				lostFiles++
			} else if it.Monitored && e.Monitored && e.Season > 0 {
				lostWanted++
			}
			continue
		}
		if !e.HasFile {
			continue
		}
		if err := s.Store.SetEpisodeFile(ctx, m.ID, e.Season, e.Episode, true); err != nil {
			return 0, err
		}
		if f, ok := it.files[e.FileID]; ok {
			sn, ep := e.Season, e.Episode
			if err := s.addArrFile(ctx, store.File{MediaID: m.ID, Season: &sn, Episode: &ep}, f, paths); err != nil {
				return 0, err
			}
		}
	}

	monitoredSeason := map[int]bool{}
	for _, sn := range it.Seasons {
		monitoredSeason[sn.Number] = sn.Monitored
	}
	today := s.Now().UTC().Format("2006-01-02")
	for _, e := range eps {
		t, ok := theirs[[2]int{e.Season, e.Episode}]
		monitor := t.Monitored
		if !ok {
			// Sonarr does not list this episode. Follow Sonarr's choice for
			// new episodes, but only for ones still to come: an older one is
			// most likely numbered differently and already there.
			monitor = it.Monitored && it.MonitorNewItems != "none" && e.Season > 0 &&
				(e.AirDate == "" || e.AirDate >= today) && (monitoredSeason[e.Season] || e.Season > lastSeason)
		}
		if monitor && !e.Monitored {
			if err := s.Store.SetEpisodeMonitored(ctx, e.ID, true); err != nil {
				return 0, err
			}
		}
	}
	if it.Monitored {
		if err := s.Store.SetMonitored(ctx, m.ID, true); err != nil {
			return 0, err
		}
	}
	s.arrUpdate(func(st *ArrStatus) { st.Series++ })
	if lostFiles+lostWanted > 0 {
		s.arrProblem(titleYear(it.Title, it.Year), numberingProblem(lostFiles, lostWanted))
	}
	if !it.Monitored {
		return 0, nil
	}

	if eps, err = s.Store.Episodes(ctx, m.ID); err != nil {
		return 0, err
	}
	var seasons []int
	search := false
	for _, e := range eps {
		if !e.Monitored || e.HasFile || e.Season == 0 {
			continue
		}
		if !slices.Contains(seasons, e.Season) {
			seasons = append(seasons, e.Season)
		}
		search = search || e.AirDate != "" && e.AirDate <= today
	}
	if len(seasons) == 0 {
		return 0, nil
	}
	if err := s.arrRequest(ctx, m, seasons, "Sonarr", who); err != nil || !search {
		return 0, err
	}
	return m.ID, nil
}

func numberingProblem(files, wanted int) string {
	count := func(n int, what string) string {
		if n == 1 {
			return "1 " + what
		}
		return fmt.Sprintf("%d %ss", n, what)
	}
	var parts []string
	if files > 0 {
		parts = append(parts, count(files, "episode")+" with a file")
	}
	if wanted > 0 {
		parts = append(parts, count(wanted, "wanted episode"))
	}
	return strings.Join(parts, " and ") + " left out: TMDB numbers this series differently from Sonarr"
}

func (s *Service) importMovie(ctx context.Context, it arrMovie, quality []string, who Requester) (int64, error) {
	m, err := s.AddToLibrary(ctx, "movie", it.tmdbID)
	if err != nil {
		return 0, err
	}
	if err := s.Store.SetResolutions(ctx, m.ID, quality); err != nil {
		return 0, err
	}
	if it.HasFile {
		if err := s.Store.SetMediaFile(ctx, m.ID, true, ""); err != nil {
			return 0, err
		}
		if it.file != nil {
			paths, err := s.knownPaths(ctx, m.ID)
			if err != nil {
				return 0, err
			}
			if err := s.addArrFile(ctx, store.File{MediaID: m.ID}, *it.file, paths); err != nil {
				return 0, err
			}
		}
	}
	if it.Monitored {
		if err := s.Store.SetMonitored(ctx, m.ID, true); err != nil {
			return 0, err
		}
	}
	s.arrUpdate(func(st *ArrStatus) { st.Movies++ })
	if !it.Monitored || it.HasFile || m.HasFile {
		return 0, nil
	}
	return m.ID, s.arrRequest(ctx, m, nil, "Radarr", who)
}

func (s *Service) knownPaths(ctx context.Context, mediaID int64) (map[string]bool, error) {
	files, err := s.Store.Files(ctx, mediaID)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, f := range files {
		out[f.Path] = true
	}
	return out, nil
}

// addArrFile records a file seer can read. Files it already knows keep
// their own details.
func (s *Service) addArrFile(ctx context.Context, f store.File, from arrFile, known map[string]bool) error {
	if from.local == "" || known[from.local] {
		return nil
	}
	known[from.local] = true
	f.Path, f.Size, f.Release, f.Resolution = from.local, from.Size, from.SceneName, from.Resolution()
	if f.Release == "" {
		base := filepath.Base(from.local)
		f.Release = strings.TrimSuffix(base, filepath.Ext(base))
	}
	if err := s.Store.AddFile(ctx, &f); err != nil {
		return err
	}
	s.arrUpdate(func(st *ArrStatus) { st.Files++ })
	return nil
}

// arrRequest records a wanted title as a request, unless there is one. It
// adds to the history without sending notifications: an import can bring in
// hundreds of titles.
func (s *Service) arrRequest(ctx context.Context, m store.Media, seasons []int, app string, who Requester) error {
	if by, err := s.Store.Requesters(ctx, m.ID); err != nil || len(by) > 0 {
		return err
	}
	if err := s.Store.AddRequest(ctx, &store.Request{MediaID: m.ID, Seasons: seasons, RequestedBy: who.Name, UserID: who.ID}); err != nil {
		return err
	}
	s.arrUpdate(func(st *ArrStatus) { st.Requests++ })
	detail := "imported from " + app
	if len(seasons) > 0 {
		detail = seasonList(seasons) + " · " + detail
	}
	return s.Store.AddEvent(ctx, &store.Event{At: s.Now().UTC(), Kind: EventRequested, MediaID: m.ID,
		Title: titleYear(m.Title, m.Year), Detail: detail})
}
