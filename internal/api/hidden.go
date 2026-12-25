package api

import (
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/tmdb"
)

// hiddenRoutes are the titles people hid for themselves. Pages where people
// look for something to watch leave them out: the library, search, Home, the
// calendar and suggestions. What is about managing (downloads, requests,
// problems, clean-up) shows everything.
func (s *Server) hiddenRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/hidden", s.listHidden)
	mux.HandleFunc("PUT /api/hidden/{type}/{id}", s.hideTitle)
	mux.HandleFunc("DELETE /api/hidden/{type}/{id}", s.showTitle)
}

type hiddenKey struct {
	typ string
	id  int64
}

// hiddenSet is what one user hid.
type hiddenSet struct {
	titles map[hiddenKey]bool
	media  map[int64]bool // those in the library, by media id
}

func (h hiddenSet) title(typ string, tmdbID int64) bool { return h.titles[hiddenKey{typ, tmdbID}] }

// results leaves out what is hidden.
func (h hiddenSet) results(rs []tmdb.Result) []tmdb.Result {
	return without(rs, func(r tmdb.Result) bool { return h.title(r.Type, r.TMDBID) })
}

// without is list without what is hidden, as a new list that is never null.
func without[T any](list []T, hidden func(T) bool) []T {
	out := make([]T, 0, len(list))
	for _, x := range list {
		if !hidden(x) {
			out = append(out, x)
		}
	}
	return out
}

// hidden is what the user hid. It is empty with ?hidden=1, for who manages
// files and has to be able to pick any title.
func (s *Server) hidden(r *http.Request) hiddenSet {
	h := hiddenSet{map[hiddenKey]bool{}, map[int64]bool{}}
	if truthy(r.URL.Query().Get("hidden")) {
		return h
	}
	list, err := s.Svc.Store.HiddenTitles(r.Context(), currentUser(r).ID)
	if err != nil {
		s.Log.Warn("hidden titles", "err", err)
	}
	for _, t := range list {
		h.titles[hiddenKey{t.Type, t.TMDBID}] = true
		if t.MediaID != 0 {
			h.media[t.MediaID] = true
		}
	}
	return h
}

func (s *Server) listHidden(w http.ResponseWriter, r *http.Request) {
	list, err := s.Svc.Store.HiddenTitles(r.Context(), currentUser(r).ID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, list)
}

// hiddenPath reads which title a call is about.
func hiddenPath(w http.ResponseWriter, r *http.Request) (typ string, id int64, ok bool) {
	typ = r.PathValue("type")
	id, err := pathID(r)
	if err == nil && (id <= 0 || !slices.Contains([]string{"movie", "tv"}, typ)) {
		err = errors.New("need movie or tv, and the id TMDB has for it")
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
	}
	return typ, id, err == nil
}

func (s *Server) hideTitle(w http.ResponseWriter, r *http.Request) {
	typ, id, ok := hiddenPath(w, r)
	if !ok {
		return
	}
	h, err := s.titleToHide(r, typ, id)
	if err == nil {
		err = s.Svc.Store.HideTitle(r.Context(), currentUser(r).ID, h)
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// titleToHide looks up what the list of hidden titles shows.
func (s *Server) titleToHide(r *http.Request, typ string, id int64) (store.HiddenTitle, error) {
	h := store.HiddenTitle{Type: typ, TMDBID: id}
	m, err := s.Svc.Store.MediaByTMDB(r.Context(), typ, id)
	if err == nil {
		h.Title, h.Year, h.PosterPath = m.Title, m.Year, m.PosterPath
		return h, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return h, err
	}
	date := ""
	if typ == "movie" {
		mv, err := s.Svc.TMDB().Movie(r.Context(), id)
		if err != nil {
			return h, err
		}
		h.Title, h.PosterPath, date = mv.Title, mv.PosterPath, mv.ReleaseDate
	} else {
		sh, err := s.Svc.TMDB().Show(r.Context(), id)
		if err != nil {
			return h, err
		}
		h.Title, h.PosterPath, date = sh.Name, sh.PosterPath, sh.FirstAirDate
	}
	if len(date) >= 4 {
		h.Year, _ = strconv.Atoi(date[:4])
	}
	return h, nil
}

func (s *Server) showTitle(w http.ResponseWriter, r *http.Request) {
	typ, id, ok := hiddenPath(w, r)
	if !ok {
		return
	}
	if err := s.Svc.Store.ShowTitle(r.Context(), currentUser(r).ID, typ, id); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
