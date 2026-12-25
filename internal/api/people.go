package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/HJSielcken/seer/internal/core"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/tmdb"
	"github.com/HJSielcken/seer/internal/webpush"
)

// peopleRoutes are problems, push messages, collections and clean-up.
func (s *Server) peopleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/problems", s.listProblems)
	mux.HandleFunc("POST /api/problems", s.reportProblem)
	mux.HandleFunc("POST /api/problems/{id}/answer", s.answerProblem)
	mux.HandleFunc("DELETE /api/problems/{id}", s.deleteProblem)
	mux.HandleFunc("GET /api/push", s.pushDevices)
	mux.HandleFunc("POST /api/push", s.addPush)
	mux.HandleFunc("POST /api/push/remove", s.removePush)
	mux.HandleFunc("POST /api/push/test", s.testPush)
	mux.HandleFunc("GET /api/collections/of/{id}", s.movieCollection)
	mux.HandleFunc("PUT /api/collections/{id}/follow", s.followCollection)
	mux.HandleFunc("DELETE /api/collections/{id}/follow", s.unfollowCollection)
	mux.HandleFunc("GET /api/cleanup", s.cleanup)
	mux.HandleFunc("PUT /api/cleanup/{id}/keep", s.keepTitle)
	mux.HandleFunc("DELETE /api/cleanup/{id}/keep", s.keepTitle)
}

// ---------------------------------------------------------------- problems

type problemView struct {
	store.Problem
	Media *store.Media `json:"media"`
}

// listProblems shows everyone's to who manages the library, or only their own
// with ?mine=1. Others only ever see their own.
func (s *Server) listProblems(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	u, userID := currentUser(r), ""
	if !u.Can(store.PermManageLibrary) || truthy(q.Get("mine")) {
		userID = u.ID
	}
	mediaID, _ := strconv.ParseInt(q.Get("media"), 10, 64)
	ps, err := s.Svc.Store.Problems(r.Context(), userID, q.Get("status"), mediaID)
	if err != nil {
		fail(w, err)
		return
	}
	media := map[int64]*store.Media{}
	out := make([]problemView, 0, len(ps))
	for _, p := range ps {
		if _, ok := media[p.MediaID]; !ok {
			m, err := s.Svc.Store.Media(r.Context(), p.MediaID)
			if err != nil {
				continue // removed a moment ago
			}
			media[p.MediaID] = &m
		}
		out = append(out, problemView{p, media[p.MediaID]})
	}
	writeJSON(w, out)
}

func (s *Server) reportProblem(w http.ResponseWriter, r *http.Request) {
	var b struct {
		MediaID int64  `json:"mediaId"`
		Season  *int   `json:"season"`
		Episode *int   `json:"episode"`
		Kind    string `json:"kind"`
		Text    string `json:"text"`
		Tell    bool   `json:"tell"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&b); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	u := currentUser(r)
	p, err := s.Svc.ReportProblem(r.Context(), store.Problem{MediaID: b.MediaID, Season: b.Season, Episode: b.Episode,
		Kind: b.Kind, Text: b.Text, Tell: b.Tell, UserID: u.ID, UserName: u.Name})
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, p)
}

func (s *Server) answerProblem(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var b struct {
		Answer string `json:"answer"`
		Solved bool   `json:"solved"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&b); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	p, err := s.Svc.AnswerProblem(r.Context(), id, b.Answer, b.Solved, currentUser(r))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, p)
}

// deleteProblem lets people take back a report, and who manages the library
// tidy up.
func (s *Server) deleteProblem(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	p, err := s.Svc.Store.Problem(r.Context(), id)
	u := currentUser(r)
	if err == nil && p.UserID != u.ID && !u.Can(store.PermManageLibrary) {
		err = store.ErrNotFound // somebody else's is none of their business
	}
	if err == nil {
		err = s.Svc.Store.DeleteProblem(r.Context(), id)
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- push

// pushDevices tells the browser which key to subscribe with, and which
// devices of this user are on.
func (s *Server) pushDevices(w http.ResponseWriter, r *http.Request) {
	list, err := s.Svc.Store.PushSubscriptions(r.Context(), currentUser(r).ID)
	if err != nil {
		fail(w, err)
		return
	}
	key := ""
	if s.Svc.Push != nil {
		key = s.Svc.Push.PublicKey()
	}
	writeJSON(w, map[string]any{"key": key, "devices": list})
}

// pushBody is a browser's PushSubscription as JSON.
type pushBody struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
	Device string `json:"device"`
}

func readPush(w http.ResponseWriter, r *http.Request) (b pushBody, ok bool) {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&b); err != nil || b.Endpoint == "" {
		writeErr(w, http.StatusBadRequest, errors.New("need a push subscription"))
		return b, false
	}
	return b, true
}

func (s *Server) addPush(w http.ResponseWriter, r *http.Request) {
	b, ok := readPush(w, r)
	if !ok {
		return
	}
	if s.Svc.Push == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("push notifications are off. The log says why"))
		return
	}
	if err := webpush.Check(webpush.Subscription{Endpoint: b.Endpoint, P256dh: b.Keys.P256dh, Auth: b.Keys.Auth}); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	device := strings.TrimSpace(b.Device)
	if d := []rune(device); len(d) > 60 {
		device = string(d[:60])
	}
	if err := s.Svc.Store.SavePush(r.Context(), store.PushSubscription{Endpoint: b.Endpoint, UserID: currentUser(r).ID,
		P256dh: b.Keys.P256dh, Auth: b.Keys.Auth, Device: device}); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) removePush(w http.ResponseWriter, r *http.Request) {
	b, ok := readPush(w, r)
	if !ok {
		return
	}
	if err := s.Svc.Store.DeletePush(r.Context(), b.Endpoint, currentUser(r).ID); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// testPush sends a message to one of the user's own devices.
func (s *Server) testPush(w http.ResponseWriter, r *http.Request) {
	b, ok := readPush(w, r)
	if !ok {
		return
	}
	list, err := s.Svc.Store.PushSubscriptions(r.Context(), currentUser(r).ID)
	if err != nil {
		fail(w, err)
		return
	}
	i := slices.IndexFunc(list, func(p store.PushSubscription) bool { return p.Endpoint == b.Endpoint })
	if i < 0 {
		writeErr(w, http.StatusNotFound, errors.New("notifications are not on for this device"))
		return
	}
	if err := s.Svc.SendPush(r.Context(), list[i], "Test from seer", "If you can read this, notifications work.", "profile"); err != nil {
		if errors.Is(err, webpush.ErrGone) {
			err = errors.New("this device no longer takes messages. Switch notifications on again")
		}
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- collections

type partView struct {
	Hit
	ReleaseDate string `json:"releaseDate"`
	Requested   bool   `json:"requested"` // by this user, and not declined
}

// movieCollection is the collection a movie belongs to, or null.
func (s *Server) movieCollection(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	c, ok, err := s.Svc.MovieCollection(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	if !ok {
		writeJSON(w, nil)
		return
	}
	// The movie the page is about stays, also when it is hidden.
	hidden := s.hidden(r)
	c.Parts = without(c.Parts, func(p tmdb.Part) bool { return p.TMDBID != id && hidden.title("movie", p.TMDBID) })
	plain := make([]tmdb.Result, len(c.Parts))
	for i, p := range c.Parts {
		plain[i] = p.Result
	}
	parts := make([]partView, len(c.Parts))
	for i, h := range s.hits(r.Context(), plain) {
		parts[i] = partView{Hit: h, ReleaseDate: c.Parts[i].ReleaseDate}
		if h.MediaID != 0 {
			parts[i].Requested, _ = s.Svc.Store.HasRequest(r.Context(), h.MediaID, currentUser(r).ID, 0)
		}
	}
	out := map[string]any{"id": c.ID, "name": c.Name, "parts": parts, "followedBy": nil}
	if f, err := s.Svc.Store.Collection(r.Context(), c.ID); err == nil {
		out["followedBy"] = f.UserName
	}
	writeJSON(w, out)
}

func (s *Server) followCollection(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	u := currentUser(r)
	n, err := s.Svc.FollowCollection(r.Context(), id, core.Requester{ID: u.ID, Name: u.Name, Approved: true})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]int{"added": n})
}

func (s *Server) unfollowCollection(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.Svc.Store.DeleteCollection(r.Context(), id); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- clean-up

func (s *Server) cleanup(w http.ResponseWriter, r *http.Request) {
	list, err := s.Svc.Cleanup(r.Context(), truthy(r.URL.Query().Get("refresh")))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, list)
}

func (s *Server) keepTitle(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err == nil {
		_, err = s.Svc.Store.Media(r.Context(), id)
	}
	if err == nil {
		err = s.Svc.Store.KeepTitle(r.Context(), id, currentUser(r).Name, r.Method == http.MethodPut)
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
