package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/relay"
	"github.com/HJSielcken/seer/internal/release"
)

// An experiment: the browser downloads a torrent itself and plays it while it
// comes in. See internal/relay for what seer does for it.

var errStreamOff = errors.New("streaming in the browser is off, see Settings → General")

func (s *Server) streamRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/stream", s.newStream)
	mux.HandleFunc("GET /api/stream/{id}", s.streamDown)
	mux.HandleFunc("POST /api/stream/{id}", s.streamUp)
}

func (s *Server) newStream(w http.ResponseWriter, r *http.Request) {
	if !s.Svc.Settings().StreamInBrowser {
		writeErr(w, http.StatusForbidden, errStreamOff)
		return
	}
	var body struct {
		Release release.Release `json:"release"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	hash, magnet, err := s.Svc.MagnetOf(r.Context(), body.Release)
	if err != nil {
		fail(w, err)
		return
	}
	id, err := s.relay.New(currentUser(r).ID, hash, relay.Trackers(magnet))
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	s.Log.Info("stream in the browser", "release", body.Release.Title, "user", currentUser(r).Name)
	writeJSON(w, map[string]string{"id": id, "infoHash": hash})
}

// streamDown is what the peers send, for as long as the page is open.
func (s *Server) streamDown(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Accel-Buffering", "no") // nginx would keep it for a while
	out := http.NewResponseController(w)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(s.Base, cancel)() // seer stops
	err := s.relay.Run(ctx, r.PathValue("id"), currentUser(r).ID, func(frame []byte, idle bool) error {
		_ = out.SetWriteDeadline(time.Now().Add(time.Minute)) // a phone that is gone
		_, err := w.Write(frame)
		if err == nil && idle {
			err = out.Flush()
		}
		return err
	})
	if errors.Is(err, relay.ErrGone) {
		writeErr(w, http.StatusGone, err)
	}
	_ = out.SetWriteDeadline(time.Time{})
}

// streamUp is what the page sends to the peers.
func (s *Server) streamUp(w http.ResponseWriter, r *http.Request) {
	err := s.relay.Send(r.PathValue("id"), currentUser(r).ID, http.MaxBytesReader(w, r.Body, 4<<20))
	switch {
	case errors.Is(err, relay.ErrGone):
		writeErr(w, http.StatusGone, err)
	case err != nil:
		writeErr(w, http.StatusBadRequest, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// streaming tells the calls of a stream, which come many times a second and
// last as long as a film, from the rest.
func streaming(path string) bool { return strings.HasPrefix(path, "/api/stream/") }
