package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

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
	mux.HandleFunc("GET /api/play/style", s.getPlayStyle)
	mux.HandleFunc("PUT /api/play/style", s.putPlayStyle)
	mux.HandleFunc("POST /api/play", s.startPlay)
	mux.HandleFunc("POST /api/play/{id}/progress", s.playProgress)
	mux.HandleFunc("POST /api/play/{id}/stop", s.stopPlay)
	mux.HandleFunc("GET /api/play/{id}/{part...}", func(w http.ResponseWriter, r *http.Request) {
		s.Play.Serve(w, r, currentUser(r), r.PathValue("id"), r.PathValue("part"))
	})
	mux.HandleFunc("GET /api/playing", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.Play.Watching()) })
	mux.HandleFunc("DELETE /api/playing/{id}", s.endPlaying)
	mux.HandleFunc("GET /api/cast", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.Play.TVs()) })
	mux.HandleFunc("POST /api/cast", s.startCast)
	mux.HandleFunc("POST /api/cast/{device}/{action}", s.controlCast)
	// Outside /api: a TV can't sign in, the address itself is the key.
	tv := func(w http.ResponseWriter, r *http.Request) {
		s.Play.ServeTV(w, r, r.PathValue("id"), r.PathValue("part"))
	}
	mux.HandleFunc("GET /play/{id}/{part...}", tv)
	mux.HandleFunc("OPTIONS /play/{id}/{part...}", tv)
}

// isPlaying tells the calls apart that a player makes all the time.
func isPlaying(r *http.Request) bool {
	p := r.URL.Path
	return strings.HasPrefix(p, "/api/play/") && (r.Method == http.MethodGet || strings.HasSuffix(p, "/progress"))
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
	writeJSON(w, list)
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

func (s *Server) startPlay(w http.ResponseWriter, r *http.Request) {
	var req play.Request
	if !readBody(w, r, &req) {
		return
	}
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
	if err := s.Play.Seen(r.Context(), currentUser(r), r.PathValue("id"), rep); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) stopPlay(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Position *float64 `json:"position"`
	}
	if !readBody(w, r, &body) {
		return
	}
	if err := s.Play.Stop(r.Context(), currentUser(r), r.PathValue("id"), body.Position); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) endPlaying(w http.ResponseWriter, r *http.Request) {
	if err := s.Play.End(r.Context(), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) startCast(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TV string `json:"device"`
		// The rest is that of a playback, without what the screen can: seer
		// knows that of a TV.
		MediaID      int64    `json:"mediaId"`
		Season       int      `json:"season"`
		Episode      int      `json:"episode"`
		Audio        *int     `json:"audio"`
		Subtitle     *int     `json:"subtitle"`
		AudioLang    *string  `json:"audioLang"`
		SubtitleLang *string  `json:"subtitleLang"`
		Quality      string   `json:"quality"`
		Position     *float64 `json:"position"`
	}
	if !readBody(w, r, &body) {
		return
	}
	err := s.Play.Cast(r.Context(), currentUser(r), body.TV, play.Request{MediaID: body.MediaID, Season: body.Season, Episode: body.Episode,
		Audio: body.Audio, Subtitle: body.Subtitle, AudioLang: body.AudioLang, SubtitleLang: body.SubtitleLang, Quality: body.Quality, Position: body.Position})
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) controlCast(w http.ResponseWriter, r *http.Request) {
	var v play.Control
	if !readBody(w, r, &v) {
		return
	}
	if err := s.Play.Control(r.Context(), r.PathValue("device"), r.PathValue("action"), v); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
