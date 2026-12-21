package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/HJSielcken/seer/internal/core"
)

// arrPreview reads Sonarr and Radarr and says what an import would do.
func (s *Server) arrPreview(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Sonarr core.ArrSource `json:"sonarr"`
		Radarr core.ArrSource `json:"radarr"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	p, err := s.Svc.PreviewArr(r.Context(), body.Sonarr, body.Radarr)
	switch {
	case errors.Is(err, core.ErrArrInput):
		writeErr(w, http.StatusBadRequest, err)
	case err != nil:
		fail(w, err)
	default:
		writeJSON(w, p)
	}
}

// arrStart imports a preview in the background; arrStatus follows it.
func (s *Server) arrStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID        string              `json:"id"`
		Qualities map[string][]string `json:"qualities"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	u := currentUser(r)
	err := s.Svc.StartArrImport(s.Base, body.ID, body.Qualities, core.Requester{ID: u.ID, Name: u.Name, Approved: true})
	switch {
	case errors.Is(err, core.ErrArrRunning), errors.Is(err, core.ErrArrExpired):
		writeErr(w, http.StatusConflict, err)
	case err != nil:
		writeErr(w, http.StatusBadRequest, err)
	default:
		w.WriteHeader(http.StatusAccepted)
	}
}

func (s *Server) arrStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.Svc.ArrStatus())
}
