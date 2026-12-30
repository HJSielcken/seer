// Package api serves seer's JSON API and the web UI.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/core"
	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/play"
	"github.com/HJSielcken/seer/internal/qbit"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/stream"
	"github.com/HJSielcken/seer/internal/subs"
	"github.com/HJSielcken/seer/internal/tmdb"
)

type Server struct {
	// Restart ends seer and starts it again, after a backup was restored.
	Restart func()
	Svc     *core.Service
	Env     config.Env
	Log     *slog.Logger
	Web     fs.FS // built frontend (index.html at the root)
	Base    context.Context
	Play    *play.Player

	limiter loginLimiter
	codes   signInCodes
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, map[string]string{"status": "ok"}) })
	mux.HandleFunc("GET /api/discover/search", s.search)
	mux.HandleFunc("GET /api/discover/trending", s.trending)
	mux.HandleFunc("GET /api/discover/list/{name}", s.discoverList)
	mux.HandleFunc("GET /api/discover/home", s.discoverHome)
	mux.HandleFunc("GET /api/discover/recommended", s.recommended)
	mux.HandleFunc("GET /api/tmdb/movie/{id}", s.tmdbMovie)
	mux.HandleFunc("GET /api/tmdb/tv/{id}", s.tmdbShow)
	mux.HandleFunc("GET /api/tmdb/tv/{id}/season/{season}", s.tmdbSeason)
	mux.HandleFunc("GET /api/tmdb/person/{id}", s.tmdbPerson)
	mux.HandleFunc("POST /api/requests", s.createRequest)
	mux.HandleFunc("GET /api/requests", s.listRequests)
	mux.HandleFunc("GET /api/requests/{id}/withdraw", s.planWithdrawal)
	mux.HandleFunc("POST /api/requests/{id}/withdraw", s.withdrawRequest)
	mux.HandleFunc("POST /api/requests/{id}/{decision}", s.decideRequest)
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	mux.HandleFunc("GET /api/auth/me", s.me)
	s.codeRoutes(mux)
	mux.HandleFunc("PATCH /api/me", s.patchMe)
	mux.HandleFunc("GET /api/users", s.users)
	mux.HandleFunc("GET /api/users/{id}", s.getUser)
	mux.HandleFunc("PATCH /api/users/{id}", s.patchUser)
	mux.HandleFunc("POST /api/users/import", s.importUsers)
	mux.HandleFunc("DELETE /api/users/{id}", s.deleteUser)
	mux.HandleFunc("GET /api/history", s.history)
	mux.HandleFunc("GET /api/calendar", s.calendar)
	mux.HandleFunc("GET /api/update", s.update)
	mux.HandleFunc("GET /api/system", s.system)
	mux.HandleFunc("GET /api/system/logs", s.logs)
	mux.HandleFunc("POST /api/indexers/test", s.testIndexers)
	mux.HandleFunc("POST /api/notify/test", s.testNotify)
	mux.HandleFunc("GET /api/library", s.library)
	mux.HandleFunc("POST /api/library", s.addToLibrary)
	mux.HandleFunc("GET /api/media/{id}", s.media)
	mux.HandleFunc("PATCH /api/media/{id}", s.patchMedia)
	mux.HandleFunc("PATCH /api/media/{id}/seasons/{season}", s.patchSeason)
	mux.HandleFunc("PATCH /api/media/{id}/episodes/{episode}", s.patchEpisode)
	mux.HandleFunc("DELETE /api/media/{id}", s.deleteMedia)
	mux.HandleFunc("GET /api/media/{id}/files", s.managedFiles)
	mux.HandleFunc("POST /api/media/{id}/files/delete", s.deleteFiles)
	mux.HandleFunc("POST /api/media/{id}/files/move", s.moveFiles)
	mux.HandleFunc("GET /api/library/target", s.moveTarget)
	mux.HandleFunc("POST /api/media/{id}/search", s.searchMedia)
	mux.HandleFunc("GET /api/media/{id}/releases", s.releases)
	mux.HandleFunc("GET /api/media/{id}/titles", s.titles)
	mux.HandleFunc("POST /api/media/{id}/grab", s.grab)
	mux.HandleFunc("GET /api/files/{id}/details", s.fileDetails)
	mux.HandleFunc("GET /api/files/{id}/subtitles", s.listSubtitles)
	mux.HandleFunc("POST /api/files/{id}/subtitles", s.fileSubtitles)
	mux.HandleFunc("GET /api/files/{id}/subtitles/{lang}", s.findSubtitles)
	mux.HandleFunc("POST /api/files/{id}/subtitles/{lang}", s.chooseSubtitle)
	mux.HandleFunc("POST /api/files/{id}/subtitles/{lang}/upload", s.addSubtitle)
	mux.HandleFunc("GET /api/files/{id}/subtitle", s.viewSubtitle)
	mux.HandleFunc("DELETE /api/files/{id}/subtitle", s.deleteSubtitle)
	mux.HandleFunc("DELETE /api/files/{id}/subtitle/block", s.unblockSubtitle)
	mux.HandleFunc("POST /api/files/{id}/subtitle/clean", s.cleanSubtitle)
	mux.HandleFunc("POST /api/files/{id}/subtitle/restore", s.restoreSubtitle)
	mux.HandleFunc("GET /api/downloads", s.downloads)
	mux.HandleFunc("POST /api/downloads/cancel", s.cancelDownloads)
	mux.HandleFunc("POST /api/downloads/pause", s.pauseDownloads(true))
	mux.HandleFunc("POST /api/downloads/resume", s.pauseDownloads(false))
	mux.HandleFunc("POST /api/downloads/{id}/move", s.moveDownload)
	mux.HandleFunc("GET /api/downloads/attention", s.attention)
	mux.HandleFunc("POST /api/downloads/dismiss", s.dismissDownloads)
	mux.HandleFunc("POST /api/downloads/{id}/{action}", s.downloadAction)
	mux.HandleFunc("GET /api/downloads/{id}/files", s.downloadFiles)
	mux.HandleFunc("GET /api/transfer", s.transfer)
	mux.HandleFunc("GET /api/blocked", s.blocked)
	mux.HandleFunc("DELETE /api/blocked", s.unblock)
	mux.HandleFunc("GET /api/backup", s.backup)
	mux.HandleFunc("POST /api/backup/restore", s.restore)
	mux.HandleFunc("GET /api/settings", s.getSettings)
	mux.HandleFunc("PUT /api/settings", s.putSettings)
	mux.HandleFunc("POST /api/settings/test/{service}", s.testService)
	mux.HandleFunc("POST /api/jellyfin/sync", s.jellyfinSync)
	mux.HandleFunc("GET /api/qbittorrent/paths", s.qbitPaths)
	mux.HandleFunc("POST /api/arr/preview", s.arrPreview)
	mux.HandleFunc("GET /api/arr/import", s.arrStatus)
	mux.HandleFunc("POST /api/arr/import", s.arrStart)
	s.peopleRoutes(mux)
	s.hiddenRoutes(mux)
	s.mcpRoutes(mux)
	s.playRoutes(mux)
	mux.Handle("/", s.static())
	return s.logging(s.auth(mux))
}

// ---------------------------------------------------------------- middleware

type statusWriter struct {
	http.ResponseWriter
	status int
	user   string
	err    error // what went wrong, for the log
}

func (w *statusWriter) WriteHeader(code int) { w.status = code; w.ResponseWriter.WriteHeader(code) }

// Unwrap lets the MCP server flush.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s *Server) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			// Neither the browser nor a proxy may answer with an old copy.
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(sw, r)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			s.logCall(r, sw, time.Since(start))
		}
	})
}

// slowAnswer is when an answer took long enough to log.
const slowAnswer = 5 * time.Second

// logCall logs a call to the API: what people changed, what failed and what
// took long. The rest is only there with SEER_DEBUG.
func (s *Server) logCall(r *http.Request, w *statusWriter, took time.Duration) {
	level, msg := slog.LevelDebug, "http"
	switch {
	case w.status >= 500 && r.Context().Err() == nil: // else the browser left
		level, msg = slog.LevelWarn, "call failed"
	case isPlaying(r):
		// A video takes as long as it takes, and the player calls all the time.
	case r.Method != http.MethodGet && w.user != "":
		level, msg = slog.LevelInfo, "call"
	case took >= slowAnswer:
		level, msg = slog.LevelInfo, "slow answer"
	}
	attrs := []any{"method", r.Method, "path", r.URL.Path, "status", w.status, "seconds", took.Round(10 * time.Millisecond).Seconds()}
	if w.user != "" {
		attrs = append(attrs, "user", w.user)
	}
	if w.err != nil {
		attrs = append(attrs, "err", w.err)
	}
	s.Log.Log(context.WithoutCancel(r.Context()), level, msg, attrs...)
}

func (s *Server) static() http.Handler {
	files := http.FileServerFS(s.Web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path != "" {
			if _, err := fs.Stat(s.Web, path); err == nil {
				switch {
				case strings.HasPrefix(path, "assets/"):
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				case path == "sw.js", path == "manifest.webmanifest":
					// An old service worker could keep an old seer on the screen.
					w.Header().Set("Cache-Control", "no-cache")
				default:
					w.Header().Set("Cache-Control", "public, max-age=86400")
				}
				if path == "manifest.webmanifest" {
					w.Header().Set("Content-Type", "application/manifest+json")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		// SPA fallback.
		b, err := fs.ReadFile(s.Web, "index.html")
		if err != nil {
			http.Error(w, "web UI not built: run `npm run build` in web/", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(b)
	})
}

// ---------------------------------------------------------------- helpers

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	if sw, ok := w.(*statusWriter); ok {
		sw.err = err
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": core.Sentence(err.Error())})
}

func fail(w http.ResponseWriter, err error) {
	var bad core.ErrBadInput
	var unfit play.UnfitError
	var full stream.FullError
	switch {
	case errors.As(err, &unfit):
		writeErr(w, http.StatusUnprocessableEntity, err)
	case errors.As(err, &full):
		writeErr(w, http.StatusConflict, err)
	case errors.As(err, &bad):
		writeErr(w, http.StatusBadRequest, err)
	case errors.Is(err, store.ErrNotFound), errors.Is(err, play.ErrNoPlay), errors.Is(err, play.ErrNoFile), errors.Is(err, play.ErrNoTV), errors.Is(err, stream.ErrGone):
		writeErr(w, http.StatusNotFound, err)
	case errors.Is(err, play.ErrStopped):
		writeErr(w, http.StatusGone, err)
	case errors.Is(err, play.ErrMoved):
		writeErr(w, http.StatusConflict, err)
	case errors.Is(err, play.ErrOff), errors.Is(err, stream.ErrOff), errors.Is(err, play.ErrCastOff), errors.Is(err, play.ErrNotOwn), errors.Is(err, play.ErrNoFavorites), errors.Is(err, jellyfin.ErrNotVisible):
		writeErr(w, http.StatusForbidden, err)
	case errors.Is(err, tmdb.ErrNoKey):
		writeErr(w, http.StatusPreconditionFailed, errors.New("add a TMDB API key in Settings first"))
	default:
		writeErr(w, http.StatusBadGateway, err)
	}
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, errors.New("bad id")
	}
	return id, nil
}

func queryInt(r *http.Request, k string) int {
	n, _ := strconv.Atoi(r.URL.Query().Get(k))
	return n
}

// ---------------------------------------------------------------- discover

// Hit is a TMDB result annotated with library state.
type Hit struct {
	tmdb.Result
	MediaID int64  `json:"mediaId,omitempty"`
	Status  string `json:"status,omitempty"`
}

// annotate leaves out what the user hid.
func (s *Server) annotate(r *http.Request, rs []tmdb.Result) []Hit {
	return s.hits(r.Context(), s.hidden(r).results(rs))
}

func (s *Server) hits(ctx context.Context, rs []tmdb.Result) []Hit {
	out := make([]Hit, 0, len(rs))
	for _, r := range rs {
		h := Hit{Result: r}
		if m, err := s.Svc.Store.MediaByTMDB(ctx, r.Type, r.TMDBID); err == nil {
			if sum, err := s.Svc.Summarize(ctx, m); err == nil {
				h.MediaID, h.Status = m.ID, sum.Status
			}
		}
		out = append(out, h)
	}
	return out
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, map[string]any{"results": []Hit{}, "totalPages": 0})
		return
	}
	rs, pages, err := s.Svc.TMDB().Search(r.Context(), q, r.URL.Query().Get("type"), queryInt(r, "page"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"results": s.annotate(r, rs), "totalPages": pages})
}

func (s *Server) trending(w http.ResponseWriter, r *http.Request) {
	rs, pages, err := s.Svc.TMDB().Trending(r.Context(), queryInt(r, "page"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"results": s.annotate(r, rs), "totalPages": pages})
}

func (s *Server) discoverHome(w http.ResponseWriter, r *http.Request) {
	typ := r.URL.Query().Get("type")
	if typ != "tv" {
		typ = "movie"
	}
	rows, err := s.Svc.TMDB().Home(r.Context(), typ)
	if err != nil {
		fail(w, err)
		return
	}
	type row struct {
		Key     string `json:"key"`
		Title   string `json:"title"`
		Results []Hit  `json:"results"`
	}
	out := make([]row, 0, len(rows))
	for _, rw := range rows {
		out = append(out, row{rw.Key, rw.Title, s.annotate(r, rw.Results)})
	}
	writeJSON(w, out)
}

// recommended is what search shows before anything is typed.
func (s *Server) recommended(w http.ResponseWriter, r *http.Request) {
	typ := r.URL.Query().Get("type")
	if typ != "movie" && typ != "tv" {
		typ = ""
	}
	rs, personal, err := s.Svc.Recommend(r.Context(), currentUser(r).ID, typ)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"results": s.annotate(r, rs), "personal": personal})
}

func (s *Server) discoverList(w http.ResponseWriter, r *http.Request) {
	rs, pages, err := s.Svc.TMDB().List(r.Context(), r.PathValue("name"), queryInt(r, "page"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"results": s.annotate(r, rs), "totalPages": pages})
}

func (s *Server) libraryState(ctx context.Context, typ string, tmdbID int64) map[string]any {
	m, err := s.Svc.Store.MediaByTMDB(ctx, typ, tmdbID)
	if err != nil {
		return nil
	}
	s.Svc.ResolveJellyfinID(ctx, &m)
	sum, _ := s.Svc.Summarize(ctx, m)
	eps, _ := s.Svc.Store.Episodes(ctx, m.ID)
	return map[string]any{"media": sum, "episodes": eps}
}

func (s *Server) tmdbMovie(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	m, err := s.Svc.TMDB().RecentMovie(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	h := s.hidden(r)
	m.Rich.Recommendations, m.Rich.Similar = h.results(m.Rich.Recommendations), h.results(m.Rich.Similar)
	writeJSON(w, map[string]any{"movie": m, "library": s.libraryState(r.Context(), "movie", id)})
}

func (s *Server) tmdbShow(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	sh, err := s.Svc.TMDB().RecentShow(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	h := s.hidden(r)
	sh.Rich.Recommendations, sh.Rich.Similar = h.results(sh.Rich.Recommendations), h.results(sh.Rich.Similar)
	writeJSON(w, map[string]any{"show": sh, "library": s.libraryState(r.Context(), "tv", id)})
}

// tmdbSeason lists the episodes of a series that isn't in the library, as those of
// one that is.
func (s *Server) tmdbSeason(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	n, err2 := strconv.Atoi(r.PathValue("season"))
	if err != nil || err2 != nil {
		writeErr(w, http.StatusBadRequest, errors.New("seer can't read this request"))
		return
	}
	sn, err := s.Svc.TMDB().Season(r.Context(), id, n)
	if err != nil {
		fail(w, err)
		return
	}
	type episode struct {
		Season  int    `json:"season"`
		Episode int    `json:"episode"`
		Title   string `json:"title"`
		AirDate string `json:"airDate"`
	}
	out := []episode{}
	for _, e := range sn.Episodes {
		out = append(out, episode{n, e.EpisodeNumber, e.Name, e.AirDate})
	}
	writeJSON(w, out)
}

// ---------------------------------------------------------------- requests

var errNotMonitor = errors.New("monitor must be all, future, missing, first or latest, for a series and without seasons")

type requestBody struct {
	Type    string `json:"type"`
	TMDBID  int64  `json:"tmdbId"`
	Seasons []int  `json:"seasons"`
	Monitor string `json:"monitor"` // for a series, in place of seasons
}

func (s *Server) createRequest(w http.ResponseWriter, r *http.Request) {
	var body requestBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.TMDBID == 0 {
		writeErr(w, http.StatusBadRequest, errors.New("need type and tmdbId"))
		return
	}
	if body.Type != "movie" && body.Type != "tv" {
		writeErr(w, http.StatusBadRequest, errors.New("type must be movie or tv"))
		return
	}
	if body.Monitor != "" && (body.Type != "tv" || len(body.Seasons) > 0 || !core.ValidMonitor(body.Monitor)) {
		writeErr(w, http.StatusBadRequest, errNotMonitor)
		return
	}
	u := currentUser(r)
	approved := u.Can(store.PermAutoApprove)
	if !u.Can(store.PermManageRequests) {
		if limit := s.Svc.Settings().Users.WeeklyLimit; limit > 0 {
			n, _ := s.Svc.Store.CountRequestsSince(r.Context(), u.ID, time.Now().Add(-7*24*time.Hour))
			if n >= limit {
				writeErr(w, http.StatusTooManyRequests, fmt.Errorf("you can make %d requests per week", limit))
				return
			}
		}
	}
	m, err := s.Svc.Request(r.Context(), body.Type, body.TMDBID, body.Seasons, body.Monitor, core.Requester{ID: u.ID, Name: u.Name, Approved: approved})
	if err != nil {
		fail(w, err)
		return
	}
	sum, _ := s.Svc.Summarize(r.Context(), m)
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, sum)
}

// ---------------------------------------------------------------- library

func (s *Server) library(w http.ResponseWriter, r *http.Request) {
	lib, err := s.Svc.Library(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	h := s.hidden(r)
	writeJSON(w, without(lib, func(m core.LibraryItem) bool { return h.title(m.Type, m.TMDBID) }))
}

func (s *Server) media(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	m, err := s.Svc.Store.Media(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	s.Svc.ResolveJellyfinID(r.Context(), &m)
	sum, err := s.Svc.Summarize(r.Context(), m)
	if err != nil {
		fail(w, err)
		return
	}
	eps, err := s.Svc.Store.Episodes(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	dls, err := s.Svc.Store.Downloads(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	files, err := s.Svc.Store.Files(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	out := map[string]any{"media": sum, "episodes": eps, "downloads": s.downloadViews(r.Context(), dls), "files": core.TitleFiles(files, eps),
		"subtitleLanguages": s.Svc.SubtitleLanguages(), "canFindSubtitles": s.Svc.CanFindSubtitles(),
		"defaultResolutions": s.Svc.DefaultResolutions(m.Type), "search": s.Svc.MissingSearch(m.ID)}
	if m.Type == "movie" {
		out["releases"] = s.Svc.ReleaseDates(r.Context(), m)
	} else if out["seasonResolutions"], err = s.Svc.Store.SeasonResolutions(r.Context(), id); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, out)
}

func (s *Server) patchMedia(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var body struct {
		Monitored   *bool     `json:"monitored"`
		Monitor     string    `json:"monitor"` // for a series: what to monitor
		Seasons     []int     `json:"seasons"` // or in place of that, these seasons
		Resolutions *[]string `json:"resolutions"`
		Upgrades    *string   `json:"upgrades"` // on, off, or empty as in Settings
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if body.Monitor != "" && (body.Monitored == nil || !*body.Monitored || !core.ValidMonitor(body.Monitor)) {
		writeErr(w, http.StatusBadRequest, errNotMonitor)
		return
	}
	if len(body.Seasons) > 0 && (body.Monitored == nil || !*body.Monitored || body.Monitor != "") {
		writeErr(w, http.StatusBadRequest, errors.New("seasons go with monitored, and without monitor"))
		return
	}
	if body.Upgrades != nil && !slices.Contains([]string{"", "on", "off"}, *body.Upgrades) {
		writeErr(w, http.StatusBadRequest, errors.New("upgrades must be on, off or empty"))
		return
	}
	if body.Resolutions != nil {
		if err := core.CheckResolutions(*body.Resolutions); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if err := s.Svc.Store.SetResolutions(r.Context(), id, *body.Resolutions); err != nil {
			fail(w, err)
			return
		}
	}
	if body.Upgrades != nil {
		if err := s.Svc.Store.SetUpgrades(r.Context(), id, *body.Upgrades); err != nil {
			fail(w, err)
			return
		}
	}
	if body.Monitored != nil {
		if body.Monitor != "" {
			err = s.Svc.MonitorSeries(r.Context(), id, body.Monitor, requester(r))
		} else if len(body.Seasons) > 0 {
			err = s.Svc.MonitorSeasons(r.Context(), id, body.Seasons, requester(r))
		} else if *body.Monitored {
			err = s.Svc.MonitorMedia(r.Context(), id, requester(r))
		} else {
			err = s.Svc.Store.SetMonitored(r.Context(), id, false)
		}
		if err != nil {
			fail(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// requester is the signed-in user as someone whose requests need no approval.
func requester(r *http.Request) core.Requester {
	u := currentUser(r)
	return core.Requester{ID: u.ID, Name: u.Name, Approved: true}
}

// partPatch is what can be changed of a season or an episode.
type partPatch struct {
	Monitored   *bool     `json:"monitored"`
	Resolutions *[]string `json:"resolutions"` // empty follows the season or series
}

func readPart(r *http.Request) (partPatch, error) {
	var p partPatch
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil || p.Monitored == nil && p.Resolutions == nil {
		return p, errors.New("need monitored or resolutions")
	}
	if p.Resolutions != nil {
		return p, core.CheckResolutions(*p.Resolutions)
	}
	return p, nil
}

// patchSeason switches monitoring of one season on or off, and sets its quality.
func (s *Server) patchSeason(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	season, err := strconv.Atoi(r.PathValue("season"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("bad season"))
		return
	}
	body, err := readPart(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if body.Resolutions != nil {
		err = s.Svc.Store.SetSeasonResolutions(r.Context(), id, season, *body.Resolutions)
	}
	if err == nil && body.Monitored != nil {
		if *body.Monitored {
			err = s.Svc.MonitorSeasons(r.Context(), id, []int{season}, requester(r))
		} else {
			err = s.Svc.Store.SetSeasonMonitored(r.Context(), id, season, false)
		}
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// patchEpisode does the same for one episode, by its id.
func (s *Server) patchEpisode(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	episode, err := strconv.ParseInt(r.PathValue("episode"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("bad episode"))
		return
	}
	body, err := readPart(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if body.Resolutions != nil {
		err = s.Svc.Store.SetEpisodeResolutions(r.Context(), id, episode, *body.Resolutions)
	}
	if err == nil && body.Monitored != nil {
		err = s.Svc.MonitorEpisode(r.Context(), id, episode, *body.Monitored)
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteMedia(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.Svc.RemoveFromLibrary(r.Context(), id, currentUser(r).Name); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) searchMedia(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if _, err := s.Svc.Store.Media(r.Context(), id); err != nil {
		fail(w, err)
		return
	}
	go func() {
		if err := s.Svc.SearchMedia(s.Base, id); err != nil {
			s.Log.Warn("search failed", "media", id, "err", err)
		}
	}()
	w.WriteHeader(http.StatusAccepted)
}

// titles are the alternate titles to search with. They don't wait for the
// indexers, as the releases do.
func (s *Server) titles(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	titles, err := s.Svc.SearchTitles(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, titles)
}

// releases searches for Pick download. The answer is a line of JSON for every
// indexer that is done, each with all there is so far.
func (s *Server) releases(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	m, err := s.Svc.Store.Media(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	files, err := s.Svc.CurrentFiles(r.Context(), m, queryInt(r, "season"), queryInt(r, "episode"))
	if err != nil {
		fail(w, err)
		return
	}
	send, end := inParts(w)
	defer end()
	_, err = s.Svc.ManualSearch(r.Context(), id, queryInt(r, "season"), queryInt(r, "episode"), r.URL.Query().Get("q"), r.URL.Query().Get("title"), func(st core.SearchState) {
		send(struct {
			core.SearchState
			Current int `json:"current"`
		}{st, len(files)})
	})
	if err != nil {
		fail(w, err)
	}
}

// inParts answers with a line of JSON for each value that is sent, right away.
// After someone closed the page it sends nothing more. end is for when the
// answer is complete.
func inParts(w http.ResponseWriter) (send func(any), end func()) {
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("X-Accel-Buffering", "no") // nginx would keep it until the end
	out := http.NewResponseController(w)
	gone := false
	send = func(v any) {
		if gone {
			return
		}
		_ = out.SetWriteDeadline(time.Now().Add(10 * time.Second))
		err := json.NewEncoder(w).Encode(v)
		gone = errors.Join(err, out.Flush()) != nil
	}
	return send, func() { _ = out.SetWriteDeadline(time.Time{}) } // the connection is used again
}

func (s *Server) grab(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var body struct {
		Release release.Release `json:"release"`
		Season  int             `json:"season"`
		Episode int             `json:"episode"`
		Replace bool            `json:"replace"` // the files there are now
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	d, err := s.Svc.GrabRelease(r.Context(), id, body.Release, body.Season, body.Episode, body.Replace)
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, d)
}

// ---------------------------------------------------------------- downloads

type downloadView struct {
	store.Download
	MediaTitle string        `json:"mediaTitle"`
	MediaType  string        `json:"mediaType"`
	PosterPath string        `json:"posterPath"`
	Backdrop   string        `json:"backdropPath"`
	MediaYear  int           `json:"mediaYear"`
	TMDBID     int64         `json:"tmdbId"`
	Auto       bool          `json:"auto"`           // seer would look for it again
	Live       *qbit.Torrent `json:"live,omitempty"` // current qBittorrent state
}

// qbitControls is the part of the qBittorrent client used for controls.
type qbitControls interface {
	Torrents(ctx context.Context, category string, hashes ...string) ([]qbit.Torrent, error)
	Pause(ctx context.Context, hashes ...string) error
	Resume(ctx context.Context, hashes ...string) error
	ForceStart(ctx context.Context, on bool, hashes ...string) error
	Recheck(ctx context.Context, hashes ...string) error
	Reannounce(ctx context.Context, hashes ...string) error
	TopPriority(ctx context.Context, hashes ...string) error
	Transfer(ctx context.Context) (qbit.TransferInfo, error)
}

func (s *Server) downloads(w http.ResponseWriter, r *http.Request) {
	var statuses []string
	if st := r.URL.Query().Get("status"); st != "" {
		statuses = strings.Split(st, ",")
	}
	dls, err := s.Svc.Store.Downloads(r.Context(), 0, statuses...)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, s.downloadViews(r.Context(), dls))
}

// liveTimeout is how long a page waits for qBittorrent's live state.
const liveTimeout = 3 * time.Second

// downloadViews adds media info and live qBittorrent state (speed, peers,
// paused) to download records.
func (s *Server) downloadViews(ctx context.Context, dls []store.Download) []downloadView {
	cache := map[int64]store.Media{}
	auto := s.Svc.AutoDownload(ctx, dls)
	out := make([]downloadView, 0, len(dls))
	for _, d := range dls {
		m, ok := cache[d.MediaID]
		if !ok {
			m, _ = s.Svc.Store.Media(ctx, d.MediaID)
			cache[d.MediaID] = m
		}
		out = append(out, downloadView{Download: d, MediaTitle: m.Title, MediaType: m.Type, PosterPath: m.PosterPath, Backdrop: m.BackdropPath, MediaYear: m.Year, TMDBID: m.TMDBID, Auto: auto[d.ID]})
	}
	// Merge live state (speed, peers, paused) for active torrents.
	if qc, ok := s.Svc.Torrent().(qbitControls); ok {
		active := false
		for _, d := range out {
			if d.Status == store.DownloadDownloading || d.Status == store.DownloadQueued || d.Status == store.DownloadCompleted {
				active = true
			}
		}
		if active {
			// Better a page without speeds than one that waits for qBittorrent.
			ctx, cancel := context.WithTimeout(ctx, liveTimeout)
			defer cancel()
			if ts, err := qc.Torrents(ctx, ""); err == nil {
				live := qbit.Index(ts)
				for i := range out {
					st := out[i].Status
					if st != store.DownloadDownloading && st != store.DownloadQueued && st != store.DownloadCompleted {
						continue
					}
					if t, ok := live[out[i].InfoHash]; ok {
						out[i].Live = &t
					}
				}
			}
		}
	}
	return out
}

// cancelDownloads stops running downloads, one or a whole group. With another
// seer looks for other releases, otherwise it leaves them be from now on.
func (s *Server) cancelDownloads(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs     []int64 `json:"ids"`
		Another bool    `json:"another"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.IDs) == 0 {
		writeErr(w, http.StatusBadRequest, errors.New("need ids"))
		return
	}
	n, err := s.Svc.CancelDownloads(r.Context(), body.IDs, body.Another, currentUser(r).Name)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]int{"cancelled": n})
}

// attention lists failed downloads that need someone.
func (s *Server) attention(w http.ResponseWriter, r *http.Request) {
	list, err := s.Svc.Attention(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, list)
}

// dismissDownloads takes failed downloads off that list.
func (s *Server) dismissDownloads(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []int64 `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.IDs) == 0 {
		writeErr(w, http.StatusBadRequest, errors.New("need ids"))
		return
	}
	if err := s.Svc.Store.DismissDownloads(r.Context(), body.IDs); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- settings

const mask = "********"

func maskSecret(v string) string {
	if v == "" {
		return ""
	}
	return mask
}

func unmask(v, old string) string {
	if v == mask {
		return old
	}
	return v
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	st := s.Svc.Settings()
	st.TMDB.APIKey = maskSecret(st.TMDB.APIKey)
	st.QBittorrent.Password = maskSecret(st.QBittorrent.Password)
	st.Jellyfin.APIKey = maskSecret(st.Jellyfin.APIKey)
	st.Subtitles.OpenSubtitlesAPIKey = maskSecret(st.Subtitles.OpenSubtitlesAPIKey)
	st.Subtitles.OpenSubtitlesPassword = maskSecret(st.Subtitles.OpenSubtitlesPassword)
	st.Indexers.Torznab = append([]config.Torznab(nil), st.Indexers.Torznab...)
	for i := range st.Indexers.Torznab {
		st.Indexers.Torznab[i].APIKey = maskSecret(st.Indexers.Torznab[i].APIKey)
	}
	st.Indexers.RuTracker.Password = maskSecret(st.Indexers.RuTracker.Password)
	st.Notify.Email.Password = maskSecret(st.Notify.Email.Password)
	st.Notify.Webhooks = append([]config.Webhook(nil), st.Notify.Webhooks...)
	for i := range st.Notify.Webhooks {
		st.Notify.Webhooks[i].Token = maskSecret(st.Notify.Webhooks[i].Token)
	}
	fixed, lists := config.FromEnv()
	writeJSON(w, struct {
		config.Settings
		// FromEnv are the paths that can't be changed here, each with its variable.
		FromEnv map[string]string `json:"fromEnv"`
		// ListsFromEnv are the items that can't be taken out of a list.
		ListsFromEnv map[string]config.EnvList `json:"listsFromEnv"`
	}{st, fixed, lists})
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	old := s.Svc.Settings()
	// A page from before these settings were there doesn't send them.
	var st config.Settings
	st.Profile.MovieMinHour, st.Profile.MovieMaxHour = old.Profile.MovieMinHour, old.Profile.MovieMaxHour
	st.Profile.EpisodeMinHour, st.Profile.EpisodeMaxHour = old.Profile.EpisodeMinHour, old.Profile.EpisodeMaxHour
	st.Profile.GoodHour = old.Profile.GoodHour
	st.MCP = old.MCP
	if err := json.NewDecoder(r.Body).Decode(&st); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	st.ApplyEnv()
	public, err := core.CleanURL(st.Notify.SeerURL)
	if fixed, _ := config.FromEnv(); fixed["notify.seerUrl"] != "" {
		err = nil // nobody can correct it here, and it would block every other setting
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	st.Notify.SeerURL = public
	st.TMDB.APIKey = unmask(st.TMDB.APIKey, old.TMDB.APIKey)
	st.QBittorrent.Password = unmask(st.QBittorrent.Password, old.QBittorrent.Password)
	st.Jellyfin.APIKey = unmask(st.Jellyfin.APIKey, old.Jellyfin.APIKey)
	st.Subtitles.OpenSubtitlesAPIKey = unmask(st.Subtitles.OpenSubtitlesAPIKey, old.Subtitles.OpenSubtitlesAPIKey)
	st.Subtitles.OpenSubtitlesPassword = unmask(st.Subtitles.OpenSubtitlesPassword, old.Subtitles.OpenSubtitlesPassword)
	for i := range st.Indexers.Torznab {
		prev := ""
		for _, o := range old.Indexers.Torznab {
			if o.URL == st.Indexers.Torznab[i].URL {
				prev = o.APIKey
			}
		}
		st.Indexers.Torznab[i].APIKey = unmask(st.Indexers.Torznab[i].APIKey, prev)
	}
	st.Indexers.RuTracker.Password = unmask(st.Indexers.RuTracker.Password, old.Indexers.RuTracker.Password)
	st.Notify.Email.Password = unmask(st.Notify.Email.Password, old.Notify.Email.Password)
	for i := range st.Notify.Webhooks {
		prev := ""
		for _, o := range old.Notify.Webhooks {
			if o.URL == st.Notify.Webhooks[i].URL {
				prev = o.Token
			}
		}
		st.Notify.Webhooks[i].Token = unmask(st.Notify.Webhooks[i].Token, prev)
	}
	if err := s.Svc.SaveSettings(r.Context(), st); err != nil {
		fail(w, err)
		return
	}
	if s.Play != nil {
		s.Play.Finder.Look()
	}
	s.getSettings(w, r)
}

// testService runs a settings section's checks with the saved settings.
func (s *Server) testService(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	steps, err := s.Svc.Diagnose(ctx, r.PathValue("service"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	ok := true
	var lines []string
	for _, st := range steps {
		if st.Status == "fail" {
			ok = false
		}
		lines = append(lines, st.Name+": "+st.Detail)
	}
	writeJSON(w, map[string]any{"ok": ok, "steps": steps, "message": strings.Join(lines, "\n")})
}

func (s *Server) jellyfinSync(w http.ResponseWriter, r *http.Request) {
	go func() {
		n, err := s.Svc.SyncJellyfin(s.Base)
		if err != nil {
			s.Log.Warn("jellyfin sync", "err", err)
			return
		}
		s.Log.Info("jellyfin sync", "matched", n)
	}()
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) fileSubtitles(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	f, err := s.Svc.Store.File(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	if err := s.Svc.ProcessSubtitles(r.Context(), f); err != nil {
		fail(w, err)
		return
	}
	f, _ = s.Svc.Store.File(r.Context(), id)
	writeJSON(w, f)
}

// findSubtitles lists what the subtitle providers have for a file, best match first.
func (s *Server) findSubtitles(w http.ResponseWriter, r *http.Request) {
	f, ok := s.pathFile(w, r)
	if !ok {
		return
	}
	send, end := inParts(w)
	defer end()
	_, err := s.Svc.FindSubtitles(r.Context(), f, r.PathValue("lang"), r.URL.Query().Get("q"), func(st core.SubtitleSearch) { send(st) })
	if err != nil {
		subtitleFail(w, err)
	}
}

func (s *Server) chooseSubtitle(w http.ResponseWriter, r *http.Request) {
	f, ok := s.pathFile(w, r)
	if !ok {
		return
	}
	var sub subs.Subtitle
	if err := json.NewDecoder(r.Body).Decode(&sub); err != nil || sub.ID == "" || sub.Provider == "" {
		writeErr(w, http.StatusBadRequest, errors.New("choose a subtitle"))
		return
	}
	key, err := s.Svc.ChooseSubtitle(r.Context(), f, r.PathValue("lang"), sub)
	if err != nil {
		subtitleFail(w, err)
		return
	}
	writeJSON(w, map[string]string{"key": key})
}

// listSubtitles lists all subtitles of a file, and the blacklisted ones.
func (s *Server) listSubtitles(w http.ResponseWriter, r *http.Request) {
	if f, ok := s.pathFile(w, r); ok {
		blocked, err := s.Svc.Store.BlockedSubtitles(r.Context(), f)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, map[string]any{"items": s.Svc.FileSubtitles(r.Context(), f), "blocked": blocked})
	}
}

// The next ones are about one subtitle, which ?key= names (see
// core.SubtitleItem).

// viewSubtitle shows what a subtitle says and what cleaning takes out.
func (s *Server) viewSubtitle(w http.ResponseWriter, r *http.Request) {
	f, ok := s.pathFile(w, r)
	if !ok {
		return
	}
	v, err := s.Svc.ViewSubtitle(r.Context(), f, r.URL.Query().Get("key"))
	if err != nil {
		subtitleFail(w, err)
		return
	}
	writeJSON(w, v)
}

func (s *Server) cleanSubtitle(w http.ResponseWriter, r *http.Request) {
	f, ok := s.pathFile(w, r)
	if !ok {
		return
	}
	keep, ok := keepBody(w, r)
	if !ok {
		return
	}
	key, err := s.Svc.CleanSubtitle(r.Context(), f, r.URL.Query().Get("key"), keep)
	if err != nil {
		subtitleFail(w, err)
		return
	}
	writeJSON(w, map[string]string{"key": key})
}

// keepBody reads the indexes of the cues to leave as they are.
func keepBody(w http.ResponseWriter, r *http.Request) ([]int, bool) {
	var in struct {
		Keep []int `json:"keep"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, err)
		return nil, false
	}
	return in.Keep, true
}

func (s *Server) restoreSubtitle(w http.ResponseWriter, r *http.Request) {
	s.changeSubtitle(w, r, s.Svc.RestoreSubtitle)
}

// deleteSubtitle blacklists it too with ?block=1.
func (s *Server) deleteSubtitle(w http.ResponseWriter, r *http.Request) {
	s.changeSubtitle(w, r, func(ctx context.Context, f store.File, key string) error {
		return s.Svc.DeleteSubtitle(ctx, f, key, r.URL.Query().Get("block") == "1")
	})
}

// unblockSubtitle takes the one with hash ?key= off the blacklist.
func (s *Server) unblockSubtitle(w http.ResponseWriter, r *http.Request) {
	s.changeSubtitle(w, r, func(ctx context.Context, _ store.File, hash string) error {
		return s.Svc.Store.UnblockSubtitle(ctx, hash)
	})
}

func (s *Server) changeSubtitle(w http.ResponseWriter, r *http.Request, change func(context.Context, store.File, string) error) {
	f, ok := s.pathFile(w, r)
	if !ok {
		return
	}
	if err := change(r.Context(), f, r.URL.Query().Get("key")); err != nil {
		subtitleFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// addSubtitle puts an uploaded subtitle next to the video.
func (s *Server) addSubtitle(w http.ResponseWriter, r *http.Request) {
	f, ok := s.pathFile(w, r)
	if !ok {
		return
	}
	data, ok := subtitleBody(w, r)
	if !ok {
		return
	}
	key, err := s.Svc.AddSubtitle(r.Context(), f, r.PathValue("lang"), data)
	if err != nil {
		subtitleFail(w, err)
		return
	}
	writeJSON(w, map[string]string{"key": key})
}

// subtitleBody reads the file that somebody adds.
func subtitleBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	var in struct {
		Data []byte `json:"data"` // base64
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("choose a subtitle file of at most 5 MB"))
		return nil, false
	}
	return in.Data, true
}

func (s *Server) pathFile(w http.ResponseWriter, r *http.Request) (store.File, bool) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return store.File{}, false
	}
	f, err := s.Svc.Store.File(r.Context(), id)
	if err != nil {
		fail(w, err)
		return f, false
	}
	return f, true
}

func subtitleFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, core.ErrSubtitleLanguage):
		writeErr(w, http.StatusBadRequest, err)
	case errors.Is(err, core.ErrNoProvider):
		writeErr(w, http.StatusPreconditionFailed, err)
	case errors.Is(err, core.ErrNoSubtitle):
		writeErr(w, http.StatusNotFound, err)
	case errors.Is(err, subs.ErrNotText), errors.Is(err, core.ErrNotSRT):
		writeErr(w, http.StatusUnprocessableEntity, err)
	case errors.Is(err, core.ErrNothingToClean), errors.Is(err, core.ErrSubtitleChanged), errors.Is(err, core.ErrNotCleaned), errors.Is(err, core.ErrSubtitleReading),
		errors.Is(err, core.ErrSubtitleInVideo), errors.Is(err, core.ErrAlreadyCleaned):
		writeErr(w, http.StatusConflict, err)
	case errors.Is(err, subs.ErrQuota):
		writeErr(w, http.StatusTooManyRequests, errors.New("you have used all of today's OpenSubtitles downloads. Pick one from another site, or try again tomorrow"))
	case errors.Is(err, subs.ErrBusy):
		writeErr(w, http.StatusTooManyRequests, err)
	case errors.Is(err, subs.ErrUnknown):
		writeErr(w, http.StatusBadRequest, err)
	default:
		fail(w, err)
	}
}

// showTimeout is how long an action waits for qBittorrent to show its result.
const showTimeout = 3 * time.Second

func running(t qbit.Torrent) bool { return !t.Paused() }

// untilShown waits until qBittorrent tells the new state of these torrents. It
// takes an action at once, but goes on telling the old state until it looks
// again, every 1.5 seconds. A page that loads in between shows that nothing
// happened. Some never get there, such as one with an error that is paused.
func untilShown(ctx context.Context, qc qbitControls, shown func(qbit.Torrent) bool, hashes ...string) {
	ctx, cancel := context.WithTimeout(ctx, showTimeout)
	defer cancel()
	for {
		ts, err := qc.Torrents(ctx, "", hashes...)
		if err != nil || !slices.ContainsFunc(ts, func(t qbit.Torrent) bool { return !shown(t) }) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// pauseDownloads pauses or resumes the downloads with these ids in one go, or
// every one that isn't finished when there are none.
func (s *Server) pauseDownloads(pause bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			IDs []int64 `json:"ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		qc, ok := s.Svc.Torrent().(qbitControls)
		if !ok {
			writeErr(w, http.StatusNotImplemented, errors.New("this torrent client can't do that"))
			return
		}
		dls, err := s.Svc.Store.Downloads(r.Context(), 0, store.DownloadQueued, store.DownloadDownloading)
		if err != nil {
			fail(w, err)
			return
		}
		var hashes []string
		for _, d := range dls {
			if len(body.IDs) == 0 || slices.Contains(body.IDs, d.ID) {
				hashes = append(hashes, d.QbitID())
			}
		}
		if len(hashes) > 0 { // without any, qBittorrent would be asked for all it has
			do, shown := qc.Resume, running
			if pause {
				do, shown = qc.Pause, qbit.Torrent.Paused
			}
			if err := do(r.Context(), hashes...); err != nil {
				fail(w, err)
				return
			}
			untilShown(r.Context(), qc, shown, hashes...)
		}
		writeJSON(w, map[string]int{"changed": len(hashes)})
	}
}

func (s *Server) downloadAction(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	d, err := s.Svc.Store.Download(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	qc, ok := s.Svc.Torrent().(qbitControls)
	if !ok {
		writeErr(w, http.StatusNotImplemented, errors.New("this torrent client can't do that"))
		return
	}
	h := d.QbitID()
	shown := func(qbit.Torrent) bool { return true }
	switch r.PathValue("action") {
	case "pause":
		err, shown = qc.Pause(r.Context(), h), qbit.Torrent.Paused
	case "resume":
		err, shown = qc.Resume(r.Context(), h), running
	case "force":
		err, shown = qc.ForceStart(r.Context(), true, h), func(t qbit.Torrent) bool { return t.ForceStart }
	case "unforce":
		err, shown = qc.ForceStart(r.Context(), false, h), func(t qbit.Torrent) bool { return !t.ForceStart }
	case "recheck":
		err = qc.Recheck(r.Context(), h)
	case "reannounce":
		err = qc.Reannounce(r.Context(), h)
	case "top":
		err = qc.TopPriority(r.Context(), h)
	case "import":
		// Retry importing a finished download right away.
		if d.Status != store.DownloadCompleted {
			writeErr(w, http.StatusConflict, errors.New("this download is not finished"))
			return
		}
		d.StrikeCheckedAt = nil
		err = s.Svc.Store.UpdateDownload(r.Context(), &d)
		if err == nil {
			err = s.Svc.PollDownloads(r.Context())
		}
	default:
		writeErr(w, http.StatusNotFound, errors.New("unknown action"))
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	untilShown(r.Context(), qc, shown, h)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) transfer(w http.ResponseWriter, r *http.Request) {
	qc, ok := s.Svc.Torrent().(qbitControls)
	if !ok {
		writeJSON(w, map[string]any{})
		return
	}
	t, err := qc.Transfer(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, t)
}

func (s *Server) addToLibrary(w http.ResponseWriter, r *http.Request) {
	var body requestBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.TMDBID == 0 || (body.Type != "movie" && body.Type != "tv") {
		writeErr(w, http.StatusBadRequest, errors.New("need type (movie or tv) and tmdbId"))
		return
	}
	m, err := s.Svc.AddToLibrary(r.Context(), body.Type, body.TMDBID)
	if err != nil {
		fail(w, err)
		return
	}
	sum, _ := s.Svc.Summarize(r.Context(), m)
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, sum)
}

func (s *Server) downloadFiles(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	d, err := s.Svc.Store.Download(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	files, err := s.Svc.DownloadFiles(r.Context(), d)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, files)
}

func truthy(v string) bool { b, _ := strconv.ParseBool(v); return b }

// qbitPaths tells the settings page where qBittorrent puts the movie and
// TV categories, as placeholders for the save path fields.
func (s *Server) qbitPaths(w http.ResponseWriter, r *http.Request) {
	q, ok := s.Svc.Torrent().(interface {
		CategoryPaths(context.Context) (map[string]string, string, error)
	})
	if !ok {
		writeErr(w, http.StatusNotImplemented, errors.New("not supported"))
		return
	}
	paths, def, err := q.CategoryPaths(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	st := s.Svc.Settings().QBittorrent
	writeJSON(w, map[string]string{"movies": paths[st.MovieCategory], "tv": paths[st.TVCategory], "default": def})
}
