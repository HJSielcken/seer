package mcp

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/store"
)

// Signing in: OAuth 2.1 with PKCE, as the MCP specification and Claude want
// it. Claude registers itself, sends the person to the page below, where they
// sign in to seer, and gets a code that it trades for tokens. Claude never sees
// the password.
//
// Anyone can register an app or open the page, so neither leaves anything
// behind here: what they need to remember is sealed and given back to them.

const (
	scope       = "seer"
	pageTime    = 15 * time.Minute // how long the sign-in page works
	codeTime    = 2 * time.Minute
	accessTime  = time.Hour
	refreshTime = 90 * 24 * time.Hour // since it was last used
)

// app is a registered client. Its client id is this, sealed.
type app struct {
	Name      string   `json:"n"`
	Redirects []string `json:"r"`
}

// ask is a sign-in under way, sealed in the form.
type ask struct {
	App       string    `json:"n"`
	ClientID  string    `json:"c"` // hash
	Redirect  string    `json:"r"`
	Challenge string    `json:"p"`
	State     string    `json:"s"`
	Until     time.Time `json:"u"`
}

// code is a sign-in that Claude has yet to pick up.
type code struct {
	ask
	user  string
	until time.Time
}

type oauth struct {
	mu    sync.Mutex
	codes map[string]code
}

func random() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// seal encrypts v so that only this seer can read it. The kind keeps one thing
// from being passed off as another.
func seal(key []byte, kind string, v any) (string, error) {
	gcm, err := sealer(key)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	_, _ = rand.Read(nonce)
	return base64.RawURLEncoding.EncodeToString(gcm.Seal(nonce, nonce, b, []byte(kind))), nil
}

func unseal(key []byte, kind, text string, v any) bool {
	gcm, err := sealer(key)
	if err != nil {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(text)
	if err != nil || len(raw) < gcm.NonceSize() {
		return false
	}
	b, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], []byte(kind))
	return err == nil && json.Unmarshal(b, v) == nil
}

func sealer(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func loopback(u *url.URL) bool {
	return u.Scheme == "http" && slices.Contains([]string{"localhost", "127.0.0.1", "::1"}, u.Hostname())
}

// redirectAllowed tells whether a sign-in may end at an address: Claude's own,
// or an app on the person's computer, such as Claude Code. Anyone can register
// here, so with any other site a link could trick an administrator into letting
// a stranger in.
func redirectAllowed(redirect string) bool {
	u, err := url.Parse(redirect)
	if err != nil || u.Fragment != "" || u.User != nil || len(redirect) > 500 {
		return false
	}
	return loopback(u) || u.Scheme == "https" && (u.Host == "claude.ai" || u.Host == "claude.com")
}

// sameRedirect compares addresses. An app on a computer takes any free port,
// so there that may differ.
func sameRedirect(registered, asked string) bool {
	if registered == asked {
		return true
	}
	a, errA := url.Parse(registered)
	b, errB := url.Parse(asked)
	return errA == nil && errB == nil && loopback(a) && loopback(b) && a.Hostname() == b.Hostname() && a.Path == b.Path && a.RawQuery == b.RawQuery
}

func (s *Server) protectedResource(w http.ResponseWriter, r *http.Request) {
	origin := s.origin(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"resource": origin + "/mcp", "authorization_servers": []string{origin}, "bearer_methods_supported": []string{"header"},
		"scopes_supported": []string{scope}, "resource_name": "seer",
	})
}

func (s *Server) authorizationServer(w http.ResponseWriter, r *http.Request) {
	origin := s.origin(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                         origin,
		"authorization_endpoint":                         origin + "/mcp/oauth/authorize",
		"token_endpoint":                                 origin + "/mcp/oauth/token",
		"registration_endpoint":                          origin + "/mcp/oauth/register",
		"response_types_supported":                       []string{"code"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":               []string{"S256"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"scopes_supported":                               []string{scope},
		"authorization_response_iss_parameter_supported": true,
	})
}

func oauthError(w http.ResponseWriter, code, why string) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": code, "error_description": why})
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name      string   `json:"client_name"`
		Redirects []string `json:"redirect_uris"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		oauthError(w, "invalid_client_metadata", "this is no JSON")
		return
	}
	if n := len(in.Redirects); n == 0 || n > 5 || slices.ContainsFunc(in.Redirects, func(u string) bool { return !redirectAllowed(u) }) {
		s.Log.Warn("mcp: refused an app, as it isn't Claude's or on your own computer")
		oauthError(w, "invalid_redirect_uri", "seer only lets in Claude, and apps on your own computer")
		return
	}
	name := []rune(strings.TrimSpace(in.Name))
	if len(name) == 0 {
		name = []rune("An app")
	}
	a := app{Name: string(name[:min(len(name), 60)]), Redirects: in.Redirects}
	key, err := s.key(r)
	if err != nil {
		s.broken(w, err)
		return
	}
	id, err := seal(key, "app", a)
	if err != nil {
		s.broken(w, err)
		return
	}
	s.Log.Info("mcp: an app wants to connect", "app", a.Name)
	writeJSON(w, http.StatusCreated, map[string]any{
		"client_id": id, "client_id_issued_at": time.Now().Unix(), "client_name": a.Name, "redirect_uris": a.Redirects,
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"}, "token_endpoint_auth_method": "none",
	})
}

//go:embed page.html
var pageFile embed.FS

var page = template.Must(template.ParseFS(pageFile, "page.html"))

type pageData struct {
	App, Where, Form, Name, Error string
}

func (s *Server) showPage(w http.ResponseWriter, status int, d pageData) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	// Browsers also check where the form leads to in the end.
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'; "+
		"form-action 'self' https://claude.ai https://claude.com http://localhost:* http://127.0.0.1:*")
	w.WriteHeader(status)
	if err := page.Execute(w, d); err != nil {
		s.Log.Warn("mcp: sign-in page", "err", err)
	}
}

func whereTo(redirect string) string {
	u, err := url.Parse(redirect)
	if err != nil || loopback(u) {
		return "an app on this computer"
	}
	return u.Host
}

// authorize shows the sign-in page.
func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	key, err := s.key(r)
	if err != nil {
		s.broken(w, err)
		return
	}
	// An error in these two is only shown here: the address can't be trusted.
	var a app
	if !unseal(key, "app", q.Get("client_id"), &a) {
		s.showPage(w, http.StatusBadRequest, pageData{Error: "seer doesn't know this app. Remove seer from Claude and add it again."})
		return
	}
	redirect := q.Get("redirect_uri")
	if redirect == "" && len(a.Redirects) == 1 {
		redirect = a.Redirects[0]
	}
	if !redirectAllowed(redirect) || !slices.ContainsFunc(a.Redirects, func(u string) bool { return sameRedirect(u, redirect) }) {
		s.showPage(w, http.StatusBadRequest, pageData{Error: "This app wants to go back to an address it didn't give before."})
		return
	}
	in := ask{App: a.Name, ClientID: hash(q.Get("client_id")), Redirect: redirect, Challenge: q.Get("code_challenge"), State: q.Get("state"), Until: time.Now().Add(pageTime)}
	back := func(problem string) { http.Redirect(w, r, s.backTo(r, in, "error", problem), http.StatusFound) }
	switch {
	case q.Get("response_type") != "code":
		back("unsupported_response_type")
		return
	case len(in.Challenge) != 43 || q.Get("code_challenge_method") != "S256":
		back("invalid_request")
		return
	case !s.ownResource(r, q.Get("resource")):
		back("invalid_target")
		return
	}
	d := pageData{App: a.Name, Where: whereTo(redirect)}
	if !s.SignInPossible() {
		d.Error = "Nobody can sign in to this seer yet. Set up Jellyfin in Settings, or SEER_AUTH_PASSWORD."
		s.showPage(w, http.StatusForbidden, d)
		return
	}
	if d.Form, err = seal(key, "ask", in); err != nil {
		s.broken(w, err)
		return
	}
	s.showPage(w, http.StatusOK, d)
}

// ownResource checks what the token will be used for, if Claude says so.
func (s *Server) ownResource(r *http.Request, resource string) bool {
	return resource == "" || strings.TrimRight(resource, "/") == s.origin(r)+"/mcp"
}

// backTo is the address that takes the person back to the app.
func (s *Server) backTo(r *http.Request, in ask, k, v string) string {
	u, _ := url.Parse(in.Redirect)
	q := u.Query()
	q.Set(k, v)
	q.Set("iss", s.origin(r))
	if in.State != "" {
		q.Set("state", in.State)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// approve handles the form of the sign-in page.
func (s *Server) approve(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	key, err := s.key(r)
	if err != nil {
		s.broken(w, err)
		return
	}
	var in ask
	if !unseal(key, "ask", r.PostFormValue("ask"), &in) || time.Now().After(in.Until) {
		s.showPage(w, http.StatusBadRequest, pageData{Error: "This took too long. Start again from Claude."})
		return
	}
	d := pageData{App: in.App, Where: whereTo(in.Redirect), Form: r.PostFormValue("ask"), Name: strings.TrimSpace(r.PostFormValue("username"))}
	password := r.PostFormValue("password")
	if d.Name == "" || password == "" {
		d.Error = "Enter a user name and password."
		s.showPage(w, http.StatusBadRequest, d)
		return
	}
	user, status, err := s.SignIn(r, d.Name, password)
	if err == nil && !user.Admin {
		status, err = http.StatusForbidden, errors.New("only administrators can connect Claude")
	}
	if err != nil {
		d.Error = sentence(err.Error())
		s.showPage(w, status, d)
		return
	}
	c := random()
	s.oauth.mu.Lock()
	for k, old := range s.oauth.codes {
		if time.Now().After(old.until) {
			delete(s.oauth.codes, k)
		}
	}
	s.oauth.codes[hash(c)] = code{ask: in, user: user.ID, until: time.Now().Add(codeTime)}
	s.oauth.mu.Unlock()
	http.Redirect(w, r, s.backTo(r, in, "code", c), http.StatusSeeOther)
}

// token trades a code, or a refresh token, for new tokens.
func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		oauthError(w, "invalid_request", "this is no form")
		return
	}
	f := r.PostForm
	if f.Get("client_id") == "" {
		oauthError(w, "invalid_request", "need client_id")
		return
	}
	if !s.ownResource(r, f.Get("resource")) {
		oauthError(w, "invalid_target", "this server is only for "+s.origin(r)+"/mcp")
		return
	}
	client := hash(f.Get("client_id"))
	access := store.MCPToken{Kind: store.MCPAccess, Token: random(), Expires: time.Now().Add(accessTime)}
	refresh := store.MCPToken{Kind: store.MCPRefresh, Token: random(), Expires: time.Now().Add(refreshTime)}
	switch f.Get("grant_type") {
	case "authorization_code":
		k := hash(f.Get("code"))
		s.oauth.mu.Lock()
		c, ok := s.oauth.codes[k]
		delete(s.oauth.codes, k) // it works once, also when the rest is wrong
		s.oauth.mu.Unlock()
		proof := sha256.Sum256([]byte(f.Get("code_verifier")))
		if !ok || time.Now().After(c.until) || c.ClientID != client || f.Get("redirect_uri") != "" && f.Get("redirect_uri") != c.Redirect ||
			subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(proof[:])), []byte(c.Challenge)) != 1 {
			oauthError(w, "invalid_grant", "this code doesn't work, or no longer")
			return
		}
		err := s.Svc.Store.AddMCPConnection(r.Context(), store.MCPConnection{UserID: c.user, Client: c.App, ClientHash: client}, access, refresh)
		if err != nil {
			s.broken(w, err)
			return
		}
		s.Log.Info("mcp: connected", "app", c.App, "user", c.user)
	case "refresh_token":
		err := s.Svc.Store.RefreshMCP(r.Context(), f.Get("refresh_token"), client, access, refresh)
		if errors.Is(err, store.ErrNotFound) {
			oauthError(w, "invalid_grant", "sign in again")
			return
		}
		if err != nil {
			s.broken(w, err)
			return
		}
	default:
		oauthError(w, "unsupported_grant_type", "only authorization_code and refresh_token")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"access_token": access.Token, "token_type": "Bearer", "expires_in": int(accessTime.Seconds()),
		"refresh_token": refresh.Token, "scope": scope})
}
