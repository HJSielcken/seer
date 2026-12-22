package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/HJSielcken/seer/internal/core"
)

// managedFiles lists the files of a title and what deleting them involves.
func (s *Server) managedFiles(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	files, err := s.Svc.ManagedFiles(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, files)
}

// deleteFiles deletes the chosen files from disk.
func (s *Server) deleteFiles(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var body core.DeleteFiles
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Files) == 0 {
		writeErr(w, http.StatusBadRequest, errors.New("choose the files to delete"))
		return
	}
	res, err := s.Svc.DeleteFiles(r.Context(), id, body, currentUser(r).Name)
	if errors.Is(err, core.ErrFilesChanged) {
		writeErr(w, http.StatusConflict, err)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, res)
}
