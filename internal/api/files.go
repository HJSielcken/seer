package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/HJSielcken/seer/internal/core"
	"github.com/HJSielcken/seer/internal/store"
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

// moveTarget describes a title files can be moved to (?type=&tmdbId=).
func (s *Server) moveTarget(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.URL.Query().Get("tmdbId"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("need type and tmdbId"))
		return
	}
	t, err := s.Svc.MoveTarget(r.Context(), r.URL.Query().Get("type"), id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, t)
}

// moveFiles gives files in the library to another movie or episode.
func (s *Server) moveFiles(w http.ResponseWriter, r *http.Request) {
	s.move(w, r, s.Svc.MoveFiles)
}

// moveDownload does the same for a download that still runs. It can add a
// title and replace files, so managing downloads alone isn't enough.
func (s *Server) moveDownload(w http.ResponseWriter, r *http.Request) {
	if !currentUser(r).Can(store.PermManageLibrary) {
		writeErr(w, http.StatusForbidden, errors.New("you need permission to manage the library"))
		return
	}
	s.move(w, r, s.Svc.MoveDownload)
}

func (s *Server) move(w http.ResponseWriter, r *http.Request, do func(context.Context, int64, core.Move, string) (core.Moved, error)) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var body core.Move
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	res, err := do(r.Context(), id, body, currentUser(r).Name)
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

// fileDetails tells what is in a file: codecs, sound and subtitle tracks.
func (s *Server) fileDetails(w http.ResponseWriter, r *http.Request) {
	f, ok := s.pathFile(w, r)
	if !ok {
		return
	}
	d, err := s.Svc.FileDetails(r.Context(), f)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, d)
}
