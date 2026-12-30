package api

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/core"
	"github.com/HJSielcken/seer/internal/play"
	"github.com/HJSielcken/seer/internal/store"
)

// playRoutes are for watching in the browser and on a TV.
func (s *Server) playRoutes(mux *http.ServeMux) {
	if s.Play == nil {
		return // in tests of something else
	}
	mux.HandleFunc("GET /api/play/info/{id}", s.playInfo)
	mux.HandleFunc("GET /api/play/continue", s.playContinue)
	mux.HandleFunc("PUT /api/play/watched", s.putWatched)
	mux.HandleFunc("GET /api/favorites", s.favorites)
	mux.HandleFunc("PUT /api/favorites/{id}", s.setFavorite(true))
	mux.HandleFunc("DELETE /api/favorites/{id}", s.setFavorite(false))
	mux.HandleFunc("GET /api/play/style", s.getPlayStyle)
	mux.HandleFunc("PUT /api/play/style", s.putPlayStyle)
	mux.HandleFunc("POST /api/play", s.startPlay)
	mux.HandleFunc("POST /api/play/{id}/progress", s.playProgress)
	mux.HandleFunc("POST /api/play/{id}/delay", s.delaySubtitle)
	mux.HandleFunc("POST /api/play/{id}/subtitles", s.playSubtitles)
	mux.HandleFunc("POST /api/play/{id}/stop", s.stopPlay)
	mux.HandleFunc("GET /api/play/orders/{id}", s.playOrders)
	mux.HandleFunc("GET /api/play/{id}/{part...}", func(w http.ResponseWriter, r *http.Request) {
		s.Play.Serve(w, r, currentUser(r), r.PathValue("id"), r.PathValue("part"))
	})
	// For the list of devices, see play.Move.
	mux.HandleFunc("GET /api/screens", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, s.Play.Screens(currentUser(r), r.URL.Query().Get("self")))
	})
	mux.HandleFunc("POST /api/screens/open", s.openScreen)
	mux.HandleFunc("POST /api/move", s.moveVideo)
	mux.HandleFunc("GET /api/move/{id}", s.videoMoved)
	s.streamRoutes(mux)
	mux.HandleFunc("GET /api/playing", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.Play.Watching(s.from(r))) })
	mux.HandleFunc("DELETE /api/playing/{id}", s.endPlaying)
	mux.HandleFunc("GET /api/cast", s.casts)
	mux.HandleFunc("POST /api/cast", s.startCast)
	mux.HandleFunc("POST /api/cast/{device}/{action}", s.controlCast)
	// For a browser or app that casts by itself, see play.Link.
	mux.HandleFunc("POST /api/cast/links", s.linkCast)
	mux.HandleFunc("GET /api/cast/links/{key}", s.castOrders)
	mux.HandleFunc("POST /api/cast/links/{key}", s.castAnswer)
	// For seer's app on an LG TV, see play.AppOpen.
	mux.HandleFunc("POST /api/tv/app", s.appOnTV)
	mux.HandleFunc("POST /api/tv/play", s.playOnTV)
	mux.HandleFunc("GET /api/tv/links/{key}", s.castOrders)
	mux.HandleFunc("POST /api/tv/links/{key}", s.castAnswer)
	// Outside /api: a TV can't sign in, the address itself is the key.
	tv := func(w http.ResponseWriter, r *http.Request) {
		s.Play.ServeTV(w, r, r.PathValue("id"), r.PathValue("part"))
	}
	mux.HandleFunc("GET /play/{id}/{part...}", tv)
	// seer's own player, which the TV opens. It stands here so that a sign-in in
	// front of seer has one address to leave alone.
	mux.HandleFunc("GET /play/tv/{file...}", s.tvPlayer)
	mux.HandleFunc("OPTIONS /play/{id}/{part...}", tv)
}

func (s *Server) tvPlayer(w http.ResponseWriter, r *http.Request) {
	file := cmp.Or(r.PathValue("file"), "index.html")
	w.Header().Set("Cache-Control", "no-cache")
	if strings.HasPrefix(file, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	b, err := fs.ReadFile(s.Web, "tv/"+file)
	if err != nil {
		w.Header().Set("Cache-Control", "no-cache")
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, file, time.Time{}, bytes.NewReader(b))
}

// isPlaying tells the calls apart that a player makes all the time.
func isPlaying(r *http.Request) bool {
	p := r.URL.Path
	return strings.HasPrefix(p, "/api/cast/links/") || strings.HasPrefix(p, "/api/tv/") || strings.HasPrefix(p, "/api/move/") || r.Method == http.MethodGet && strings.HasPrefix(p, "/api/streams/") || p == "/api/screens/open" || strings.HasPrefix(p, "/api/play/") && (r.Method == http.MethodGet || strings.HasSuffix(p, "/progress"))
}

func readBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("seer can't read this request"))
		return false
	}
	return true
}

func (s *Server) playInfo(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	u := currentUser(r)
	if !u.Can(store.PermWatch) && !u.Can(store.PermCast) {
		writeJSON(w, play.Info{Items: []play.Progress{}})
		return
	}
	info, err := s.Play.Info(r.Context(), u, id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, info)
}

func (s *Server) playContinue(w http.ResponseWriter, r *http.Request) {
	list, err := s.Play.Continue(r.Context(), currentUser(r))
	if err != nil {
		fail(w, err)
		return
	}
	h := s.hidden(r)
	writeJSON(w, without(list, func(g play.Going) bool { return h.media[g.MediaID] || h.title(g.Type, g.TMDBID) }))
}

func (s *Server) putWatched(w http.ResponseWriter, r *http.Request) {
	var m play.Mark
	if !readBody(w, r, &m) {
		return
	}
	if err := s.Play.SetWatched(r.Context(), currentUser(r), m); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) favorites(w http.ResponseWriter, r *http.Request) {
	f, err := s.Play.Favorites(r.Context(), currentUser(r))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, f)
}

func (s *Server) setFavorite(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if err := s.Play.SetFavorite(r.Context(), currentUser(r), id, on); err != nil {
			fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) getPlayStyle(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.Play.Style(r.Context(), currentUser(r).ID))
}

func (s *Server) putPlayStyle(w http.ResponseWriter, r *http.Request) {
	st := s.Play.Style(r.Context(), currentUser(r).ID)
	if !readBody(w, r, &st) {
		return
	}
	st, err := s.Play.SetStyle(r.Context(), currentUser(r), st)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, st)
}

// from tells which device a call comes from. Its address stays unknown when it is
// that of a proxy that isn't in SEER_TRUSTED_PROXY.
func (s *Server) from(r *http.Request) play.From {
	var f play.From
	if c, err := r.Cookie(sessionCookie); err == nil {
		f.Session = c.Value
	}
	if a, err := netip.ParseAddrPort(r.RemoteAddr); err == nil && (r.Header.Get("X-Forwarded-For") == "" || s.trustedProxy(a.Addr().Unmap())) {
		f.Address = s.clientIP(r)
	}
	return f
}

func (s *Server) startPlay(w http.ResponseWriter, r *http.Request) {
	var req play.Request
	if !readBody(w, r, &req) {
		return
	}
	req.From = s.from(r)
	p, err := s.Play.Start(r.Context(), currentUser(r), req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, p)
}

func (s *Server) playProgress(w http.ResponseWriter, r *http.Request) {
	var rep play.Report
	if !readBody(w, r, &rep) {
		return
	}
	said, err := s.Play.Seen(r.Context(), currentUser(r), r.PathValue("id"), rep)
	if err != nil {
		fail(w, err)
		return
	}
	if said != (play.Said{}) {
		writeJSON(w, said)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) delaySubtitle(w http.ResponseWriter, r *http.Request) {
	var d play.Delay
	if !readBody(w, r, &d) {
		return
	}
	if err := s.Play.SetDelay(r.Context(), currentUser(r), r.PathValue("id"), d); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) playSubtitles(w http.ResponseWriter, r *http.Request) {
	var c play.Changed
	if !readBody(w, r, &c) {
		return
	}
	out, err := s.Play.SubtitlesChanged(r.Context(), currentUser(r), r.PathValue("id"), c)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, out)
}

func (s *Server) stopPlay(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Position *float64 `json:"position"`
		Next     bool     `json:"next"` // the next episode starts there
	}
	if !readBody(w, r, &body) {
		return
	}
	if err := s.Play.Stop(r.Context(), currentUser(r), r.PathValue("id"), body.Position, body.Next); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// openScreen is a phone or browser that has seer open, and waits for a video.
func (s *Server) openScreen(w http.ResponseWriter, r *http.Request) {
	var o play.OpenOn
	if !readBody(w, r, &o) {
		return
	}
	o.From = s.from(r)
	m, err := s.Play.Open(r.Context(), currentUser(r), o)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]*play.Moving{"move": m}) // one that failed isn't handed out
}

// moveVideo has a video go on on another device.
func (s *Server) moveVideo(w http.ResponseWriter, r *http.Request) {
	var body struct {
		MediaID  int64      `json:"mediaId"` // these three when it plays nowhere yet
		Season   int        `json:"season"`
		Episode  int        `json:"episode"`
		Stream   string     `json:"stream"` // in place of them
		From     play.Place `json:"from"`
		To       play.Place `json:"to"`
		Audio    *int       `json:"audio"`
		Subtitle *int       `json:"subtitle"`
		Position *float64   `json:"position"`
		Paused   bool       `json:"paused"`
	}
	if !readBody(w, r, &body) {
		return
	}
	u := currentUser(r)
	fromScreen := play.IsScreen(body.From.TV)
	if fromScreen && !u.Can(store.PermWatch) || (body.From.TV != "" && !fromScreen || body.To.TV != "") && !u.Can(store.PermCast) || body.To.TV == "" && !u.Can(store.PermWatch) && !u.Can(store.PermCast) || body.To.Screen != "" && !u.Can(store.PermWatch) {
		writeErr(w, http.StatusForbidden, errors.New("you may not play there"))
		return
	}
	m, err := s.Play.Move(r.Context(), u, play.MoveRequest{From: body.From, To: body.To, Wish: play.Request{MediaID: body.MediaID, Season: body.Season, Episode: body.Episode, Stream: body.Stream, Audio: body.Audio, Subtitle: body.Subtitle, Position: body.Position, Paused: body.Paused}})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, m)
}

// videoMoved tells how that goes, as soon as there is news.
func (s *Server) videoMoved(w http.ResponseWriter, r *http.Request) {
	m, err := s.Play.Moved(r.Context(), currentUser(r), r.PathValue("id"), r.URL.Query().Get("was"))
	if err != nil {
		fail(w, err)
		return
	}
	m.Error = core.Sentence(m.Error)
	writeJSON(w, m)
}

func (s *Server) endPlaying(w http.ResponseWriter, r *http.Request) {
	if err := s.Play.End(r.Context(), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// castRequest is that of a playback, without what the screen can: seer knows
// that of a TV.
type castRequest struct {
	MediaID      int64    `json:"mediaId"`
	Season       int      `json:"season"`
	Episode      int      `json:"episode"`
	Stream       string   `json:"stream"`
	Audio        *int     `json:"audio"`
	Subtitle     *int     `json:"subtitle"`
	AudioLang    *string  `json:"audioLang"`
	SubtitleLang *string  `json:"subtitleLang"`
	Quality      string   `json:"quality"`
	Position     *float64 `json:"position"`
	Move         string   `json:"move"`
}

func (c castRequest) request() play.Request {
	return play.Request{MediaID: c.MediaID, Season: c.Season, Episode: c.Episode, Stream: c.Stream, Audio: c.Audio, Subtitle: c.Subtitle,
		AudioLang: c.AudioLang, SubtitleLang: c.SubtitleLang, Quality: c.Quality, Position: c.Position, Move: c.Move}
}

func (s *Server) startCast(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TV string `json:"device"`
		castRequest
	}
	if !readBody(w, r, &body) {
		return
	}
	if err := s.Play.Cast(r.Context(), currentUser(r), body.TV, body.request()); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) linkCast(w http.ResponseWriter, r *http.Request) {
	var body struct {
		play.Link
		castRequest
	}
	if !readBody(w, r, &body) {
		return
	}
	l, err := s.Play.CastThrough(r.Context(), currentUser(r), body.Link, body.request())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, l)
}

func (s *Server) appOnTV(w http.ResponseWriter, r *http.Request) {
	var a play.AppOnTV
	if !readBody(w, r, &a) {
		return
	}
	from, _, _ := net.SplitHostPort(r.RemoteAddr)
	key, err := s.Play.AppOpen(r.Context(), currentUser(r), a, from)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]string{"key": key})
}

// playOnTV is somebody who pressed Play in the app on the TV itself.
func (s *Server) playOnTV(w http.ResponseWriter, r *http.Request) {
	var body struct {
		App    play.AppOnTV `json:"app"`
		Paused bool         `json:"paused"`
		castRequest
	}
	if !readBody(w, r, &body) {
		return
	}
	req := body.request()
	req.Paused = body.Paused
	from, _, _ := net.SplitHostPort(r.RemoteAddr)
	key, err := s.Play.AppPlays(r.Context(), currentUser(r), body.App, from, req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]string{"key": key})
}

// casts is what plays on the TVs, and on the other phones and browsers of who asks.
func (s *Server) casts(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if !u.Can(store.PermCast) && !u.Can(store.PermWatch) {
		writeErr(w, http.StatusForbidden, errors.New("you don't have permission for that"))
		return
	}
	writeJSON(w, s.Play.CastsFor(u, r.URL.Query().Get("self")))
}

// playOrders is what the player of a phone or browser asks all the time, see play.Steer.
func (s *Server) playOrders(w http.ResponseWriter, r *http.Request) {
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	list, err := s.Play.OrdersHere(r.Context(), currentUser(r), r.PathValue("id"), after)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"orders": list})
}

func (s *Server) castOrders(w http.ResponseWriter, r *http.Request) {
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	list, err := s.Play.Orders(r.Context(), currentUser(r), r.PathValue("key"), after)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"orders": list})
}

func (s *Server) castAnswer(w http.ResponseWriter, r *http.Request) {
	var a play.Answer
	if !readBody(w, r, &a) {
		return
	}
	if err := s.Play.Answered(currentUser(r), r.PathValue("key"), a); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) controlCast(w http.ResponseWriter, r *http.Request) {
	var v play.Control
	if !readBody(w, r, &v) {
		return
	}
	device, action := r.PathValue("device"), r.PathValue("action")
	do := s.Play.Control
	if play.IsScreen(device) {
		do = func(ctx context.Context, device, action string, v play.Control) error {
			return s.Play.Steer(ctx, currentUser(r), device, action, v)
		}
	}
	if err := do(r.Context(), device, action, v); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
