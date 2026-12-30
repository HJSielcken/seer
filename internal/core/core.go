// Package core ties the pieces together: requests, searching, grabbing and
// tracking downloads.
package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/indexer"
	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/qbit"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/subs"
	"github.com/HJSielcken/seer/internal/tmdb"
	"github.com/HJSielcken/seer/internal/webpush"
)

// TorrentClient is the part of qBittorrent seer uses (an interface for tests).
type TorrentClient interface {
	Add(ctx context.Context, link string, o qbit.AddOptions) error
	Torrents(ctx context.Context, category string, hashes ...string) ([]qbit.Torrent, error)
	Delete(ctx context.Context, deleteFiles bool, hashes ...string) error
	Files(ctx context.Context, hash string) ([]qbit.File, error)
	SetFilePriority(ctx context.Context, hash string, priority int, files ...int) error
}

// Service is seer's application layer.
type Service struct {
	Store *store.Store
	Log   *slog.Logger

	mu       sync.RWMutex
	settings config.Settings
	tmdb     *tmdb.Client
	torrent  TorrentClient
	jelly    *jellyfin.Client
	indexers []indexer.Indexer
	subs     SubtitleSearcher

	// Push sends to browsers that asked for it; nil when it can't.
	Push *webpush.Client
	// Chip tells how the graphics chip does, which converts streams. It can be nil.
	Chip func() Check

	health healthBook
	// searches are the last ones, to see how fast indexers are.
	searches searchBook
	space    spaceWait
	digital  digitalCache
	films    collectionCache
	watched  watchCache
	streams  streamables
	lookups  jellyfinLookups
	arr      arrImport
	// SubtitleChanged hears that the text of a subtitle of a file changed, and which
	// one is in its place now: "" for a track inside the video. It must not wait.
	SubtitleChanged func(file int64, was, now string)
	// Logs holds recent log lines for the system page (may be nil).
	Logs *LogBuffer

	update    updateCheck
	checks    videoChecks
	skips     skipBook
	outcomes  outcomeBook
	searchMu  sync.Mutex // one automatic search at a time keeps grabs consistent
	importMu  sync.Mutex // one import or move at a time; taken before filesMu
	filesMu   sync.Mutex // one deletion at a time
	hiFiles   hiFiles
	tracksMu  sync.Mutex
	tracks    []*trackRead  // subtitle tracks read from videos, latest last
	trackSlot chan struct{} // one is read at a time

	queue    chan int64 // media ids to search soon
	subsKick chan struct{}

	// Now is overridable in tests.
	Now func() time.Time
	// NewIndexers/NewTorrent are overridable in tests.
	NewIndexers func(config.Settings) []indexer.Indexer
	NewTorrent  func(config.Settings) TorrentClient
	NewSubs     func(config.Settings) SubtitleSearcher
	// DiskSpace is how much is free and in total where a path is.
	DiskSpace func(path string) (free, total uint64, err error)
}

func New(st *store.Store, log *slog.Logger) *Service {
	return &Service{Store: st, Log: log, Now: time.Now, queue: make(chan int64, 256), subsKick: make(chan struct{}, 1),
		trackSlot: make(chan struct{}, 1), DiskSpace: diskSpace,
		NewIndexers: BuildIndexers, NewTorrent: func(s config.Settings) TorrentClient {
			return qbit.New(s.QBittorrent.URL, s.QBittorrent.Username, s.QBittorrent.Password)
		}, NewSubs: func(s config.Settings) SubtitleSearcher {
			st := s.Subtitles
			return subs.Providers{
				subs.NewOpenSubtitles(st.OpenSubtitlesAPIKey, st.OpenSubtitlesUsername, st.OpenSubtitlesPassword),
				subs.NewSubVault(st.SubVault), subs.NewYIFY(st.YIFY)}
		}}
}

// Load reads settings from the store and builds clients.
func (s *Service) Load(ctx context.Context) error {
	st, err := s.Store.Settings(ctx, config.Default())
	if err != nil {
		return err
	}
	if changed := st.ApplyEnv(); len(changed) > 0 {
		s.Log.Warn("settings from the environment replace what was saved in seer", "variables", strings.Join(changed, ", "))
	}
	s.apply(st)
	return nil
}

func (s *Service) apply(st config.Settings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings = st
	s.tmdb = tmdb.New(st.TMDB.APIKey, st.TMDB.Language, st.TMDB.Region)
	s.tmdb.HTTP.Transport = slowCalls{s, "TMDB", slowCall}
	s.torrent = s.NewTorrent(st)
	if q, ok := s.torrent.(*qbit.Client); ok {
		q.SetTransport(slowCalls{s, "qBittorrent", slowCall})
	}
	s.jelly = jellyfin.New(st.Jellyfin.URL, st.Jellyfin.APIKey)
	s.jelly.HTTP.Transport = slowCalls{s, "Jellyfin", slowCall}
	s.indexers = s.NewIndexers(st)
	s.subs = s.NewSubs(st)
}

func (s *Service) Subtitles() SubtitleSearcher {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.subs
}

func (s *Service) Settings() config.Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings
}

// SaveSettings keeps the settings, except for those from the environment: they stay
// as they are there.
func (s *Service) SaveSettings(ctx context.Context, st config.Settings) error {
	st.ApplyEnv()
	if err := s.Store.SaveSettings(ctx, st); err != nil {
		return err
	}
	if changed := changedSettings(s.Settings(), st); len(changed) > 0 {
		s.Log.Info("settings changed", "parts", strings.Join(changed, ", "))
	}
	s.apply(st)
	return nil
}

func (s *Service) TMDB() *tmdb.Client {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tmdb
}

func (s *Service) Torrent() TorrentClient {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.torrent
}

func (s *Service) Jellyfin() *jellyfin.Client {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.jelly
}

func (s *Service) Indexers() []indexer.Indexer {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.indexers
}

// BuildIndexers creates the enabled indexers from settings.
func BuildIndexers(st config.Settings) []indexer.Indexer {
	var out []indexer.Indexer
	var solver *indexer.Solver
	if st.Indexers.FlareSolverrURL != "" {
		solver = &indexer.Solver{URL: st.Indexers.FlareSolverrURL}
	}
	if st.Indexers.YTS.Enabled && st.Indexers.YTS.BaseURL != "" {
		out = append(out, &indexer.YTS{BaseURL: st.Indexers.YTS.BaseURL})
	}
	if st.Indexers.EZTV.Enabled && st.Indexers.EZTV.BaseURL != "" {
		out = append(out, &indexer.EZTV{BaseURL: st.Indexers.EZTV.BaseURL})
	}
	if st.Indexers.TPB.Enabled && st.Indexers.TPB.BaseURL != "" {
		out = append(out, &indexer.Apibay{BaseURL: st.Indexers.TPB.BaseURL})
	}
	if st.Indexers.Lime.Enabled && st.Indexers.Lime.BaseURL != "" {
		out = append(out, &indexer.LimeTorrents{BaseURL: st.Indexers.Lime.BaseURL, Site: indexer.Site{Solver: solver}})
	}
	if st.Indexers.Leetx.Enabled && st.Indexers.Leetx.BaseURL != "" {
		out = append(out, &indexer.Leetx{BaseURL: st.Indexers.Leetx.BaseURL, Site: indexer.Site{Solver: solver}})
	}
	if ru := st.Indexers.RuTracker; ru.Enabled && ru.BaseURL != "" {
		out = append(out, &indexer.RuTracker{BaseURL: ru.BaseURL, Username: ru.Username, Password: ru.Password, Site: indexer.Site{Solver: solver}})
	}
	for _, t := range st.Indexers.Torznab {
		if t.Enabled && t.URL != "" {
			name := t.Name
			if name == "" {
				name = "Torznab"
			}
			out = append(out, &indexer.Torznab{IndexerName: name, URL: t.URL, APIKey: t.APIKey})
		}
	}
	return out
}

// kickSubtitles asks the background loop to look for subtitles soon.
func (s *Service) kickSubtitles() {
	select {
	case s.subsKick <- struct{}{}:
	default:
	}
}

// Enqueue asks the background loop to search one item soon.
func (s *Service) Enqueue(mediaID int64) {
	s.outcomes.begin(mediaID)
	select {
	case s.queue <- mediaID:
	default:
		s.outcomes.end(mediaID) // queue full; the periodic search will catch it
	}
}

// ---------------------------------------------------------------- requests

// Requester is who asks for something; admins and auto-approved users get
// their requests through straight away.
type Requester struct {
	ID       string
	Name     string
	Approved bool
}

// RequestMovie adds a movie to the library and starts searching for it.
func (s *Service) RequestMovie(ctx context.Context, tmdbID int64, user string) (store.Media, error) {
	return s.Request(ctx, "movie", tmdbID, nil, "", Requester{ID: user, Name: user, Approved: true})
}

// Request records a request. An approved request monitors the item and
// starts searching; a pending one only adds it to the library until an
// admin approves it. A series is asked for by seasons, or by one of the
// Monitor choices.
func (s *Service) Request(ctx context.Context, typ string, tmdbID int64, seasons []int, choice string, who Requester) (store.Media, error) {
	var (
		media store.Media
		err   error
	)
	switch {
	case !who.Approved:
		media, err = s.AddToLibrary(ctx, typ, tmdbID)
	case typ == "tv":
		media, seasons, err = s.monitorShow(ctx, tmdbID, seasons, choice)
	default:
		media, err = s.monitorMovie(ctx, tmdbID)
	}
	if err != nil {
		return media, err
	}
	status := store.RequestApproved
	if !who.Approved {
		status = store.RequestPending
	}
	req := store.Request{MediaID: media.ID, Seasons: seasons, Monitor: choice, RequestedBy: who.Name, UserID: who.ID, Status: status}
	if err := s.Store.AddRequest(ctx, &req); err != nil {
		return media, err
	}
	s.Log.Info("requested", "title", media.Title, "seasons", seasons, "by", who.Name, "status", status)
	detail := "by " + who.Name
	text := requestText(who.Name, requestPart(seasons, choice))
	if len(seasons) > 0 {
		detail = seasonList(seasons) + " · " + detail
	} else if choice != "" {
		detail = monitorNames[choice] + " · " + detail
	}
	if status == store.RequestPending {
		detail += " · waiting for approval"
	}
	pending := int64(0)
	if status == store.RequestPending {
		pending = req.ID
	}
	s.tell(ctx, EventRequested, media, detail, telling{text: text, pending: pending})
	if who.Approved {
		s.Enqueue(media.ID)
	}
	return s.Store.Media(ctx, media.ID)
}

// ErrDecided is returned for a request that no longer waits for approval.
var ErrDecided = errors.New("this request is no longer waiting for approval")

// DecideRequest approves or declines a pending request.
func (s *Service) DecideRequest(ctx context.Context, id int64, approve bool, by string) (store.Request, error) {
	return s.decide(ctx, id, approve, by, "")
}

// DeclineRequest declines with a reason for who asked, which may be empty.
func (s *Service) DeclineRequest(ctx context.Context, id int64, by, reason string) (store.Request, error) {
	return s.decide(ctx, id, false, by, reason)
}

func (s *Service) decide(ctx context.Context, id int64, approve bool, by, reason string) (store.Request, error) {
	req, err := s.Store.Request(ctx, id)
	if err != nil {
		return req, err
	}
	// Somebody can have decided since the page or the email was made.
	if req.Status != store.RequestPending {
		return req, ErrDecided
	}
	m, err := s.Store.Media(ctx, req.MediaID)
	if err != nil {
		return req, err
	}
	if !approve {
		req.Status, req.DecidedBy, req.Reason = store.RequestDeclined, by, reason
		if err := s.Store.DeclineRequest(ctx, id, by, reason); err != nil {
			return req, err
		}
		// Others can have asked for the same title; this isn't about theirs.
		s.tell(ctx, EventDeclined, m, "requested by "+req.RequestedBy+" · declined by "+by,
			telling{text: "Requested by " + req.RequestedBy + ", declined by " + by + ".", note: reason, page: "requests", only: req.UserID})
		return req, nil
	}
	if m.Type == "tv" {
		_, _, err = s.monitorShow(ctx, m.TMDBID, req.Seasons, req.Monitor)
	} else {
		_, err = s.monitorMovie(ctx, m.TMDBID)
	}
	if err != nil {
		return req, err
	}
	req.Status, req.DecidedBy = store.RequestApproved, by
	if err := s.Store.SetRequestStatus(ctx, id, req.Status, by); err != nil {
		return req, err
	}
	s.event(ctx, EventApproved, m, "requested by "+req.RequestedBy+" · approved by "+by,
		"Requested by "+req.RequestedBy+", approved by "+by+".")
	s.Enqueue(m.ID)
	return req, nil
}

// MonitorMedia switches monitoring of a title on and searches for it right
// away. Of a series, that is what was monitored before; MonitorSeries takes
// a choice. A movie that is still missing is recorded as a request of who, so
// they hear about it when it's ready.
func (s *Service) MonitorMedia(ctx context.Context, mediaID int64, who Requester) error {
	m, err := s.Store.Media(ctx, mediaID)
	if err != nil {
		return err
	}
	if err := s.Store.SetMonitored(ctx, m.ID, true); err != nil {
		return err
	}
	if m.Type == "movie" && !m.HasFile {
		if err := s.recordRequest(ctx, m, 0, who); err != nil {
			return err
		}
	}
	s.Enqueue(m.ID)
	return nil
}

// MonitorSeasons does the same for seasons of a series, next to what is
// monitored of it already. seer only looks at monitored series, so one that is
// off is switched on, for these seasons only: not for what it was set to
// before, nor for new seasons.
func (s *Service) MonitorSeasons(ctx context.Context, mediaID int64, seasons []int, who Requester) error {
	m, err := s.Store.Media(ctx, mediaID)
	if err != nil {
		return err
	}
	eps, err := s.Store.Episodes(ctx, m.ID)
	if err != nil {
		return err
	}
	var ids []int64
	for _, season := range seasons {
		n := len(ids)
		for _, e := range eps {
			if e.Season == season {
				ids = append(ids, e.ID)
			}
		}
		if len(ids) == n {
			return store.ErrNotFound
		}
	}
	if err := s.Store.MonitorEpisodes(ctx, m.ID, ids, store.NewNone, !m.Monitored); err != nil {
		return err
	}
	for _, season := range seasons {
		// Specials are not searched, so they are nothing to wait for.
		if season > 0 && slices.ContainsFunc(eps, func(e store.Episode) bool { return e.Season == season && !e.HasFile }) {
			if err := s.recordRequest(ctx, m, season, who); err != nil {
				return err
			}
		}
	}
	s.Enqueue(m.ID)
	return nil
}

// MonitorEpisode switches one episode of a series on or off. Of a series that
// is off it switches on that episode only, as MonitorSeasons does.
func (s *Service) MonitorEpisode(ctx context.Context, mediaID, episodeID int64, on bool) error {
	m, err := s.Store.Media(ctx, mediaID)
	if err != nil {
		return err
	}
	eps, err := s.Store.Episodes(ctx, m.ID)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(eps, func(e store.Episode) bool { return e.ID == episodeID }) {
		return store.ErrNotFound
	}
	if !on {
		return s.Store.SetEpisodeMonitored(ctx, episodeID, false)
	}
	if err := s.Store.MonitorEpisodes(ctx, m.ID, []int64{episodeID}, store.NewNone, !m.Monitored); err != nil {
		return err
	}
	s.Enqueue(m.ID)
	return nil
}

// recordRequest adds an approved request, unless who already has one.
func (s *Service) recordRequest(ctx context.Context, m store.Media, season int, who Requester) error {
	if has, err := s.Store.HasRequest(ctx, m.ID, who.ID, season); err != nil || has {
		return err
	}
	req := store.Request{MediaID: m.ID, RequestedBy: who.Name, UserID: who.ID, Status: store.RequestApproved}
	detail := "by " + who.Name
	if season > 0 {
		req.Seasons = []int{season}
		detail = seasonList(req.Seasons) + " · " + detail
	}
	if err := s.Store.AddRequest(ctx, &req); err != nil {
		return err
	}
	s.event(ctx, EventRequested, m, detail, requestText(who.Name, requestPart(req.Seasons, "")))
	return nil
}

func seasonList(seasons []int) string {
	parts := make([]string, len(seasons))
	for i, n := range seasons {
		parts[i] = strconv.Itoa(n)
	}
	if len(parts) == 1 {
		return "season " + parts[0]
	}
	return "seasons " + strings.Join(parts, ", ")
}

func (s *Service) monitorMovie(ctx context.Context, tmdbID int64) (store.Media, error) {
	m, err := s.TMDB().Movie(ctx, tmdbID)
	if err != nil {
		return store.Media{}, err
	}
	fresh := s.isNew(ctx, "movie", tmdbID)
	media := store.Media{Type: "movie", TMDBID: m.ID, IMDBID: m.IMDBID, Title: m.Title, OriginalTitle: m.OriginalTitle,
		OriginalLanguage: m.OriginalLang, Runtime: m.Runtime,
		Year: m.Year(), Overview: m.Overview, PosterPath: m.PosterPath, BackdropPath: m.BackdropPath,
		ReleaseDate: m.ReleaseDate, Monitored: true}
	if err := s.Store.UpsertMedia(ctx, &media); err != nil {
		return media, err
	}
	if fresh {
		s.linkFiles(ctx, media)
	}
	return media, s.Store.SetMonitored(ctx, media.ID, true)
}

func (s *Service) isNew(ctx context.Context, typ string, tmdbID int64) bool {
	_, err := s.Store.MediaByTMDB(ctx, typ, tmdbID)
	return errors.Is(err, store.ErrNotFound)
}

// AddToLibrary adds a movie or show without monitoring or searching, so it
// can be tracked (and requested later). Files that Jellyfin has of it are there
// at once.
func (s *Service) AddToLibrary(ctx context.Context, typ string, tmdbID int64) (store.Media, error) {
	fresh := s.isNew(ctx, typ, tmdbID)
	m, err := s.addTitle(ctx, typ, tmdbID)
	if err != nil || !fresh {
		return m, err
	}
	s.linkFiles(ctx, m)
	return s.Store.Media(ctx, m.ID)
}

// addTitle does so without looking for files.
func (s *Service) addTitle(ctx context.Context, typ string, tmdbID int64) (store.Media, error) {
	if existing, err := s.Store.MediaByTMDB(ctx, typ, tmdbID); err == nil {
		return existing, nil
	}
	if typ == "tv" {
		m, _, err := s.refreshShow(ctx, tmdbID)
		if err != nil {
			return m, err
		}
		if err := s.Store.SetMonitored(ctx, m.ID, false); err != nil {
			return m, err
		}
		return s.Store.Media(ctx, m.ID)
	}
	mv, err := s.TMDB().Movie(ctx, tmdbID)
	if err != nil {
		return store.Media{}, err
	}
	media := store.Media{Type: "movie", TMDBID: mv.ID, IMDBID: mv.IMDBID, Title: mv.Title, OriginalTitle: mv.OriginalTitle,
		OriginalLanguage: mv.OriginalLang, Runtime: mv.Runtime,
		Year: mv.Year(), Overview: mv.Overview, PosterPath: mv.PosterPath, BackdropPath: mv.BackdropPath,
		ReleaseDate: mv.ReleaseDate, Monitored: false}
	if err := s.Store.UpsertMedia(ctx, &media); err != nil {
		return media, err
	}
	return s.Store.Media(ctx, media.ID)
}

// RequestShow adds a show (and the given seasons, or all regular seasons
// when none are given) and starts searching.
func (s *Service) RequestShow(ctx context.Context, tmdbID int64, seasons []int, user string) (store.Media, error) {
	return s.Request(ctx, "tv", tmdbID, seasons, "", Requester{ID: user, Name: user, Approved: true})
}

// monitorShow adds seasons, or a Monitor choice, to what is monitored of a
// show. When the show was off, what it was set to before is forgotten: only
// what is asked for now should be downloaded.
func (s *Service) monitorShow(ctx context.Context, tmdbID int64, seasons []int, choice string) (store.Media, []int, error) {
	fresh := s.isNew(ctx, "tv", tmdbID)
	media, show, err := s.refreshShow(ctx, tmdbID)
	if err != nil {
		return media, seasons, err
	}
	if fresh {
		s.linkFiles(ctx, media)
	}
	current, err := s.Store.Media(ctx, media.ID)
	if err != nil {
		return media, seasons, err
	}
	if choice != "" {
		_, err := s.applyChoice(ctx, media.ID, choice, !current.Monitored)
		return media, seasons, err
	}
	if !current.Monitored {
		if err := s.Store.MonitorEpisodes(ctx, media.ID, nil, store.NewSeasons, true); err != nil {
			return media, seasons, err
		}
	}
	if len(seasons) == 0 {
		for _, sn := range show.Seasons {
			if sn.SeasonNumber > 0 {
				seasons = append(seasons, sn.SeasonNumber)
			}
		}
	}
	if err := s.Store.SetMonitored(ctx, media.ID, true); err != nil {
		return media, seasons, err
	}
	return media, seasons, s.Store.MonitorSeasons(ctx, media.ID, seasons)
}

// refreshShow stores show metadata and all its episodes.
func (s *Service) refreshShow(ctx context.Context, tmdbID int64) (store.Media, tmdb.Show, error) {
	client := s.TMDB()
	show, err := client.Show(ctx, tmdbID)
	if err != nil {
		return store.Media{}, show, err
	}
	media := store.Media{Type: "tv", TMDBID: show.ID, IMDBID: show.ExternalIDs.IMDBID, TVDBID: show.ExternalIDs.TVDBID,
		Title: show.Name, OriginalTitle: show.OriginalName, OriginalLanguage: show.OriginalLang, Year: show.Year(), Overview: show.Overview,
		PosterPath: show.PosterPath, BackdropPath: show.BackdropPath, ReleaseDate: show.FirstAirDate}
	if err := s.Store.UpsertMedia(ctx, &media); err != nil {
		return media, show, err
	}
	// Episodes that appear later (new episodes, new seasons) of a monitored
	// show are monitored when their season is, or as monitorsNew decides.
	prev, _ := s.Store.Episodes(ctx, media.ID)
	known := map[[2]int]bool{}
	monSeason := map[int]bool{}
	maxSeason := 0
	for _, e := range prev {
		known[[2]int{e.Season, e.Episode}] = true
		if e.Monitored {
			monSeason[e.Season] = true
		}
		maxSeason = max(maxSeason, e.Season)
	}
	current, _ := s.Store.Media(ctx, media.ID)
	fresh := 0
	for _, sn := range show.Seasons {
		season, err := client.Season(ctx, tmdbID, sn.SeasonNumber)
		if err != nil {
			return media, show, fmt.Errorf("season %d: %w", sn.SeasonNumber, err)
		}
		for _, ep := range season.Episodes {
			e := store.Episode{MediaID: media.ID, Season: ep.SeasonNumber, Episode: ep.EpisodeNumber, Title: ep.Name, AirDate: ep.AirDate, Runtime: ep.Runtime}
			if len(prev) > 0 && !known[[2]int{e.Season, e.Episode}] {
				fresh++
			}
			if len(prev) > 0 && current.Monitored && !known[[2]int{e.Season, e.Episode}] {
				e.Monitored = s.monitorsNew(current, e, monSeason[e.Season], maxSeason)
			}
			if err := s.Store.UpsertEpisode(ctx, &e); err != nil {
				return media, show, err
			}
		}
	}
	if fresh > 0 {
		s.Log.Info("new episodes known", "media", media.Title, "count", fresh)
	}
	return media, show, nil
}

// ---------------------------------------------------------------- searching

// searchTimeout is how long an indexer gets. FlareSolverr often needs 10 to 30
// seconds for a page.
const searchTimeout = 55 * time.Second

// SearchReleases queries all indexers that support the media type in
// parallel and returns de-duplicated releases.
func (s *Service) SearchReleases(ctx context.Context, q indexer.Query) ([]release.Release, []error) {
	return together(s.searchEach(ctx, q, "", nil))
}

// together makes one list of what the indexers answered, and one of what went
// wrong.
func together(each []IndexerSearch) ([]release.Release, []error) {
	var all []release.Release
	var errs []error
	for _, r := range each {
		if r.Err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", r.Indexer, r.Err))
		}
		all = append(all, r.Releases...)
	}
	return dedupe(all), errs
}

// IndexerSearch is one query to one indexer, with what came of it.
type IndexerSearch struct {
	Indexer  string
	Query    indexer.Query
	Releases []release.Release
	Took     time.Duration
	Solves   []indexer.Solve // pages that went through FlareSolverr
	Err      error
}

// searchEach queries all indexers that support the media type in parallel, or
// only the one with the name. After each indexer that is done, on (which may be
// nil) gets what there is so far and which indexers are still busy, one call at
// a time.
func (s *Service) searchEach(ctx context.Context, q indexer.Query, only string, on func(done []IndexerSearch, waiting []string)) []IndexerSearch {
	// Season packs are often named "Season 1" or "Season 01" instead of "S01".
	// Text-only indexers and Torznab look for whole words, so they get those as
	// extra queries. Duplicates (same info hash) are removed.
	var alt []indexer.Query
	if q.Type == "tv" && q.Season > 0 && q.Episode == 0 && q.Text == "" {
		formats := []string{"%s Season %d"}
		if q.Season < 10 {
			formats = append(formats, "%s Season %02d")
		}
		for _, f := range formats {
			a := q
			a.Text = fmt.Sprintf(f, indexer.SearchText(indexer.Query{Type: "tv", Title: q.Title}), q.Season)
			alt = append(alt, a)
		}
	}
	began := time.Now()
	var wg sync.WaitGroup
	var mu sync.Mutex // for out, busy and on
	var out []IndexerSearch
	var names []string
	busy := map[string]int{} // queries still going per indexer
	type job struct {
		ix indexer.Indexer
		r  IndexerSearch
	}
	var jobs []job
	for _, ix := range s.Indexers() {
		if !ix.Supports(q.Type) || only != "" && !strings.EqualFold(only, ix.Name()) {
			continue
		}
		queries := []indexer.Query{q}
		_, torznab := ix.(*indexer.Torznab)
		if t, ok := ix.(indexer.TextOnly); torznab || ok && t.TextOnly() {
			queries = append(queries, alt...)
		}
		for _, q := range queries {
			jobs = append(jobs, job{ix, IndexerSearch{Indexer: ix.Name(), Query: q}})
		}
		if busy[ix.Name()] == 0 {
			names = append(names, ix.Name())
		}
		busy[ix.Name()] += len(queries)
	}
	out = make([]IndexerSearch, len(jobs))
	for i, j := range jobs {
		wg.Go(func() {
			cctx, cancel := context.WithTimeout(ctx, searchTimeout)
			defer cancel()
			cctx, trace := indexer.WithTrace(cctx)
			start := time.Now()
			r := j.r
			r.Releases, r.Err = j.ix.Search(cctx, r.Query)
			r.Took, r.Solves = time.Since(start), trace.Solves()
			s.health.record(r.Indexer, len(r.Releases), r.Took, r.Err, s.Now().UTC())
			if r.Err != nil {
				s.Log.Warn("indexer search failed", "indexer", r.Indexer, "err", r.Err)
			}
			mu.Lock()
			defer mu.Unlock()
			out[i] = r
			busy[r.Indexer]--
			if on == nil || busy[r.Indexer] > 0 {
				return
			}
			var done []IndexerSearch
			for _, r := range out { // in the order of the indexers, not of the answers
				if r.Indexer != "" && busy[r.Indexer] == 0 {
					done = append(done, r)
				}
			}
			on(done, slices.DeleteFunc(slices.Clone(names), func(n string) bool { return busy[n] == 0 }))
		})
	}
	wg.Wait()
	s.noteSearch(q, time.Since(began), out)
	return out
}

// withDetails fills in what a title was made in and how long a movie is when
// that isn't known yet: titles from before seer kept it don't have it.
func (s *Service) withDetails(ctx context.Context, m store.Media) store.Media {
	c := s.TMDB()
	language := m.OriginalLanguage == "" && slices.Contains(s.Settings().Profile.Languages, release.LanguageOriginal)
	runtime := m.Type == "movie" && m.Runtime == 0
	if c == nil || c.APIKey == "" {
		return m
	}
	m = s.withAltTitles(ctx, c, m)
	if !language && !runtime {
		return m
	}
	var err error
	lang, minutes := "", 0
	if m.Type == "tv" {
		var show tmdb.Show
		show, err = c.Show(ctx, m.TMDBID)
		lang = show.OriginalLang
	} else {
		var mv tmdb.Movie
		mv, err = c.Movie(ctx, m.TMDBID)
		lang, minutes = mv.OriginalLang, mv.Runtime
	}
	if err != nil {
		s.Log.Debug("title details", "media", m.Title, "err", err)
		return m
	}
	if m.OriginalLanguage == "" && lang != "" {
		m.OriginalLanguage = lang
		_ = s.Store.SetOriginalLanguage(ctx, m.ID, lang)
	}
	if runtime && minutes > 0 {
		m.Runtime = minutes
		_ = s.Store.SetRuntime(ctx, m.ID, minutes)
	}
	return m
}

// altTitlesAge is how old the other titles may be before TMDB is asked again.
const altTitlesAge = 30 * 24 * time.Hour

func (s *Service) withAltTitles(ctx context.Context, c *tmdb.Client, m store.Media) store.Media {
	now := s.Now()
	if m.AltTitlesAt != nil && now.Sub(*m.AltTitlesAt) < altTitlesAge {
		return m
	}
	titles, err := c.AlternativeTitles(ctx, m.Type, m.TMDBID)
	if err != nil {
		s.Log.Debug("alternative titles", "media", m.Title, "err", err)
		return m
	}
	// Those that differ only in spaces or signs are the same to people, and
	// releases aren't named in other scripts.
	key := func(t string) string { return strings.ReplaceAll(release.TitleKey(t), " ", "") }
	keys := map[string]bool{key(m.Title): true, key(m.OriginalTitle): true}
	m.AltTitles = slices.DeleteFunc(titles, func(t string) bool {
		k := key(t)
		drop := keys[k] || k == "" || strings.ContainsFunc(t, func(r rune) bool { return unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r) })
		keys[k] = true
		return drop
	})
	m.AltTitlesAt = &now
	_ = s.Store.SetAltTitles(ctx, m.ID, m.AltTitles, now)
	return m
}

// altTitles are the other titles of m that no other title in the library has.
func (s *Service) altTitles(m store.Media) []string {
	if len(m.AltTitles) == 0 {
		return nil
	}
	all, err := s.Store.ListMedia(context.Background())
	if err != nil {
		return nil
	}
	taken := map[string]bool{}
	for _, o := range all {
		if o.ID != m.ID {
			for _, t := range append([]string{o.Title, o.OriginalTitle}, o.AltTitles...) {
				taken[release.TitleKey(t)] = true
			}
		}
	}
	return slices.DeleteFunc(slices.Clone(m.AltTitles), func(t string) bool { return taken[release.TitleKey(t)] })
}

func (s *Service) target(m store.Media, season, episode int) release.Target {
	titles := []string{m.Title}
	if m.OriginalTitle != "" && m.OriginalTitle != m.Title {
		titles = append(titles, m.OriginalTitle)
	}
	t := release.Target{Type: m.Type, Titles: titles, AltTitles: s.altTitles(m), Year: m.Year, IMDBID: m.IMDBID, Season: season, Episode: episode,
		Resolutions: m.Resolutions, OriginalLanguage: m.OriginalLanguage, Runtime: m.Runtime}
	if m.Type == "tv" {
		eps, _ := s.Store.Episodes(context.Background(), m.ID)
		t.Runtime = tvRuntime(eps, season, episode)
		t.Resolutions = s.tvQuality(m, eps).of(season, episode)
	}
	return t
}

// tvRuntime is how long an episode is in minutes, or with episode 0 its whole
// season. An episode of unknown length counts as the average of its season,
// else of the series, else as release.EpisodeRuntime. 0 means that seer
// doesn't know the season.
func tvRuntime(eps []store.Episode, season, episode int) int {
	average := func(only bool, def int) int {
		sum, n := 0, 0
		for _, e := range eps {
			if e.Runtime > 0 && (e.Season == season || !only && e.Season > 0) {
				sum, n = sum+e.Runtime, n+1
			}
		}
		if n == 0 {
			return def
		}
		return sum / n
	}
	usual := average(true, average(false, release.EpisodeRuntime))
	total := 0
	for _, e := range eps {
		if e.Season == season && (episode == 0 || e.Episode == episode) {
			if e.Runtime > 0 {
				total += e.Runtime
			} else {
				total += usual
			}
		}
	}
	if total == 0 && episode > 0 {
		return usual
	}
	return total
}

func (s *Service) query(m store.Media, season, episode int) indexer.Query {
	return indexer.Query{Type: m.Type, Title: m.Title, Year: m.Year, IMDBID: m.IMDBID, TVDBID: m.TVDBID, Season: season, Episode: episode}
}

// evaluate scores releases for a target and marks blocklisted/known ones.
func (s *Service) evaluate(ctx context.Context, rs []release.Release, mediaID int64, t release.Target) []release.Scored {
	return s.evaluateBy(ctx, rs, mediaID, t, s.Settings().Profile)
}

// evaluateBy is evaluate with another profile than that of the settings.
func (s *Service) evaluateBy(ctx context.Context, rs []release.Release, mediaID int64, t release.Target, p config.Profile) []release.Scored {
	out := make([]release.Scored, 0, len(rs))
	for _, r := range rs {
		sc := release.Evaluate(r, t, p)
		if r.InfoHash == "" {
			if r.PageURL == "" {
				sc.Rejected = append(sc.Rejected, "no info hash")
			} else if blocked, _ := s.Store.NameBlocked(ctx, release.Normalize(r.Title)); blocked {
				sc.Rejected = append(sc.Rejected, "blocklisted by name")
			}
		} else if blocked, _ := s.Store.Blocked(ctx, strings.ToLower(r.InfoHash)); blocked {
			sc.Rejected = append(sc.Rejected, "blocklisted")
		} else if wrong, _ := s.Store.BlockedFor(ctx, strings.ToLower(r.InfoHash), mediaID); wrong {
			sc.Rejected = append(sc.Rejected, "moved to another title before")
		} else if blocked, _ := s.Store.NameBlocked(ctx, release.Normalize(r.Title)); blocked {
			sc.Rejected = append(sc.Rejected, "blocklisted by name")
		}
		out = append(out, sc)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Accepted() != out[j].Accepted() {
			return out[i].Accepted()
		}
		return out[i].Score > out[j].Score
	})
	return out
}

// evaluateToGrab is evaluate for when seer picks by itself. The best release
// may still need its info hash looked up, and be a blocked one after all. What it
// finds is kept in rs, for when the next episode is picked from the same list.
func (s *Service) evaluateToGrab(ctx context.Context, rs []release.Release, mediaID int64, t release.Target) []release.Scored {
	for tries := 0; ; tries++ {
		scored := s.evaluate(ctx, rs, mediaID, t)
		if len(scored) == 0 || !scored[0].Accepted() || scored[0].InfoHash != "" {
			return scored
		}
		best := scored[0].Release
		var err error
		if tries < 5 { // a site that is down has more of them
			if best, err = s.resolve(ctx, best); err != nil {
				s.Log.Warn("release page", "indexer", best.Indexer, "release", best.Title, "err", err)
			}
		}
		if best.InfoHash == "" {
			rs = slices.DeleteFunc(slices.Clone(rs), func(r release.Release) bool {
				return r.InfoHash == "" && (tries >= 5 || r.PageURL == best.PageURL)
			})
			continue
		}
		for i := range rs {
			if rs[i].PageURL == best.PageURL && rs[i].Indexer == best.Indexer {
				rs[i] = best
			}
		}
	}
}

// resolve looks up the magnet and info hash of a release that has only a page.
func (s *Service) resolve(ctx context.Context, r release.Release) (release.Release, error) {
	for _, ix := range s.Indexers() {
		if res, ok := ix.(indexer.Resolver); ok && ix.Name() == r.Indexer {
			ctx, cancel := context.WithTimeout(ctx, searchTimeout)
			defer cancel()
			return res.Resolve(ctx, r)
		}
	}
	return r, fmt.Errorf("%s is off", r.Indexer)
}

// SearchTitles are the other titles that someone can search with.
func (s *Service) SearchTitles(ctx context.Context, mediaID int64) ([]string, error) {
	m, err := s.Store.Media(ctx, mediaID)
	if err != nil {
		return nil, err
	}
	out := s.altTitles(s.withDetails(ctx, m))
	if out == nil {
		out = []string{}
	}
	return out[:min(len(out), 6)], nil
}

// SearchState is what a search has found so far.
type SearchState struct {
	Releases []release.Scored `json:"releases"`
	Errors   []string         `json:"errors"`
	Sites    int              `json:"sites"`   // how many are asked
	Waiting  []string         `json:"waiting"` // those that haven't answered yet; empty when it is done
}

// ManualSearch returns scored releases for a movie, a season (episode 0) or
// an episode, best first. Rejected releases are included with reasons.
// A non-empty text replaces the title in the query (and drops the IMDb id),
// for releases named differently from TMDB. A non-empty title is one of the
// other titles of the media, to search with instead of its own.
//
// on (which may be nil) gets the state each time an indexer is done, the last
// one included. The search goes on when ctx ends: a site that is getting past
// Cloudflare's check then has its cookies for the next search, and it isn't
// taken for one that failed.
func (s *Service) ManualSearch(ctx context.Context, mediaID int64, season, episode int, text, title string, on func(SearchState)) (SearchState, error) {
	m, err := s.Store.Media(ctx, mediaID)
	if err != nil {
		return SearchState{}, err
	}
	m = s.withDetails(ctx, m)
	ctx = context.WithoutCancel(ctx)
	target := s.target(m, season, episode)
	st := SearchState{Releases: []release.Scored{}, Errors: []string{}, Waiting: []string{}}
	s.searchEach(ctx, s.manualQuery(m, season, episode, text, title), "", func(done []IndexerSearch, waiting []string) {
		rs, errs := together(done)
		sites := map[string]bool{}
		for _, d := range done {
			sites[d.Indexer] = true
		}
		st = SearchState{Releases: s.evaluate(ctx, rs, m.ID, target), Errors: errStrings(errs), Sites: len(sites) + len(waiting), Waiting: waiting}
		if on != nil {
			on(st)
		}
	})
	if st.Sites == 0 && on != nil { // no indexers
		on(st)
	}
	return st, nil
}

func (s *Service) manualQuery(m store.Media, season, episode int, text, title string) indexer.Query {
	q := s.query(m, season, episode)
	if text = strings.TrimSpace(text); text != "" {
		// Custom text is sent as-is to text indexers; EZTV and YTS keep
		// looking up the IMDb id.
		q.Text = text
	} else if slices.Contains(m.AltTitles, title) {
		// By IMDb id it would find the same as before.
		q.Title, q.IMDBID, q.TVDBID = title, "", 0
	}
	return q
}

func errStrings(errs []error) []string {
	out := []string{}
	for _, e := range errs {
		out = append(out, e.Error())
	}
	return out
}

// Grab sends a release that seer picked by itself to qBittorrent and records the download.
func (s *Service) Grab(ctx context.Context, m store.Media, r release.Release, score int, resolution string, season *int, episodes []int) (store.Download, error) {
	return s.grab(ctx, m, r, score, resolution, season, episodes, false, true)
}

// grab is Grab, also for a release that replaces files (upgrade) or that
// somebody picked (not auto).
func (s *Service) grab(ctx context.Context, m store.Media, r release.Release, score int, resolution string, season *int, episodes []int, upgrade, auto bool) (store.Download, error) {
	if r.InfoHash == "" && r.PageURL != "" {
		var err error
		if r, err = s.resolve(ctx, r); err != nil {
			return store.Download{}, err
		}
	}
	if r.InfoHash == "" {
		return store.Download{}, errors.New("this download can't be tracked, because it has no info hash")
	}
	link := r.Magnet
	if link == "" {
		link = r.TorrentURL
	}
	if link == "" {
		return store.Download{}, errors.New("this download has no link")
	}
	st := s.Settings()
	savePath, category := st.Paths.MoviesSavePath, st.QBittorrent.MovieCategory
	if m.Type == "tv" {
		savePath, category = st.Paths.TVSavePath, st.QBittorrent.TVCategory
	}
	hash := strings.ToLower(r.InfoHash)
	// If qBittorrent already has this torrent (e.g. added by hand, or seer
	// lost track of it), adopt it instead of adding a duplicate.
	existing := ""
	if ts, err := s.Torrent().Torrents(ctx, ""); err == nil {
		if t, ok := qbit.Index(ts)[hash]; ok {
			existing = strings.ToLower(t.Hash)
			s.Log.Info("release already in qBittorrent, tracking it", "release", r.Title)
		}
	}
	if existing == "" {
		if err := s.checkSpace(ctx, m.Type, r.Size); err != nil {
			return store.Download{}, err
		}
		err := s.Torrent().Add(ctx, link, qbit.AddOptions{
			SavePath: savePath,
			Category: category,
			Tags:     []string{"seer", "seer-" + strconv.FormatInt(m.ID, 10)},
		})
		if err != nil {
			return store.Download{}, err
		}
	}
	d := store.Download{MediaID: m.ID, Season: season, Episodes: episodes, Title: r.Title, Indexer: r.Indexer,
		InfoHash: hash, Size: r.Size, Resolution: resolution, Score: score,
		Status: store.DownloadDownloading, SavePath: savePath, Upgrade: upgrade, Upgradable: auto && st.Profile.Upgrades}
	if err := s.Store.AddDownload(ctx, &d); err != nil {
		return d, err
	}
	if existing != "" && existing != hash {
		d.ClientHash = existing
		if err := s.Store.UpdateDownload(ctx, &d); err != nil {
			s.Log.Warn("remember the id in qBittorrent", "release", d.Title, "err", err)
		}
	}
	s.Log.Info("grabbed release", "media", m.Title, "release", r.Title, "indexer", r.Indexer, "size", gigabytes(uint64(max(r.Size, 0))),
		"seeders", r.Seeders, "score", score, "upgrade", upgrade)
	detail := epLabel(season, episodes) + r.Title + " · " + r.Indexer
	if upgrade {
		s.note(ctx, EventGrabbed, m, detail+noteReplaces)
		return d, nil
	}
	s.space.forget(m.ID)
	s.event(ctx, EventGrabbed, m, detail, downloadPart(season, episodes, r.Title))
	return d, nil
}

// GrabRelease is the manual grab entry point used by the API. With replace the
// files there are now go once the new ones are in; otherwise both stay.
func (s *Service) GrabRelease(ctx context.Context, mediaID int64, r release.Release, season, episode int, replace bool) (store.Download, error) {
	m, err := s.Store.Media(ctx, mediaID)
	if err != nil {
		return store.Download{}, err
	}
	sc := release.Evaluate(r, s.target(m, season, episode), s.Settings().Profile)
	var sn *int
	var eps []int
	if m.Type == "tv" {
		sn = &season
		if episode > 0 {
			eps = sc.Info.Episodes
			if len(eps) == 0 {
				eps = []int{episode}
			}
		} else {
			missing, _ := s.missingEpisodes(ctx, m.ID, season, false)
			eps = missing
		}
	}
	if replace {
		files, err := s.CurrentFiles(ctx, m, season, episode)
		if err != nil {
			return store.Download{}, err
		}
		replace = len(files) > 0
		if replace && m.Type == "tv" && episode == 0 {
			if eps, err = s.airedEpisodes(ctx, m.ID, season); err != nil {
				return store.Download{}, err
			}
		}
	}
	return s.grab(ctx, m, r, sc.Score, sc.Info.Resolution, sn, eps, replace, false)
}

func (s *Service) airedEpisodes(ctx context.Context, mediaID int64, season int) ([]int, error) {
	eps, err := s.Store.Episodes(ctx, mediaID)
	if err != nil {
		return nil, err
	}
	out, today := []int{}, s.Now().UTC().Format("2006-01-02")
	for _, e := range eps {
		if e.Season == season && e.AirDate != "" && e.AirDate <= today {
			out = append(out, e.Episode)
		}
	}
	return out, nil
}

var activeStatuses = []string{store.DownloadQueued, store.DownloadDownloading, store.DownloadCompleted}

// missingEpisodes lists episodes of a season that have no file and no
// active download. When onlyMonitored, unmonitored episodes are skipped.
// Episodes that have not aired yet are always skipped.
func (s *Service) missingEpisodes(ctx context.Context, mediaID int64, season int, onlyMonitored bool) ([]int, error) {
	eps, err := s.Store.Episodes(ctx, mediaID)
	if err != nil {
		return nil, err
	}
	covered, err := s.coveredEpisodes(ctx, mediaID)
	if err != nil {
		return nil, err
	}
	today := s.Now().UTC().Format("2006-01-02")
	var out []int
	for _, e := range eps {
		if e.Season != season || e.HasFile || (onlyMonitored && !e.Monitored) {
			continue
		}
		if e.AirDate == "" || e.AirDate > today {
			continue
		}
		if covered[[2]int{e.Season, e.Episode}] {
			continue
		}
		out = append(out, e.Episode)
	}
	return out, nil
}

func (s *Service) coveredEpisodes(ctx context.Context, mediaID int64) (map[[2]int]bool, error) {
	dls, err := s.Store.Downloads(ctx, mediaID, activeStatuses...)
	if err != nil {
		return nil, err
	}
	out := map[[2]int]bool{}
	for _, d := range dls {
		if d.Season == nil {
			continue
		}
		for _, e := range d.Episodes {
			out[[2]int{*d.Season, e}] = true
		}
	}
	return out, nil
}

// SearchWanted searches all monitored, missing items.
func (s *Service) SearchWanted(ctx context.Context) {
	media, err := s.Store.ListMedia(ctx)
	if err != nil {
		s.Log.Error("list media", "err", err)
		return
	}
	for _, m := range media {
		if ctx.Err() != nil {
			return
		}
		if !m.Monitored {
			continue
		}
		if err := s.SearchMedia(ctx, m.ID); err != nil {
			s.Log.Warn("search failed", "media", m.Title, "err", err)
		}
	}
}

// SearchMedia looks for and grabs the best release(s) for one item.
func (s *Service) SearchMedia(ctx context.Context, mediaID int64) error {
	s.outcomes.begin(mediaID)
	defer s.outcomes.end(mediaID)
	s.searchMu.Lock()
	defer s.searchMu.Unlock()
	m, err := s.Store.Media(ctx, mediaID)
	if err != nil {
		return err
	}
	defer s.Store.TouchSearched(ctx, m.ID)
	return s.searchMissing(ctx, m, nil)
}

// searchMissing grabs what is missing of a title: from the releases found, or
// without those from what the indexers have. Without enough disk space it
// waits, see space.go.
func (s *Service) searchMissing(ctx context.Context, m store.Media, found []release.Release) error {
	search := s.searchShow
	if m.Type == "movie" {
		search = s.searchMovie
	}
	err := search(ctx, s.withDetails(ctx, m), found)
	var full *SpaceError
	if errors.As(err, &full) {
		s.waitForSpace(ctx, m, full)
		return nil
	}
	return err
}

func (s *Service) searchMovie(ctx context.Context, m store.Media, rs []release.Release) error {
	if m.HasFile {
		return nil
	}
	if active, err := s.Store.Downloads(ctx, m.ID, activeStatuses...); err != nil || len(active) > 0 {
		if err == nil {
			s.skipped(m, "it is downloading")
		}
		return err
	}
	if m.ReleaseDate != "" && m.ReleaseDate > s.Now().UTC().Format("2006-01-02") {
		s.skipped(m, "it comes out on "+m.ReleaseDate)
		return nil
	}
	if wait, until := s.awaitingDigital(ctx, m); wait {
		s.skipped(m, "it waits for the digital release: "+until)
		return nil
	}
	if err := s.checkSpace(ctx, m.Type, 0); err != nil {
		return err
	}
	s.skipped(m, "")
	feed := rs != nil
	var errs []error
	if !feed {
		rs, errs = s.SearchReleases(ctx, s.query(m, 0, 0))
	}
	scored := s.evaluateToGrab(ctx, rs, m.ID, s.target(m, 0, 0))
	if len(scored) == 0 || !scored[0].Accepted() {
		if !feed {
			s.Log.Info("no acceptable release", append([]any{"media", m.Title, "candidates", len(scored)}, whyNot(scored)...)...)
			s.outcomes.add(m.ID, outcomeOf(scored, errs))
		}
		return nil
	}
	best := scored[0]
	s.outcomes.forget(m.ID, 0)
	_, err := s.Grab(ctx, m, best.Release, best.Score, best.Info.Resolution, nil, nil)
	return err
}

func (s *Service) searchShow(ctx context.Context, m store.Media, found []release.Release) error {
	eps, err := s.Store.Episodes(ctx, m.ID)
	if err != nil {
		return err
	}
	seasons := map[int]bool{}
	for _, e := range eps {
		if e.Monitored && !e.HasFile && e.Season > 0 {
			seasons[e.Season] = true
		}
	}
	var order []int
	for sn := range seasons {
		order = append(order, sn)
	}
	sort.Ints(order)
	if found == nil {
		s.outcomes.keep(m.ID, order)
	}
	for _, sn := range order {
		if err := s.searchSeason(ctx, m, sn, eps, found); err != nil {
			var full *SpaceError
			if errors.As(err, &full) {
				return err
			}
			s.Log.Warn("season search failed", "media", m.Title, "season", sn, "err", err)
		}
	}
	return nil
}

func (s *Service) searchSeason(ctx context.Context, m store.Media, season int, all []store.Episode, rs []release.Release) error {
	missing, err := s.missingEpisodes(ctx, m.ID, season, true)
	if err != nil || len(missing) == 0 {
		return err
	}
	// A season pack only makes sense when the season has finished airing and
	// none of it is on disk or on its way.
	today := s.Now().UTC().Format("2006-01-02")
	total, haveOrActive, finished := 0, 0, true
	for _, e := range all {
		if e.Season != season {
			continue
		}
		total++
		if e.AirDate == "" || e.AirDate > today {
			finished = false
		}
	}
	haveOrActive = total - len(missing)
	sn := season

	if err := s.checkSpace(ctx, m.Type, 0); err != nil {
		return err
	}
	feed := rs != nil
	var errs []error
	if !feed {
		s.outcomes.forget(m.ID, season)
		rs, errs = s.SearchReleases(ctx, s.query(m, season, 0))
	}
	quality := s.tvQuality(m, all)
	grabPack := func() (bool, error) {
		t := s.target(m, season, 0)
		if t.Resolutions = quality.common(season, missing); len(t.Resolutions) == 0 {
			return false, nil
		}
		scored := s.evaluateToGrab(ctx, rs, m.ID, t)
		if len(scored) == 0 || !scored[0].Accepted() {
			return false, nil
		}
		best := scored[0]
		_, err := s.Grab(ctx, m, best.Release, best.Score, best.Info.Resolution, &sn, missing)
		return err == nil, err
	}
	pack, same := finished && haveOrActive == 0, quality.same(season, missing)
	if pack && same {
		if ok, err := grabPack(); ok || err != nil {
			return err
		}
	}

	// Single episodes, first from the season results, then (for a few
	// stragglers) with a dedicated episode search.
	remaining := map[int]bool{}
	for _, e := range missing {
		remaining[e] = true
	}
	grabFrom := func(rs []release.Release, ep int) (bool, error) {
		scored := s.evaluateToGrab(ctx, rs, m.ID, s.target(m, season, ep))
		for _, sc := range scored {
			if !sc.Accepted() {
				break
			}
			// Multi-episode releases cover several; only take them if all
			// their episodes are still missing.
			eps := sc.Info.Episodes
			if len(eps) == 0 {
				if !same {
					continue // a pack, which brings the other episodes too
				}
				eps = []int{ep}
			}
			ok := true
			for _, e := range eps {
				if !remaining[e] {
					ok = false
				}
			}
			ok = ok && (quality.same(season, eps) || slices.Contains(quality.common(season, eps), sc.Info.Resolution))
			if !ok {
				continue
			}
			if _, err := s.Grab(ctx, m, sc.Release, sc.Score, sc.Info.Resolution, &sn, eps); err != nil {
				return false, err
			}
			for _, e := range eps {
				delete(remaining, e)
			}
			return true, nil
		}
		return false, nil
	}
	var stragglers []int
	for _, ep := range missing {
		if !remaining[ep] {
			continue
		}
		ok, err := grabFrom(rs, ep)
		if err != nil {
			return err
		}
		if !ok {
			stragglers = append(stragglers, ep)
		}
	}
	// Episodes that want different qualities come one by one. Only when there
	// are none, a pack has to do that is good for all of them.
	if pack && !same && len(remaining) == len(missing) {
		if ok, err := grabPack(); ok || err != nil {
			return err
		}
	}
	if feed {
		return nil // the search has looked for them already
	}
	if len(stragglers) > 5 {
		s.noEpisodes(ctx, m, season, stragglers, rs)
		s.outcomes.add(m.ID, s.seasonOutcome(ctx, m, season, stragglers, rs, errs))
		return nil
	}
	var notFound []int
	every := slices.Clone(rs)
	for _, ep := range stragglers {
		if !remaining[ep] {
			continue
		}
		rs, failed := s.SearchReleases(ctx, s.query(m, season, ep))
		every, errs = append(every, rs...), append(errs, failed...)
		if ok, err := grabFrom(rs, ep); err != nil {
			return err
		} else if !ok {
			s.noEpisodes(ctx, m, season, []int{ep}, rs)
			notFound = append(notFound, ep)
		}
	}
	if len(notFound) > 0 {
		s.outcomes.add(m.ID, s.seasonOutcome(ctx, m, season, notFound, every, errs))
	}
	return nil
}

// noEpisodes logs that nothing fits for episodes, and why for the first.
func (s *Service) noEpisodes(ctx context.Context, m store.Media, season int, episodes []int, rs []release.Release) {
	scored := s.evaluate(ctx, rs, m.ID, s.target(m, season, episodes[0]))
	s.Log.Info("episodes without release", append([]any{"media", m.Title, "season", season, "episodes", episodes,
		"candidates", len(scored)}, whyNot(scored)...)...)
}

// ---------------------------------------------------------------- downloads

// strikeEvery is how often stalled torrents and failed imports get a strike.
const strikeEvery = 5 * time.Minute

// PollDownloads syncs active downloads with qBittorrent: progress, content
// checks, stall strikes, and importing finished downloads.
func (s *Service) PollDownloads(ctx context.Context) error {
	s.importMu.Lock()
	defer s.importMu.Unlock()
	dls, err := s.Store.Downloads(ctx, 0, store.DownloadQueued, store.DownloadDownloading, store.DownloadCompleted)
	if err != nil || len(dls) == 0 {
		return err
	}
	// List everything rather than filtering by hash: hybrid torrents are
	// listed under their v2 id, which seer only learns from this list.
	ts, err := s.Torrent().Torrents(ctx, "")
	if err != nil {
		return err
	}
	byHash := qbit.Index(ts)
	now := s.Now()
	for _, d := range dls {
		t, ok := byHash[d.InfoHash]
		if !ok && d.ClientHash != "" {
			t, ok = byHash[d.ClientHash]
		}
		if ok && !strings.EqualFold(t.Hash, d.InfoHash) {
			d.ClientHash = strings.ToLower(t.Hash)
		}
		strikeDue := d.StrikeCheckedAt == nil || now.Sub(*d.StrikeCheckedAt) >= strikeEvery
		switch {
		case d.Status == store.DownloadCompleted:
			// Finished but not imported yet (an earlier import failed): retry
			// on the strike schedule.
			if !strikeDue {
				continue
			}
			if ok {
				d.SavePath, d.ContentPath = t.SavePath, t.ContentPath
			}
			s.importOrStrike(ctx, &d, now)
		case !ok:
			// Give qBittorrent a moment to resolve a magnet before calling it gone.
			if now.Sub(d.AddedAt) < 2*time.Minute {
				continue
			}
			d.Status = store.DownloadRemoved
			d.Error = "Removed in qBittorrent"
			text := "Removed in qBittorrent."
			if part := downloadPart(d.Season, d.Episodes, d.Title); part != "" {
				text = part + " was removed in qBittorrent."
			}
			s.Log.Warn("download missing from qBittorrent, marking removed", "release", d.Title, "hash", d.InfoHash)
			s.mediaEvent(ctx, EventRemoved, d.MediaID, d.Title+noteGone, text)
		case t.Errored():
			reason := "qBittorrent reports an error"
			if t.State == "missingFiles" {
				reason = "qBittorrent can't find the files"
			}
			s.fail(ctx, &d, reason)
		default:
			d.Progress, d.ETA = t.Progress, t.ETA
			if t.ETA >= 8640000 { // qBittorrent's "infinity"
				d.ETA = -1
			}
			d.SavePath, d.ContentPath = t.SavePath, t.ContentPath
			if !d.FilesChecked {
				if reason := s.checkContent(ctx, d.QbitID()); reason != "" {
					s.fail(ctx, &d, reason)
					break
				}
				d.FilesChecked = s.skipSamples(ctx, d)
			}
			if t.Done() {
				d.Status = store.DownloadCompleted
				d.Progress, d.ETA = 1, 0
				s.Log.Info("download completed", "release", d.Title, "size", gigabytes(uint64(max(d.Size, 0))), "after", howLong(now.Sub(d.AddedAt)))
				s.importOrStrike(ctx, &d, now)
				break
			}
			if d.FilesChecked && d.Season != nil {
				s.oneByOne(ctx, &d, t, strikeDue)
			}
			if strikeDue {
				limit := s.Settings().Import.StrikeLimit
				if t.Stalled() && t.Progress <= d.StrikeProgress {
					d.Strikes++
					d.Error = "No progress"
					if limit > 0 {
						d.Error = fmt.Sprintf("No progress, check %d of %d", d.Strikes, limit)
					}
					if d.Strikes == 1 {
						s.Log.Info("download stands still", "release", d.Title, "percent", int(t.Progress*100), "state", t.State)
					}
				} else {
					if d.Strikes > 0 {
						s.Log.Info("download goes on", "release", d.Title, "percent", int(t.Progress*100))
					}
					d.Strikes, d.Error = 0, ""
				}
				d.StrikeProgress = t.Progress
				d.StrikeCheckedAt = &now
				if limit > 0 && d.Strikes >= limit {
					s.fail(ctx, &d, "No progress for "+howLong(time.Duration(d.Strikes)*strikeEvery))
				}
			}
		}
		if err := s.Store.UpdateDownload(ctx, &d); err != nil {
			return err
		}
	}
	return nil
}

// importOrStrike imports a finished download; on failure it records a
// strike and gives up after the strike limit.
func (s *Service) importOrStrike(ctx context.Context, d *store.Download, now time.Time) {
	d.StrikeCheckedAt = &now
	kind := EventImported
	if d.Upgrade && !s.bringsNew(ctx, *d) {
		kind = EventUpgraded
	}
	start := time.Now()
	paths, err := s.ImportDownload(ctx, *d)
	if err != nil {
		d.Strikes++
		d.Error = "Can't add this to the library: " + err.Error()
		s.Log.Warn("import failed", "release", d.Title, "strike", d.Strikes, "err", err)
		if limit := s.Settings().Import.StrikeLimit; limit > 0 && d.Strikes >= limit {
			s.fail(ctx, d, d.Error)
		}
		return
	}
	d.Status, d.Error, d.Strikes = store.DownloadImported, "", 0
	s.Log.Info("imported", "release", d.Title, "files", len(paths), "seconds", inSeconds(time.Since(start)))
	s.mediaEvent(ctx, kind, d.MediaID, epLabel(d.Season, d.Episodes)+d.Title, downloadPart(d.Season, d.Episodes, d.Title))
	s.showInJellyfin(ctx, *d, paths)
	if s.Settings().Import.RemoveAfterImport {
		if err := s.Torrent().Delete(ctx, true, d.QbitID()); err != nil {
			s.Log.Warn("remove torrent after import", "err", err)
		}
	}
	s.kickSubtitles()
}

// bringsNew reports whether a download that replaces files also has episodes
// that weren't there yet.
func (s *Service) bringsNew(ctx context.Context, d store.Download) bool {
	if d.Season == nil {
		return false
	}
	eps, _ := s.Store.Episodes(ctx, d.MediaID)
	return slices.ContainsFunc(eps, func(e store.Episode) bool {
		return e.Season == *d.Season && !e.HasFile && slices.Contains(d.Episodes, e.Episode)
	})
}

// showInJellyfin lets Jellyfin look at files that came in.
func (s *Service) showInJellyfin(ctx context.Context, d store.Download, paths []string) {
	st := s.Settings()
	if j := s.Jellyfin(); j.Configured() && len(paths) > 0 {
		dirs := map[string]bool{}
		var mapped []string
		for _, p := range paths {
			dir := st.Paths.JellyfinMap.Apply(filepath.Dir(p))
			if !dirs[dir] {
				dirs[dir] = true
				mapped = append(mapped, dir)
			}
		}
		// A path update is enough for items Jellyfin already knows; a new
		// movie or show folder is only picked up reliably by a library scan.
		m, _ := s.Store.Media(ctx, d.MediaID)
		err := j.MediaUpdated(ctx, mapped)
		if err != nil || m.JellyfinID == "" {
			if err != nil {
				s.Log.Warn("jellyfin path refresh failed, scanning all", "err", err)
			}
			if err := j.Refresh(ctx); err != nil {
				s.Log.Warn("jellyfin refresh", "err", err)
			}
		}
	}
}

// fail removes the torrent, blocklists the release and searches again,
// unless its title is no longer monitored.
func (s *Service) fail(ctx context.Context, d *store.Download, reason string) {
	d.Status, d.Error = store.DownloadFailed, reason
	m, err := s.Store.Media(ctx, d.MediaID)
	again := err != nil || m.Monitored
	s.Log.Warn("download failed", "release", d.Title, "reason", reason)
	if d.Upgrade {
		s.note(ctx, EventFailed, m, d.Title+": "+reason+noteKept)
	} else {
		s.mediaEvent(ctx, EventFailed, d.MediaID, d.Title+": "+reason,
			failedText(downloadPart(d.Season, d.Episodes, d.Title), reason, again && s.wanted(ctx, *d)))
	}
	if err := s.Torrent().Delete(ctx, true, d.QbitID()); err != nil {
		s.Log.Warn("remove failed torrent", "err", err)
	}
	if err := s.Store.Block(ctx, d.InfoHash, d.MediaID, d.Title, reason); err != nil {
		s.Log.Warn("block the failed release, so it may be tried again", "release", d.Title, "err", err)
	}
	if again {
		s.Enqueue(d.MediaID)
	}
}

// wanted reports whether auto-download is on for something in a download.
func (s *Service) wanted(ctx context.Context, d store.Download) bool {
	if d.Season == nil {
		return true
	}
	eps, err := s.Store.Episodes(ctx, d.MediaID)
	return err != nil || slices.ContainsFunc(eps, func(e store.Episode) bool {
		return e.Monitored && !e.HasFile && e.Season == *d.Season && slices.Contains(d.Episodes, e.Episode)
	})
}

// TorrentFile is a file of a download with seer's view on it.
type TorrentFile struct {
	qbit.File
	Kind string `json:"kind"` // video, sample, subtitle, blocked, other
	// Episodes are the ones a video holds, of the season that was downloaded.
	Episodes []int `json:"episodes,omitempty"`
	// Ready means it is in the library already, while the rest downloads.
	Ready bool `json:"ready,omitempty"`

	at int // its place in the torrent
}

// DownloadFiles lists the files of a download as qBittorrent reports them.
func (s *Service) DownloadFiles(ctx context.Context, d store.Download) ([]TorrentFile, error) {
	files, err := s.Torrent().Files(ctx, d.QbitID())
	if err != nil {
		return nil, err
	}
	blocked := map[string]bool{}
	for _, e := range s.Settings().Import.BlockedExtensions {
		e = strings.ToLower(strings.TrimSpace(e))
		if e != "" && !strings.HasPrefix(e, ".") {
			e = "." + e
		}
		blocked[e] = true
	}
	out := make([]TorrentFile, 0, len(files))
	for i, f := range files {
		ext := strings.ToLower(filepath.Ext(f.Name))
		kind := "other"
		switch {
		case blocked[ext]:
			kind = "blocked"
		case isVideo(f.Name, f.Size):
			kind = "video"
		case isSample(f.Name, f.Size):
			kind = "sample"
		case ext == ".srt" || ext == ".ass" || ext == ".sub" || ext == ".idx":
			kind = "subtitle"
		}
		tf := TorrentFile{File: f, Kind: kind, Ready: slices.Contains(d.Arrived, f.Name), at: i}
		if i := fileOf(d.Files, f.Name); i >= 0 && d.Season != nil && d.Files[i].Season == *d.Season {
			tf.Episodes = d.Files[i].Episodes
		} else if kind == "video" && d.Season != nil && len(d.Files) == 0 {
			in := release.Parse(filepath.Base(f.Name))
			if len(in.Seasons) == 0 || in.Seasons[0] == *d.Season {
				tf.Episodes = in.Episodes
			}
		}
		out = append(out, tf)
	}
	return out, nil
}

// isSample reports whether name is a video that seer leaves out as a sample.
func isSample(name string, size int64) bool {
	return videoExts[strings.ToLower(filepath.Ext(name))] && !isVideo(name, size)
}

// skipSamples has qBittorrent leave out the samples of a download, which would
// not be imported. It reports false when it has to be tried again, such as
// while the file list is not known yet.
func (s *Service) skipSamples(ctx context.Context, d store.Download) bool {
	files, err := s.Torrent().Files(ctx, d.QbitID())
	if err != nil || len(files) == 0 {
		return false
	}
	var samples []int
	for i, f := range files {
		if f.Priority != 0 && f.Progress < 1 && isSample(f.Name, f.Size) {
			samples = append(samples, i)
		}
	}
	if len(samples) == 0 {
		return true
	}
	if err := s.Torrent().SetFilePriority(ctx, d.QbitID(), 0, samples...); err != nil {
		s.Log.Warn("skip the samples of a download", "release", d.Title, "err", err)
		return false
	}
	s.Log.Info("skipped samples", "release", d.Title, "files", len(samples))
	return true
}

// checkContent returns a reason to reject the torrent based on its file
// list, or "" when it looks fine or metadata is not known yet.
func (s *Service) checkContent(ctx context.Context, hash string) string {
	files, err := s.Torrent().Files(ctx, hash)
	if err != nil || len(files) == 0 {
		return ""
	}
	blocked := map[string]bool{}
	for _, e := range s.Settings().Import.BlockedExtensions {
		e = strings.ToLower(strings.TrimSpace(e))
		if e != "" && !strings.HasPrefix(e, ".") {
			e = "." + e
		}
		blocked[e] = true
	}
	videos := 0
	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f.Name))
		if blocked[ext] {
			return "Contains a blocked file: " + filepath.Base(f.Name)
		}
		if isVideo(f.Name, f.Size) {
			videos++
		}
	}
	if videos == 0 {
		return "Contains no video"
	}
	return ""
}

// ---------------------------------------------------------------- loop

// Run runs the background jobs until ctx is cancelled.
func (s *Service) Run(ctx context.Context) {
	poll := time.NewTicker(10 * time.Second)
	defer poll.Stop()
	nextSearch := s.Now().Add(time.Minute)
	s.outcomes.setNext(nextSearch)
	nextSync := s.Now().Add(30 * time.Second)
	nextSubs := s.Now().Add(2 * time.Minute)
	nextRefresh := s.Now().Add(5 * time.Minute)
	nextCollections := s.Now().Add(7 * time.Minute)
	nextFeed := s.Now().Add(3 * time.Minute)
	go s.watchOutages(ctx)
	go s.watchUpdates(ctx)
	pollFails := false
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-poll.C:
			var err error
			s.timed("look at the downloads", func() { err = s.PollDownloads(ctx) })
			if ctx.Err() != nil {
				return
			}
			// Every ten seconds, so only when it starts and when it is over.
			if fails := err != nil; fails != pollFails {
				if pollFails = fails; fails {
					s.Log.Warn("can't look at the downloads", "err", err)
				} else {
					s.Log.Info("can look at the downloads again")
				}
			}
		case <-s.subsKick:
			s.timed("subtitles", func() { s.SubtitleSweep(ctx) })
			nextSubs = s.Now().Add(time.Hour)
		case id := <-s.queue:
			if err := s.SearchMedia(ctx, id); err != nil {
				s.Log.Warn("search failed", "media", id, "err", err)
			}
			s.outcomes.end(id) // Enqueue began it
		case <-tick.C:
			now := s.Now()
			s.timed("genres and ratings", func() { s.FillInfo(ctx) })
			if now.After(nextSearch) {
				every := time.Duration(max(s.Settings().SearchIntervalMinutes, 15)) * time.Minute
				nextSearch = now.Add(every)
				s.outcomes.setNext(nextSearch)
				s.timed("search what is missing", func() { s.SearchWanted(ctx) })
				s.timed("search better versions", func() { s.SearchUpgrades(ctx) })
			}
			s.spaceFreed(ctx)
			if every := s.Settings().FeedIntervalMinutes; every > 0 && now.After(nextFeed) {
				s.timed("new releases", func() { s.PollFeeds(ctx) })
				nextFeed = now.Add(time.Duration(max(every, 10)) * time.Minute)
			}
			if now.After(nextSubs) {
				s.timed("subtitles", func() { s.SubtitleSweep(ctx) })
				s.timed("better subtitles", func() { s.UpgradeSubtitles(ctx) })
				nextSubs = now.Add(time.Hour)
			}
			if now.After(nextRefresh) {
				s.timed("refresh shows", func() { s.RefreshShows(ctx) })
				nextRefresh = now.Add(12 * time.Hour)
			}
			if now.After(nextCollections) {
				s.timed("collections", func() { s.CheckCollections(ctx) })
				nextCollections = now.Add(12 * time.Hour)
			}
			if now.After(nextSync) {
				if j := s.Jellyfin(); j.Configured() {
					var n int
					var err error
					s.timed("jellyfin sync", func() { n, err = s.SyncJellyfin(ctx) })
					if err != nil {
						s.Log.Warn("jellyfin sync", "err", err)
					} else {
						s.Log.Info("jellyfin sync", "matched", n)
					}
				}
				nextSync = now.Add(6 * time.Hour)
			}
		}
	}
}

// awaitingDigital reports whether a movie is still cinema-only. It asks TMDB
// for the first digital/physical release; without one it waits
// DigitalFallbackDays after the cinema release. Older movies (a year past
// release) and TMDB errors never block a search.
func (s *Service) awaitingDigital(ctx context.Context, m store.Media) (bool, string) {
	return s.digitalWait(m, func() string { return s.digitalDate(ctx, m.TMDBID) })
}

// notOutYet reports whether seer waits for the release of a movie. It goes by
// the dates it already knows, so a list of titles never waits for TMDB.
func (s *Service) notOutYet(m store.Media) bool {
	if m.Type != "movie" {
		return false
	}
	if m.ReleaseDate > s.Now().UTC().Format("2006-01-02") {
		return true
	}
	wait, _ := s.digitalWait(m, func() string { return s.knownHomeDate(m.TMDBID) })
	return wait
}

// digitalWait is awaitingDigital with the home release from homeDate, which
// is only asked for when it matters.
func (s *Service) digitalWait(m store.Media, homeDate func() string) (bool, string) {
	p := s.Settings().Profile
	if !p.WaitForDigital || m.Type != "movie" || len(m.ReleaseDate) < 10 {
		return false, ""
	}
	now := s.Now().UTC()
	released, err := time.Parse("2006-01-02", m.ReleaseDate[:10])
	if err != nil || now.Sub(released) > 365*24*time.Hour {
		return false, ""
	}
	today := now.Format("2006-01-02")
	if c := s.TMDB(); c != nil && c.APIKey != "" {
		if d := homeDate(); d != "" {
			return d > today, d
		}
	}
	days := p.DigitalFallbackDays
	if days <= 0 {
		days = 90
	}
	until := released.AddDate(0, 0, days).Format("2006-01-02")
	return until > today, until
}

// mediaEvent records an event for a media id.
func (s *Service) mediaEvent(ctx context.Context, kind string, mediaID int64, detail, text string) {
	m, _ := s.Store.Media(ctx, mediaID)
	if m.ID == 0 {
		m.ID = mediaID
	}
	s.event(ctx, kind, m, detail, text)
}

// epLabel renders "S01E02 · " / "S01 · " for history lines.
func epLabel(season *int, episodes []int) string {
	if season == nil {
		return ""
	}
	if len(episodes) == 1 {
		return fmt.Sprintf("S%02dE%02d · ", *season, episodes[0])
	}
	return fmt.Sprintf("S%02d · ", *season)
}

// RefreshShows reloads episode lists of monitored shows from TMDB so new
// episodes and seasons are found and the calendar stays current.
func (s *Service) RefreshShows(ctx context.Context) {
	lib, err := s.Store.ListMedia(ctx)
	if err != nil {
		return
	}
	n := 0
	for _, m := range lib {
		if m.Type != "tv" || !m.Monitored {
			continue
		}
		if _, _, err := s.refreshShow(ctx, m.TMDBID); err != nil {
			s.Log.Warn("refresh show", "media", m.Title, "err", err)
			continue
		}
		n++
	}
	if n > 0 {
		s.Log.Info("refreshed shows", "count", n)
	}
}
