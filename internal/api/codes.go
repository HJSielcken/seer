package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/store"
)

// Signing in without typing a password:
//
//   - a phone scans the QR code in My settings (a pair code), and is signed in
//     as the person who made it;
//   - a browser shows a QR code on its sign-in page (an offer), and a phone
//     that is signed in scans and approves it;
//   - a code of Jellyfin's Quick Connect, entered in a Jellyfin app.
//
// The codes live in memory for a few minutes, and each works once.

const codeTTL = 5 * time.Minute

// maxCodes bounds what people who aren't signed in can make seer remember.
const maxCodes = 500

type codeKind int

const (
	pairCode codeKind = iota
	offerCode
	quickCode
)

type signInCode struct {
	kind    codeKind
	secret  string // offer: only its browser knows it; quick: Jellyfin's, which never leaves seer
	userID  string // who made the pair code, or approved the offer
	ip      string // of the offer's browser, to show before approving
	agent   string
	expires time.Time
}

type signInCodes struct {
	mu  sync.Mutex
	all map[string]*signInCode
}

var (
	errCodeGone     = errors.New("this code has expired or was used already")
	errTooManyCodes = errors.New("too many people are signing in. Try again in a few minutes")
)

func (c *signInCodes) add(code signInCode) (id string, expires time.Time, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for k, v := range c.all {
		if now.After(v.expires) {
			delete(c.all, k)
		}
	}
	if len(c.all) >= maxCodes {
		return "", now, errTooManyCodes
	}
	if c.all == nil {
		c.all = map[string]*signInCode{}
	}
	id, code.expires = randomToken(), now.Add(codeTTL)
	c.all[id] = &code
	return id, code.expires, nil
}

// get returns a copy of a code that still works.
func (c *signInCodes) get(kind codeKind, id string) (signInCode, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v := c.all[id]
	if v == nil || v.kind != kind || time.Now().After(v.expires) {
		return signInCode{}, false
	}
	return *v, true
}

// take is get, and nobody can use the code after it.
func (c *signInCodes) take(kind codeKind, id string) (signInCode, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v := c.all[id]
	if v == nil || v.kind != kind {
		return signInCode{}, false
	}
	delete(c.all, id)
	return *v, !time.Now().After(v.expires)
}

// approve signs an offer's browser in as userID. An offer is approved once.
func (c *signInCodes) approve(id, userID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	v := c.all[id]
	if v == nil || v.kind != offerCode || v.userID != "" || time.Now().After(v.expires) {
		return false
	}
	v.userID = userID
	return true
}

func (s *Server) codeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/auth/pair", s.startPairing)
	mux.HandleFunc("POST /api/auth/pair/redeem", s.redeemPairing)
	mux.HandleFunc("POST /api/auth/offer", s.offerSignIn)
	mux.HandleFunc("GET /api/auth/offer/{id}", s.describeOffer)
	mux.HandleFunc("POST /api/auth/offer/{id}/approve", s.approveOffer)
	mux.HandleFunc("POST /api/auth/offer/collect", s.collectOffer)
	mux.HandleFunc("GET /api/auth/quickconnect", s.quickConnect)
	mux.HandleFunc("POST /api/auth/quickconnect", s.startQuickConnect)
	mux.HandleFunc("POST /api/auth/quickconnect/collect", s.collectQuickConnect)
}

// publicAuth tells which calls work without being signed in, as they are how
// people sign in.
func publicAuth(method, path string) bool {
	switch path {
	case "/api/auth/login", "/api/auth/pair/redeem", "/api/auth/quickconnect", "/api/auth/offer/collect", "/api/auth/quickconnect/collect":
		return true
	case "/api/auth/offer":
		return method == http.MethodPost
	}
	return false
}

// startPairing makes the code of a QR that signs a phone in as this person.
func (s *Server) startPairing(w http.ResponseWriter, r *http.Request) {
	if !s.loginRequired() {
		writeErr(w, http.StatusConflict, errors.New("seer asks nobody to sign in, so the app doesn't need this"))
		return
	}
	code, expires, err := s.codes.add(signInCode{kind: pairCode, userID: currentUser(r).ID})
	if err != nil {
		writeErr(w, http.StatusTooManyRequests, err)
		return
	}
	writeJSON(w, map[string]any{"code": code, "expires": expires})
}

func (s *Server) redeemPairing(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Code == "" {
		writeErr(w, http.StatusBadRequest, errors.New("need a code"))
		return
	}
	ip := s.clientIP(r)
	if s.limiter.blocked(ip) {
		writeErr(w, http.StatusTooManyRequests, errTooManyAttempts)
		return
	}
	c, ok := s.codes.take(pairCode, in.Code)
	if !ok {
		s.loginFailed("", ip, "QR code")
		writeErr(w, http.StatusUnauthorized, errCodeGone)
		return
	}
	s.signInAs(w, r, c.userID)
}

// signInAs starts a session for a user who approved it, if they still may.
func (s *Server) signInAs(w http.ResponseWriter, r *http.Request, userID string) {
	u, err := s.Svc.Store.User(r.Context(), userID)
	if errors.Is(err, store.ErrNotFound) || err == nil && (u.Disabled || u.Gone) {
		writeErr(w, http.StatusUnauthorized, errCodeGone)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	if s.startSession(w, r, u) {
		writeJSON(w, map[string]any{"state": "approved", "user": u})
	}
}

// offerSignIn makes the QR of a sign-in page. The id is in the QR; the secret
// stays with the browser, so nobody who sees the QR can take its place.
func (s *Server) offerSignIn(w http.ResponseWriter, r *http.Request) {
	secret, agent := randomToken(), r.UserAgent()
	if len(agent) > 300 {
		agent = agent[:300]
	}
	id, expires, err := s.codes.add(signInCode{kind: offerCode, secret: secret, ip: s.clientIP(r), agent: agent})
	if err != nil {
		writeErr(w, http.StatusTooManyRequests, err)
		return
	}
	writeJSON(w, map[string]any{"id": id, "secret": secret, "expires": expires})
}

// describeOffer tells the phone which browser asks, before it is approved.
func (s *Server) describeOffer(w http.ResponseWriter, r *http.Request) {
	c, ok := s.codes.get(offerCode, r.PathValue("id"))
	if !ok || c.userID != "" {
		writeErr(w, http.StatusNotFound, errCodeGone)
		return
	}
	writeJSON(w, map[string]any{"ip": c.ip, "userAgent": c.agent, "expires": c.expires})
}

func (s *Server) approveOffer(w http.ResponseWriter, r *http.Request) {
	if !s.codes.approve(r.PathValue("id"), currentUser(r).ID) {
		writeErr(w, http.StatusNotFound, errCodeGone)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// collectOffer is the browser asking whether it may come in: its state is
// waiting, gone, or approved and then it is signed in.
func (s *Server) collectOffer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID     string `json:"id"`
		Secret string `json:"secret"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	c, ok := s.codes.get(offerCode, in.ID)
	if !ok || subtle.ConstantTimeCompare([]byte(c.secret), []byte(in.Secret)) != 1 {
		writeJSON(w, map[string]string{"state": "gone"})
		return
	}
	if c.userID == "" {
		writeJSON(w, map[string]string{"state": "waiting"})
		return
	}
	if c, ok = s.codes.take(offerCode, in.ID); !ok {
		writeJSON(w, map[string]string{"state": "gone"})
		return
	}
	s.signInAs(w, r, c.userID)
}

// quickConnect tells the sign-in page whether to offer a code of Jellyfin.
func (s *Server) quickConnect(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	writeJSON(w, map[string]bool{"enabled": s.Svc.Jellyfin().QuickConnectEnabled(ctx)})
}

func (s *Server) startQuickConnect(w http.ResponseWriter, r *http.Request) {
	if s.limiter.blocked(s.clientIP(r)) {
		writeErr(w, http.StatusTooManyRequests, errTooManyAttempts)
		return
	}
	code, secret, err := s.Svc.Jellyfin().StartQuickConnect(r.Context())
	if errors.Is(err, jellyfin.ErrNoQuickConnect) {
		writeErr(w, http.StatusConflict, err)
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, errors.New("can't reach Jellyfin: "+err.Error()))
		return
	}
	id, expires, err := s.codes.add(signInCode{kind: quickCode, secret: secret})
	if err != nil {
		writeErr(w, http.StatusTooManyRequests, err)
		return
	}
	writeJSON(w, map[string]any{"id": id, "code": code, "expires": expires})
}

// collectQuickConnect asks Jellyfin whether somebody entered the code. Its
// states are those of collectOffer.
func (s *Server) collectQuickConnect(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	c, ok := s.codes.get(quickCode, in.ID)
	if !ok {
		writeJSON(w, map[string]string{"state": "gone"})
		return
	}
	ju, ok, err := s.Svc.Jellyfin().QuickConnectUser(r.Context(), c.secret)
	switch {
	case errors.Is(err, jellyfin.ErrCodeGone), errors.Is(err, jellyfin.ErrBadLogin):
		s.codes.take(quickCode, in.ID)
		writeJSON(w, map[string]string{"state": "gone"})
		return
	case err != nil:
		writeErr(w, http.StatusBadGateway, errors.New("can't reach Jellyfin: "+err.Error()))
		return
	case !ok:
		writeJSON(w, map[string]string{"state": "waiting"})
		return
	}
	if _, ok := s.codes.take(quickCode, in.ID); !ok {
		writeJSON(w, map[string]string{"state": "gone"})
		return
	}
	user, code, err := s.jellyfinUser(r.Context(), ju)
	if err != nil {
		writeErr(w, code, err)
		return
	}
	if s.startSession(w, r, user) {
		writeJSON(w, map[string]any{"state": "approved", "user": user})
	}
}
