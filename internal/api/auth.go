package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/core"
	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/store"
)

const sessionCookie = "seer_session"
const sessionTTL = 30 * 24 * time.Hour

type ctxKey struct{}

// currentUser returns the signed-in user (an admin "local" user when no
// login is required).
func currentUser(r *http.Request) store.User {
	if u, ok := r.Context().Value(ctxKey{}).(store.User); ok {
		return u
	}
	return store.User{ID: "local", Name: "local", Admin: true}
}

// loginRequired is true once there is any way to sign in: a fallback
// password or a configured Jellyfin server.
func (s *Server) loginRequired() bool {
	return s.Env.AuthPassword != "" || s.Svc.Settings().Jellyfin.URL != ""
}

// permFor names the permission a route needs; "" means any signed-in user.
func permFor(method, path string) string {
	get := method == http.MethodGet
	switch {
	case strings.HasPrefix(path, "/api/auth/"), path == "/api/me", path == "/api/update",
		get && (strings.HasPrefix(path, "/api/discover/") || strings.HasPrefix(path, "/api/tmdb/")),
		get && (path == "/api/library" || path == "/api/calendar" || path == "/api/history" || path == "/api/requests"),
		get && strings.HasPrefix(path, "/api/media/") && !strings.HasSuffix(path, "/releases") && !strings.HasSuffix(path, "/files"):
		return ""
	case strings.HasPrefix(path, "/api/problems") && !strings.HasSuffix(path, "/answer"), strings.HasPrefix(path, "/api/push"),
		path == "/api/hidden", strings.HasPrefix(path, "/api/hidden/"),
		path == "/api/favorites", strings.HasPrefix(path, "/api/favorites/"):
		return "" // the handlers only show and change people's own
	case get && strings.HasPrefix(path, "/api/collections/"):
		return ""
	case strings.HasPrefix(path, "/api/problems/"), strings.HasPrefix(path, "/api/collections/"), strings.HasPrefix(path, "/api/cleanup"):
		return store.PermManageLibrary
	case path == "/api/requests" && method == http.MethodPost:
		return store.PermRequest
	case strings.HasPrefix(path, "/api/requests/") && strings.HasSuffix(path, "/withdraw"):
		return "" // the handler lets people take back their own
	case strings.HasPrefix(path, "/api/requests/"):
		return store.PermManageRequests
	case strings.HasPrefix(path, "/api/users"):
		return store.PermManageUsers
	case strings.HasPrefix(path, "/api/downloads"), path == "/api/transfer", path == "/api/blocked":
		return store.PermManageDownloads
	case path == "/api/library", path == "/api/library/target", strings.HasPrefix(path, "/api/media/"), strings.HasPrefix(path, "/api/files/"):
		return store.PermManageLibrary
	case path == "/api/play/style", strings.HasPrefix(path, "/api/play/info/"):
		return "" // the handlers look at both permissions to play
	case path == "/api/play", strings.HasPrefix(path, "/api/play/"), strings.HasPrefix(path, "/api/tv/"):
		return store.PermWatch
	case strings.HasPrefix(path, "/api/streams"):
		return store.PermStream
	case strings.HasPrefix(path, "/api/screens"):
		return store.PermWatch
	case path == "/api/move", strings.HasPrefix(path, "/api/move/"):
		return "" // the handler looks at where it goes
	case get && path == "/api/cast":
		return "" // the handler looks at both permissions to play
	case strings.HasPrefix(path, "/api/cast/screen:"):
		return store.PermWatch // people's own phones and browsers
	case path == "/api/cast", strings.HasPrefix(path, "/api/cast/"):
		return store.PermCast
	case strings.HasPrefix(path, "/api/playing"):
		return store.PermManageSettings
	case strings.HasPrefix(path, "/api/mcp/"):
		return store.PermAdmin // only administrators can connect Claude
	case strings.HasPrefix(path, "/api/backup"):
		return store.PermAdmin // it holds every secret, and a restore replaces the users
	}
	// Settings, system, indexer and notification tests, Jellyfin sync.
	return store.PermManageSettings
}

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if !strings.HasPrefix(path, "/api/") || path == "/api/health" || publicAuth(r.Method, path) {
			next.ServeHTTP(w, r) // the UI itself and the sign-in are public
			return
		}
		u, ok, err := s.sessionUser(r)
		if err != nil {
			writeErr(w, http.StatusTooManyRequests, err)
			return
		}
		if path == "/api/auth/me" {
			// Public too: it reports whether a login is needed.
			if ok {
				r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, u))
			}
			next.ServeHTTP(w, r)
			return
		}
		if !ok {
			if s.loginRequired() {
				writeErr(w, http.StatusUnauthorized, errors.New("sign in first"))
				return
			}
			u = store.User{ID: "local", Name: "local", Admin: true}
		}
		if sw, ok := w.(*statusWriter); ok {
			sw.user = u.Name
		}
		if p := permFor(r.Method, path); p != "" && !u.Can(p) {
			writeErr(w, http.StatusForbidden, errors.New("you don't have permission for that"))
			return
		}
		next.ServeHTTP(w, r.WithContext(core.By(context.WithValue(r.Context(), ctxKey{}, u), u.ID)))
	})
}

var errTooManyAttempts = errors.New("too many attempts. Try again in a few minutes")

// sessionUser resolves the session cookie, or HTTP basic auth with the
// fallback password (handy for scripts). Wrong basic auth passwords count as
// failed sign-ins; the error says the client has had too many of them.
func (s *Server) sessionUser(r *http.Request) (store.User, bool, error) {
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		if u, err := s.Svc.Store.SessionUser(r.Context(), c.Value); err == nil {
			return u, true, nil
		}
	}
	// Only the local account can use basic auth. Other names are ignored
	// rather than counted: they can't get in, and a reverse proxy with its own
	// basic auth may pass its credentials along with every request.
	user, pass, ok := r.BasicAuth()
	if !ok || !s.isLocalUser(user) {
		return store.User{}, false, nil
	}
	ip := s.clientIP(r)
	if s.limiter.blocked(ip) {
		return store.User{}, false, errTooManyAttempts
	}
	if !s.checkLocal(user, pass) {
		s.loginFailed(user, ip, "basic auth")
		return store.User{}, false, nil
	}
	return s.localAdmin(r.Context(), user), true, nil
}

// isLocalUser tells whether name is the local admin account, if there is one.
func (s *Server) isLocalUser(name string) bool {
	return s.Env.AuthPassword != "" && name == s.Env.AuthUser
}

func (s *Server) loginFailed(user, ip, via string) {
	s.limiter.failed(ip)
	s.Log.Warn("login failed", "user", user, "ip", ip, "via", via)
}

func (s *Server) checkLocal(user, pass string) bool {
	return s.Env.AuthPassword != "" &&
		subtle.ConstantTimeCompare([]byte(user), []byte(s.Env.AuthUser)) == 1 &&
		subtle.ConstantTimeCompare([]byte(pass), []byte(s.Env.AuthPassword)) == 1
}

func (s *Server) localAdmin(ctx context.Context, name string) store.User {
	u, err := s.Svc.Store.UpsertUser(ctx, store.User{ID: "local", Name: name, JellyfinAdmin: true}, false)
	if err != nil {
		return store.User{ID: "local", Name: name, Admin: true, JellyfinAdmin: true}
	}
	return u
}

// loginLimiter slows down password guessing: 10 failures per 15 minutes
// per client address.
type loginLimiter struct {
	mu   sync.Mutex
	fail map[string][]time.Time
}

func (l *loginLimiter) blocked(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cut := time.Now().Add(-15 * time.Minute)
	recent := slices.DeleteFunc(l.fail[ip], func(t time.Time) bool { return t.Before(cut) })
	if len(recent) == 0 {
		delete(l.fail, ip)
		return false
	}
	l.fail[ip] = recent
	return len(recent) >= 10
}

func (l *loginLimiter) failed(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fail == nil {
		l.fail = map[string][]time.Time{}
	}
	l.fail[ip] = append(l.fail[ip], time.Now())
}

// clientIP is the address sign-in attempts are counted against. The
// X-Forwarded-For header only counts when the request comes from a trusted
// proxy, and is read from the right: each proxy adds the address it saw, so
// the last one that isn't a trusted proxy is the client. Anything before it
// was sent by the client itself and can be made up.
func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	addr = addr.Unmap()
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0 && s.trustedProxy(addr); i-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		addr = hop.Unmap()
	}
	return addr.String()
}

func (s *Server) trustedProxy(a netip.Addr) bool {
	return slices.ContainsFunc(s.Env.TrustedProxies, func(p netip.Prefix) bool { return p.Contains(a) })
}

// signIn checks a username and password: those of the local account, or else
// of Jellyfin. With an error comes the status to answer with.
func (s *Server) signIn(r *http.Request, name, password, via string) (store.User, int, error) {
	ip := s.clientIP(r)
	if s.limiter.blocked(ip) {
		return store.User{}, http.StatusTooManyRequests, errTooManyAttempts
	}
	if s.checkLocal(name, password) {
		return s.localAdmin(r.Context(), name), 0, nil
	}
	ju, err := s.Svc.Jellyfin().Authenticate(r.Context(), name, password)
	if s.Svc.Settings().Jellyfin.URL == "" {
		err = jellyfin.ErrBadLogin // only the local account exists
	}
	if err != nil {
		if errors.Is(err, jellyfin.ErrBadLogin) {
			s.loginFailed(name, ip, via)
			return store.User{}, http.StatusUnauthorized, err
		}
		if s.isLocalUser(name) {
			// Jellyfin can't tell, but the local password was wrong.
			s.loginFailed(name, ip, via)
		}
		return store.User{}, http.StatusBadGateway, errors.New("can't reach Jellyfin: " + err.Error())
	}
	return s.jellyfinUser(r.Context(), ju)
}

// jellyfinUser lets somebody in who Jellyfin knows, if they may use seer. With
// an error comes the status to answer with.
func (s *Server) jellyfinUser(ctx context.Context, ju jellyfin.User) (store.User, int, error) {
	st := s.Svc.Settings().Users
	if len(st.Allowed) > 0 && !ju.Admin && !slices.ContainsFunc(st.Allowed, func(n string) bool { return strings.EqualFold(strings.TrimSpace(n), ju.Name) }) {
		return store.User{}, http.StatusForbidden, errors.New("this Jellyfin account has no access to seer")
	}
	perms := st.DefaultPermissions
	if st.AutoApprove && !slices.Contains(perms, store.PermAutoApprove) {
		perms = append(slices.Clone(perms), store.PermAutoApprove)
	}
	user, err := s.Svc.Store.UpsertUser(ctx, store.User{ID: ju.ID, Name: ju.Name, JellyfinAdmin: ju.Admin, Permissions: perms}, true)
	if err != nil {
		return user, http.StatusBadGateway, err
	}
	return user, 0, nil
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Username == "" {
		writeErr(w, http.StatusBadRequest, errors.New("enter a username and password"))
		return
	}
	user, code, err := s.signIn(r, body.Username, body.Password, "sign-in page")
	if err != nil {
		writeErr(w, code, err)
		return
	}
	if s.startSession(w, r, user) {
		writeJSON(w, map[string]any{"user": user, "loginRequired": true})
	}
}

// startSession gives the browser or app its session cookie. It answers with
// the error and returns false when that fails.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, user store.User) bool {
	token := randomToken()
	if err := s.Svc.Store.CreateSession(r.Context(), token, user.ID, time.Now().Add(sessionTTL)); err != nil {
		fail(w, err)
		return false
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", MaxAge: int(sessionTTL.Seconds())})
	s.Log.Info("signed in", "user", user.Name, "admin", user.Admin)
	return true
}

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		_ = s.Svc.Store.DeleteSession(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1})
	w.WriteHeader(http.StatusNoContent)
}

// me tells the UI who is signed in, or that a sign-in is needed.
func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	answer := map[string]any{"user": nil, "loginRequired": s.loginRequired(), "jellyfin": s.Svc.Settings().Jellyfin.URL != ""}
	if s.Env.SentryDSN != "" {
		// Also before signing in, so errors on that page are reported. It only lets apps send reports.
		answer["sentryDsn"] = s.Env.SentryDSN
	}
	u, ok := r.Context().Value(ctxKey{}).(store.User)
	if !ok {
		if s.loginRequired() {
			// Not an error: the UI shows the sign-in page.
			writeJSON(w, answer)
			return
		}
		u = store.User{ID: "local", Name: "local", Admin: true}
	}
	answer["user"] = u
	answer["streams"] = s.Svc.Settings().Play.Stream.Enabled // who may is in their permissions
	writeJSON(w, answer)
}

func (s *Server) patchMe(w http.ResponseWriter, r *http.Request) {
	s.savePrefs(w, r, currentUser(r).ID)
}

// savePrefs updates email and notification choices of a user.
func (s *Server) savePrefs(w http.ResponseWriter, r *http.Request, id string) {
	var p store.UserPrefs
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	p.Email = strings.TrimSpace(p.Email)
	if p.Email != "" && !strings.Contains(p.Email, "@") {
		writeErr(w, http.StatusBadRequest, errors.New("that is not an email address"))
		return
	}
	if err := s.Svc.Store.SetUserPrefs(r.Context(), id, p); err != nil {
		fail(w, err)
		return
	}
	u, err := s.Svc.Store.User(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, u)
}

func (s *Server) users(w http.ResponseWriter, r *http.Request) {
	us, err := s.Svc.Store.Users(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, us)
}

func (s *Server) getUser(w http.ResponseWriter, r *http.Request) {
	u, err := s.Svc.Store.User(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, u)
}

func (s *Server) importUsers(w http.ResponseWriter, r *http.Request) {
	n, err := s.Svc.ImportJellyfinUsers(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]int{"users": n})
}

// patchUser changes another user's permissions and/or preferences.
func (s *Server) patchUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Permissions *[]string `json:"permissions"`
		store.UserPrefs
		HasPrefs bool `json:"hasPrefs"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	me := currentUser(r)
	target, err := s.Svc.Store.User(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	// Non-admins with "manage users" may only manage non-admins, never
	// themselves, and only hand out what they have themselves (never admin).
	if !me.Admin {
		if target.Admin {
			writeErr(w, http.StatusForbidden, errors.New("only admins can change an admin"))
			return
		}
		if body.Permissions != nil && target.ID == me.ID {
			writeErr(w, http.StatusForbidden, errors.New("you can't change your own permissions"))
			return
		}
	}
	if body.Permissions != nil {
		for _, p := range *body.Permissions {
			if !slices.Contains(store.AllPermissions, p) {
				writeErr(w, http.StatusBadRequest, errors.New("unknown permission "+p))
				return
			}
		}
		if !me.Admin {
			grantable := func(p string) bool { return p != store.PermAdmin && me.Can(p) }
			final := []string{}
			for _, p := range *body.Permissions {
				switch {
				case grantable(p):
					final = append(final, p)
				case !slices.Contains(target.Permissions, p):
					writeErr(w, http.StatusForbidden, errors.New("you can only give permissions you have yourself"))
					return
				}
			}
			// Keep what the target has that this user can't hand out.
			for _, p := range target.Permissions {
				if !grantable(p) && !slices.Contains(final, p) {
					final = append(final, p)
				}
			}
			*body.Permissions = final
		}
		if err := s.Svc.Store.SetPermissions(r.Context(), id, *body.Permissions); err != nil {
			fail(w, err)
			return
		}
	}
	if body.HasPrefs {
		if err := s.Svc.Store.SetUserPrefs(r.Context(), id, body.UserPrefs); err != nil {
			fail(w, err)
			return
		}
	}
	u, err := s.Svc.Store.User(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, u)
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	me := currentUser(r)
	if id == me.ID {
		writeErr(w, http.StatusBadRequest, errors.New("you can't remove yourself"))
		return
	}
	if t, err := s.Svc.Store.User(r.Context(), id); err == nil && t.Admin && !me.Admin {
		writeErr(w, http.StatusForbidden, errors.New("only admins can remove an admin"))
		return
	}
	if err := s.Svc.Store.DeleteUser(r.Context(), id); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
