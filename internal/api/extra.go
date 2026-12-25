package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/core"
	"github.com/HJSielcken/seer/internal/store"
)

// requestView is a request with what the UI needs to show it.
type requestView struct {
	store.Request
	Media *core.Summary `json:"media"`
}

func (s *Server) listRequests(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	userID := r.URL.Query().Get("user")
	if !u.Can(store.PermManageRequests) {
		userID = u.ID // users only see their own
	}
	reqs, err := s.Svc.Store.Requests(r.Context(), userID, r.URL.Query().Get("status"), queryInt(r, "limit"))
	if err != nil {
		fail(w, err)
		return
	}
	cache := map[int64]*core.Summary{}
	out := make([]requestView, 0, len(reqs))
	for _, q := range reqs {
		if q.Removed != nil {
			out = append(out, requestView{Request: q, Media: &core.Summary{Media: *q.Removed}})
			continue
		}
		sum, ok := cache[q.MediaID]
		if !ok {
			if m, err := s.Svc.Store.Media(r.Context(), q.MediaID); err == nil {
				if sm, err := s.Svc.Summarize(r.Context(), m); err == nil {
					sum = &sm
				}
			}
			cache[q.MediaID] = sum
		}
		out = append(out, requestView{Request: q, Media: sum})
	}
	writeJSON(w, out)
}

func (s *Server) decideRequest(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var approve bool
	switch r.PathValue("decision") {
	case "approve":
		approve = true
	case "decline":
	default:
		writeErr(w, http.StatusBadRequest, errors.New("approve or decline"))
		return
	}
	var req store.Request
	if approve {
		req, err = s.Svc.DecideRequest(r.Context(), id, true, currentUser(r).Name)
	} else {
		var body struct {
			Reason string `json:"reason"`
		}
		// Without a body there is no reason.
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if body.Reason, err = core.CleanNote(body.Reason); err != nil {
			fail(w, err)
			return
		}
		req, err = s.Svc.DeclineRequest(r.Context(), id, currentUser(r).Name, body.Reason)
	}
	if errors.Is(err, core.ErrDecided) {
		writeErr(w, http.StatusConflict, err)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, req)
}

// withdrawable resolves the request in the path when the user may withdraw it.
// Everyone can take back their own, before and after approval; what others
// asked for as well stays. Someone else's takes the permission for it.
func (s *Server) withdrawable(w http.ResponseWriter, r *http.Request) (store.Request, bool) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return store.Request{}, false
	}
	req, err := s.Svc.Store.Request(r.Context(), id)
	if err != nil {
		fail(w, err)
		return req, false
	}
	u := currentUser(r)
	if !u.Can(store.PermManageRequests) && req.UserID != u.ID {
		writeErr(w, http.StatusForbidden, errors.New("you don't have permission for that"))
		return req, false
	}
	return req, true
}

// planWithdrawal tells what withdrawing a request would do.
func (s *Server) planWithdrawal(w http.ResponseWriter, r *http.Request) {
	req, ok := s.withdrawable(w, r)
	if !ok {
		return
	}
	plan, err := s.Svc.PlanWithdrawal(r.Context(), req)
	s.withdrawal(w, plan, err)
}

func (s *Server) withdrawRequest(w http.ResponseWriter, r *http.Request) {
	req, ok := s.withdrawable(w, r)
	if !ok {
		return
	}
	done, err := s.Svc.WithdrawRequest(r.Context(), req.ID, truthy(r.URL.Query().Get("deleteDownloads")), currentUser(r).Name)
	s.withdrawal(w, done, err)
}

func (s *Server) withdrawal(w http.ResponseWriter, v core.Withdrawal, err error) {
	switch {
	case errors.Is(err, core.ErrNotOpen):
		writeErr(w, http.StatusConflict, err)
	case err != nil:
		fail(w, err)
	default:
		writeJSON(w, v)
	}
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var kinds []string
	if k := q.Get("kind"); k != "" {
		kinds = strings.Split(k, ",")
	}
	mediaID, _ := strconv.ParseInt(q.Get("media"), 10, 64)
	ev, err := s.Svc.History(r.Context(), currentUser(r).Can(store.PermManageDownloads), mediaID, queryInt(r, "limit"), queryInt(r, "offset"), kinds...)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, ev)
}

func (s *Server) calendar(w http.ResponseWriter, r *http.Request) {
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if _, err := time.Parse("2006-01-02", from); err != nil {
		from = time.Now().AddDate(0, 0, -7).Format("2006-01-02")
	}
	if _, err := time.Parse("2006-01-02", to); err != nil {
		to = time.Now().AddDate(0, 0, 35).Format("2006-01-02")
	}
	out, err := s.Svc.Calendar(r.Context(), from, to)
	if err != nil {
		fail(w, err)
		return
	}
	h := s.hidden(r)
	out = without(out, func(e core.CalendarEntry) bool { return h.media[e.MediaID] })
	writeJSON(w, map[string]any{"from": from, "to": to, "entries": out})
}

func (s *Server) system(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.Svc.System(r.Context(), s.Env.DataDir))
}

// update tells about the latest release, also to those who only have the app.
func (s *Server) update(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.Svc.Update())
}

func (s *Server) logs(w http.ResponseWriter, r *http.Request) {
	if s.Svc.Logs == nil {
		writeJSON(w, []core.LogLine{})
		return
	}
	lines := s.Svc.Logs.Lines(r.URL.Query().Get("level") == "problems")
	writeJSON(w, lines[:min(len(lines), 1000)]) // as many as a page can show
}

func (s *Server) testIndexers(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	writeJSON(w, s.Svc.TestIndexers(ctx))
}

// testNotify sends a test message with the saved settings: email, or the
// webhook at the given index.
func (s *Server) testNotify(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind  string `json:"kind"` // email | webhook
		Index int    `json:"index"`
		To    string `json:"to"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	n := s.Svc.Settings().Notify
	ev := store.Event{At: time.Now().UTC(), Kind: core.EventImported, Title: "Test from seer", Detail: "If you can read this, notifications work."}
	var err error
	switch body.Kind {
	case "email":
		to := n.Email.To
		if body.To != "" {
			to = []string{body.To}
		}
		if len(to) == 0 {
			if u := currentUser(r); u.Email != "" {
				to = []string{u.Email}
			}
		}
		if len(to) == 0 {
			writeErr(w, http.StatusBadRequest, errors.New("add a recipient address first"))
			return
		}
		err = core.SendMail(ctx, n.Email, core.Mail{To: to, Subject: "Test from seer", Text: ev.Detail, Link: core.SeerLink(n.SeerURL, "")})
	case "webhook":
		if body.Index < 0 || body.Index >= len(n.Webhooks) {
			writeErr(w, http.StatusBadRequest, errors.New("no such webhook"))
			return
		}
		err = core.SendWebhook(ctx, n.Webhooks[body.Index], ev, "", core.SeerLink(n.SeerURL, ""))
	default:
		writeErr(w, http.StatusBadRequest, errors.New("kind must be email or webhook"))
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, map[string]string{"status": "sent"})
}
