package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/core"
	"github.com/HJSielcken/seer/internal/indexer"
	"github.com/HJSielcken/seer/internal/qbit"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

const callback = "https://claude.ai/api/mcp/auth_callback"

type mcpIndexer struct{}

func (mcpIndexer) Name() string         { return "fake" }
func (mcpIndexer) Supports(string) bool { return true }
func (mcpIndexer) Search(_ context.Context, q indexer.Query) ([]release.Release, error) {
	if q.Text == "broken" {
		return nil, errors.New("get https://site/?passkey=0123456789: 503")
	}
	return []release.Release{
		{Title: "Alien.1979.1080p.BluRay.x264-GRP", Indexer: "fake", InfoHash: "aa", Magnet: "magnet:?xt=urn:btih:aa&tr=https://t/passkeyvalue", Size: 9e9, Seeders: 50},
		{Title: "Alien.1979.HDCAM.x264-BAD", Indexer: "fake", InfoHash: "bb", Magnet: "magnet:?xt=urn:btih:bb", Size: 1e9, Seeders: 90},
	}, nil
}

type mcpTorrent struct{ added, deleted []string }

func (f *mcpTorrent) Add(_ context.Context, link string, _ qbit.AddOptions) error {
	f.added = append(f.added, link)
	return nil
}
func (f *mcpTorrent) Torrents(context.Context, string, ...string) ([]qbit.Torrent, error) {
	if len(f.added) == 0 {
		return nil, nil
	}
	return []qbit.Torrent{{Hash: "aa", Name: "Alien", State: "downloading", Progress: 0.5, DLSpeed: 1e6, ETA: 60, NumSeeds: 7}}, nil
}
func (f *mcpTorrent) Delete(_ context.Context, _ bool, hashes ...string) error {
	f.deleted = append(f.deleted, hashes...)
	return nil
}
func (f *mcpTorrent) Files(context.Context, string) ([]qbit.File, error)         { return nil, nil }
func (f *mcpTorrent) SetFilePriority(context.Context, string, int, ...int) error { return nil }

func fakeTMDB(t *testing.T) string {
	alien := `{"id":348,"title":"Alien","release_date":"1979-05-25","original_title":"Alien","original_language":"en","runtime":117,"poster_path":"/a.jpg","vote_average":8.1,"imdb_id":"tt0078748"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch p := r.URL.Path; {
		case p == "/movie/348":
			io.WriteString(w, alien)
		case p == "/movie/999":
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"status_message":"nothing for `+r.URL.Query().Get("api_key")+`"}`)
		case strings.HasPrefix(p, "/search/"), strings.HasPrefix(p, "/trending/"), strings.HasSuffix(p, "/recommendations"), p == "/movie/popular":
			io.WriteString(w, `{"results":[`+strings.Replace(alien, `"id"`, `"media_type":"movie","id"`, 1)+`,{"id":679,"media_type":"movie","title":"Aliens","release_date":"1986-07-18"}],"total_pages":1}`)
		default:
			io.WriteString(w, `{}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

type mcpTest struct {
	*testing.T
	url     string
	svc     *core.Service
	torrent *mcpTorrent
	library string
}

func newMCP(t *testing.T) *mcpTest {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	logs := core.NewLogBuffer(slog.NewTextHandler(io.Discard, nil), 50)
	log := slog.New(logs)
	svc, torrent := core.New(st, log), &mcpTorrent{}
	svc.Logs = logs
	svc.NewIndexers = func(config.Settings) []indexer.Indexer { return []indexer.Indexer{mcpIndexer{}} }
	svc.NewTorrent = func(config.Settings) core.TorrentClient { return torrent }
	svc.DiskSpace = func(string) (uint64, uint64, error) { return 1 << 45, 1 << 46, nil }
	ctx := context.Background()
	if err := svc.Load(ctx); err != nil {
		t.Fatal(err)
	}
	m := &mcpTest{T: t, svc: svc, torrent: torrent, library: t.TempDir()}
	cfg := svc.Settings()
	cfg.Jellyfin = config.Jellyfin{URL: fakeJellyfin(t).URL, APIKey: "jellyfin-api-key"}
	cfg.TMDB.APIKey = "tmdb-api-key"
	cfg.Paths.MoviesLibrary, cfg.Paths.TVLibrary = m.library, ""
	cfg.MCP.Enabled = true
	if err := svc.SaveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	svc.TMDB().BaseURL = fakeTMDB(t)
	srv := httptest.NewServer((&Server{Svc: svc, Env: config.Env{AuthUser: "admin", AuthPassword: "fallback"}, Log: log,
		Web: fstest.MapFS{"index.html": {Data: []byte("ui")}}, Base: ctx}).Handler())
	t.Cleanup(srv.Close)
	m.url = srv.URL
	return m
}

// plain doesn't follow redirects.
var plain = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (m *mcpTest) send(req *http.Request) (*http.Response, string) {
	m.Helper()
	resp, err := plain.Do(req)
	if err != nil {
		m.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func (m *mcpTest) get(path string) (*http.Response, string) {
	req, _ := http.NewRequest("GET", m.url+path, nil)
	return m.send(req)
}

func (m *mcpTest) form(path string, f url.Values) (*http.Response, string) {
	req, _ := http.NewRequest("POST", m.url+path, strings.NewReader(f.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return m.send(req)
}

func (m *mcpTest) register(redirect string) (int, string) {
	b, _ := json.Marshal(map[string]any{"client_name": "Claude", "redirect_uris": []string{redirect}})
	req, _ := http.NewRequest("POST", m.url+"/mcp/oauth/register", bytes.NewReader(b))
	resp, body := m.send(req)
	var out struct {
		ID string `json:"client_id"`
	}
	_ = json.Unmarshal([]byte(body), &out)
	return resp.StatusCode, out.ID
}

const verifier = "a-verifier-that-is-long-enough-for-pkce-0123456789"

func (m *mcpTest) authorizeURL(client string, change func(url.Values)) string {
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{"response_type": {"code"}, "client_id": {client}, "redirect_uri": {callback}, "state": {"st&te"}, "scope": {"seer"}, "resource": {m.url + "/mcp"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}}
	if change != nil {
		change(q)
	}
	return "/mcp/oauth/authorize?" + q.Encode()
}

var askField = regexp.MustCompile(`name="ask" value="([^"]+)"`)

func (m *mcpTest) signIn(client, name, password string) (*http.Response, string) {
	m.Helper()
	resp, body := m.get(m.authorizeURL(client, nil))
	f := askField.FindStringSubmatch(body)
	if resp.StatusCode != 200 || f == nil {
		m.Fatalf("page: %d %s", resp.StatusCode, body)
	}
	return m.form("/mcp/oauth/authorize", url.Values{"ask": {html.UnescapeString(f[1])}, "username": {name}, "password": {password}})
}

type tokens struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Error   string `json:"error"`
}

func (m *mcpTest) token(f url.Values) (int, tokens) {
	resp, body := m.form("/mcp/oauth/token", f)
	var out tokens
	_ = json.Unmarshal([]byte(body), &out)
	return resp.StatusCode, out
}

func (m *mcpTest) code(client string) string {
	m.Helper()
	resp, body := m.signIn(client, "harmen", "admin-pw")
	to, err := url.Parse(resp.Header.Get("Location"))
	if err != nil || resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(to.String(), callback+"?") || to.Query().Get("state") != "st&te" || to.Query().Get("iss") != m.url {
		m.Fatalf("sign in: %d %s %s", resp.StatusCode, to, body)
	}
	return to.Query().Get("code")
}

func (m *mcpTest) connect() (client string, tk tokens) {
	m.Helper()
	status, client := m.register(callback)
	if status != http.StatusCreated {
		m.Fatal("register", status)
	}
	status, tk = m.token(url.Values{"grant_type": {"authorization_code"}, "client_id": {client}, "code": {m.code(client)}, "code_verifier": {verifier}, "redirect_uri": {callback}, "resource": {m.url + "/mcp"}})
	if status != 200 || tk.Access == "" || tk.Refresh == "" {
		m.Fatal("token", status, tk)
	}
	return client, tk
}

// works tells whether an access token gets in.
func (m *mcpTest) works(access string) bool {
	req, _ := http.NewRequest("POST", m.url+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2025-11-25")
	req.Header.Set("Authorization", "Bearer "+access)
	resp, body := m.send(req)
	return resp.StatusCode == 200 && strings.Contains(body, "search_downloads")
}

func TestMCPSignIn(t *testing.T) {
	m := newMCP(t)

	// Claude finds its way from the first refusal.
	req, _ := http.NewRequest("POST", m.url+"/mcp", strings.NewReader("{}"))
	resp, _ := m.send(req)
	if at := resp.Header.Get("WWW-Authenticate"); resp.StatusCode != 401 || !strings.Contains(at, m.url+"/.well-known/oauth-protected-resource/mcp") {
		t.Fatalf("without a token: %d %q", resp.StatusCode, at)
	}
	_, body := m.get("/.well-known/oauth-protected-resource/mcp")
	if !strings.Contains(body, `"resource":"`+m.url+`/mcp"`) || !strings.Contains(body, `"authorization_servers":["`+m.url+`"]`) {
		t.Error(body)
	}
	_, body = m.get("/.well-known/oauth-authorization-server")
	if !strings.Contains(body, `"issuer":"`+m.url+`"`) || !strings.Contains(body, `"S256"`) {
		t.Error(body)
	}

	client, tk := m.connect()
	if !m.works(tk.Access) || m.works(tk.Refresh) || m.works("nonsense") {
		t.Error("only the access token should work")
	}

	// A refresh token works for its own app, once (and shortly after).
	_, other := m.register(callback)
	if status, got := m.token(url.Values{"grant_type": {"refresh_token"}, "client_id": {other}, "refresh_token": {tk.Refresh}}); status != 400 || got.Error != "invalid_grant" {
		t.Error("another app refreshed", status, got)
	}
	status, next := m.token(url.Values{"grant_type": {"refresh_token"}, "client_id": {client}, "refresh_token": {tk.Refresh}})
	if status != 200 || !m.works(next.Access) || next.Refresh == tk.Refresh {
		t.Error("refresh", status)
	}

	// Disconnected in the settings: out at once.
	admin, kid := client2(t, m, "harmen", "admin-pw"), client2(t, m, "kid", "kid-pw")
	if code := do(t, kid, "GET", m.url+"/api/mcp/connections", ""); code != 403 {
		t.Error("someone else sees the connections", code)
	}
	list, err := m.svc.Store.MCPConnections(t.Context())
	if err != nil || len(list) != 1 || list[0].Client != "Claude" || list[0].UserName != "harmen" {
		t.Fatal(list, err)
	}
	if code := do(t, admin, "DELETE", fmt.Sprintf("%s/api/mcp/connections/%d", m.url, list[0].ID), ""); code != 204 {
		t.Error("disconnect", code)
	}
	if status, _ := m.token(url.Values{"grant_type": {"refresh_token"}, "client_id": {client}, "refresh_token": {next.Refresh}}); m.works(next.Access) || status != 400 {
		t.Error("still in after disconnecting")
	}
}

func client2(t *testing.T, m *mcpTest, name, password string) *http.Client {
	c := client()
	if code := do(t, c, "POST", m.url+"/api/auth/login", fmt.Sprintf(`{"username":%q,"password":%q}`, name, password)); code != 200 {
		t.Fatal("login", code)
	}
	return c
}

func TestMCPRefuses(t *testing.T) {
	m := newMCP(t)
	if status, _ := m.register("https://evil.example/cb"); status != 400 {
		t.Error("a strange site could register", status)
	}
	_, id := m.register(callback)

	for name, c := range map[string]struct {
		client string
		change func(url.Values)
		status int
		error  string // in the address it goes back to
	}{
		"unknown app":     {client: "nonsense", status: 400},
		"other address":   {client: id, change: func(q url.Values) { q.Set("redirect_uri", "https://claude.ai/other") }, status: 400},
		"without PKCE":    {client: id, change: func(q url.Values) { q.Del("code_challenge") }, status: 302, error: "invalid_request"},
		"plain PKCE":      {client: id, change: func(q url.Values) { q.Set("code_challenge_method", "plain") }, status: 302, error: "invalid_request"},
		"other server":    {client: id, change: func(q url.Values) { q.Set("resource", "https://other.example/mcp") }, status: 302, error: "invalid_target"},
		"implicit tokens": {client: id, change: func(q url.Values) { q.Set("response_type", "token") }, status: 302, error: "unsupported_response_type"},
	} {
		resp, _ := m.get(m.authorizeURL(c.client, c.change))
		to, _ := url.Parse(resp.Header.Get("Location"))
		if resp.StatusCode != c.status || to.Query().Get("error") != c.error {
			t.Errorf("%s: %d %s", name, resp.StatusCode, to)
		}
	}

	if resp, body := m.signIn(id, "harmen", "wrong"); resp.StatusCode != 401 || !strings.Contains(body, `role="alert"`) || resp.Header.Get("X-Frame-Options") != "DENY" {
		t.Error("wrong password", resp.StatusCode)
	}
	if resp, body := m.signIn(id, "kid", "kid-pw"); resp.StatusCode != 403 || !strings.Contains(body, "Only administrators") {
		t.Error("not an administrator", resp.StatusCode, body)
	}
	if resp, _ := m.form("/mcp/oauth/authorize", url.Values{"ask": {id}, "username": {"harmen"}, "password": {"admin-pw"}}); resp.StatusCode != 400 {
		t.Error("a client id passed for a form", resp.StatusCode)
	}

	// A code works once, with its verifier.
	good := url.Values{"grant_type": {"authorization_code"}, "client_id": {id}, "code": {m.code(id)}, "code_verifier": {verifier}}
	bad := url.Values{"grant_type": {"authorization_code"}, "client_id": {id}, "code": {m.code(id)}, "code_verifier": {"another"}}
	if status, tk := m.token(bad); status != 400 || tk.Error != "invalid_grant" {
		t.Error("wrong verifier", status)
	}
	if status, _ := m.token(good); status != 200 {
		t.Error("code", status)
	}
	if status, _ := m.token(good); status != 400 {
		t.Error("the code worked twice", status)
	}

	// Someone who isn't an administrator any more is out.
	_, tk := m.connect()
	if _, err := m.svc.Store.UpsertUser(t.Context(), store.User{ID: "u1", Name: "harmen"}, false); err != nil {
		t.Fatal(err)
	}
	if m.works(tk.Access) {
		t.Error("still in without being an administrator")
	}

	// Off, there is nothing.
	cfg := m.svc.Settings()
	cfg.MCP.Enabled = false
	if err := m.svc.SaveSettings(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/mcp", "/.well-known/oauth-protected-resource/mcp", "/.well-known/oauth-authorization-server", "/mcp/oauth/authorize"} {
		if resp, _ := m.get(p); resp.StatusCode != 404 {
			t.Errorf("%s is there while it is off: %d", p, resp.StatusCode)
		}
	}
}

func TestMCPGuessing(t *testing.T) {
	m := newMCP(t)
	_, id := m.register(callback)
	for range 10 {
		m.signIn(id, "harmen", "wrong")
	}
	if resp, _ := m.signIn(id, "harmen", "admin-pw"); resp.StatusCode != 429 {
		t.Error("guessing goes on", resp.StatusCode)
	}
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

// session connects as Claude does.
func (m *mcpTest) session() *sdk.ClientSession {
	m.Helper()
	_, tk := m.connect()
	s, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil).Connect(m.Context(), &sdk.StreamableClientTransport{
		Endpoint: m.url + "/mcp", HTTPClient: &http.Client{Transport: bearer(tk.Access)}}, nil)
	if err != nil {
		m.Fatal(err)
	}
	m.Cleanup(func() { s.Close() })
	return s
}

func call(t *testing.T, s *sdk.ClientSession, name string, args map[string]any) (map[string]any, string, bool) {
	t.Helper()
	r, err := s.CallTool(t.Context(), &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	text := r.Content[0].(*sdk.TextContent).Text
	for _, secret := range []string{"tmdb-api-key", "jellyfin-api-key", "passkeyvalue", "0123456789", "fallback", "btih"} {
		if strings.Contains(text, secret) {
			t.Errorf("%s gives away %s: %s", name, secret, text)
		}
	}
	var out map[string]any
	_ = json.Unmarshal([]byte(text), &out)
	return out, text, r.IsError
}

func TestMCPTools(t *testing.T) {
	m := newMCP(t)
	s := m.session()
	ctx := t.Context()

	list, err := s.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	pages := map[string]bool{}
	for _, tool := range list.Tools {
		reads := !slices.Contains([]string{"add_title", "search_now", "start_download", "cancel_download", "set_auto_download", "test_service", "edit_subtitle", "write_subtitle", "restore_subtitle"}, tool.Name)
		if tool.Annotations.ReadOnlyHint != reads || *tool.Annotations.DestructiveHint != (tool.Name == "cancel_download" || tool.Name == "start_download" || tool.Name == "restore_subtitle") {
			t.Errorf("%s has the wrong hints", tool.Name)
		}
		if ui, ok := tool.Meta["ui"].(map[string]any); ok {
			pages[ui["resourceUri"].(string)] = true
		}
	}
	if len(pages) != 8 {
		t.Error("components", pages)
	}
	for uri := range pages {
		r, err := s.ReadResource(ctx, &sdk.ReadResourceParams{URI: uri})
		if err != nil || r.Contents[0].MIMEType != "text/html;profile=mcp-app" || !strings.Contains(r.Contents[0].Text, "<!doctype html>") {
			t.Error(uri, err)
		}
	}

	// Find it, look what there is, and pick one.
	out, _, _ := call(t, s, "search_titles", map[string]any{"text": "alien"})
	if ts := out["titles"].([]any); len(ts) != 2 || ts[0].(map[string]any)["mediaId"] != nil {
		t.Error(out)
	}
	out, text, bad := call(t, s, "search_downloads", map[string]any{"type": "movie", "tmdbId": 348})
	if bad || out["total"] != 2.0 || out["accepted"] != 1.0 {
		t.Fatal(text)
	}
	first := out["releases"].([]any)[0].(map[string]any)
	if all, _ := m.svc.Store.ListMedia(ctx); len(all) != 0 || len(m.torrent.added) != 0 {
		t.Error("searching changed something")
	}
	out, text, bad = call(t, s, "start_download", map[string]any{"ref": first["ref"]})
	if bad || len(m.torrent.added) != 1 || !strings.HasPrefix(m.torrent.added[0], "magnet:?xt=urn:btih:aa") {
		t.Fatal(text, m.torrent.added)
	}
	d := out["downloads"].([]any)[0].(map[string]any)
	if d["title"] != "Alien (1979)" || d["indexer"] != "fake" || d["torrent"].(map[string]any)["seeds"] != 7.0 {
		t.Error(d)
	}
	if _, text, bad = call(t, s, "start_download", map[string]any{"ref": "nonsense"}); !bad || !strings.Contains(text, "search again") {
		t.Error(text)
	}
	if out, text, _ = call(t, s, "downloads", nil); out["total"] != 1.0 {
		t.Error(text)
	}
	if out, text, _ = call(t, s, "search_library", map[string]any{"text": "ALIEN"}); out["total"] != 1.0 || !strings.Contains(text, `"status":"downloading"`) {
		t.Error(text)
	}
	if _, text, bad = call(t, s, "cancel_download", map[string]any{"ids": []any{d["id"]}}); bad || len(m.torrent.deleted) != 1 {
		t.Error(text, m.torrent.deleted)
	}

	// Add one, and let seer look for it by itself or not.
	if _, text, bad = call(t, s, "add_title", map[string]any{"type": "movie", "tmdbId": 348, "monitor": "all"}); !bad {
		t.Error("a movie with seasons", text)
	}
	if _, text, bad = call(t, s, "add_title", map[string]any{"type": "movie", "tmdbId": 348}); bad || !strings.Contains(text, "seer looks for it now") {
		t.Error(text)
	}
	media, err := m.svc.Store.MediaByTMDB(ctx, "movie", 348)
	if err != nil || !media.Monitored {
		t.Fatal(media, err)
	}
	if rs, _ := m.svc.Store.Requests(ctx, "u1", "", 0); len(rs) != 1 || rs[0].RequestedBy != "harmen" {
		t.Error("whose request is it", rs)
	}
	call(t, s, "set_auto_download", map[string]any{"mediaId": media.ID, "on": false})
	if media, _ = m.svc.Store.Media(ctx, media.ID); media.Monitored {
		t.Error("still on")
	}
	if _, text, bad = call(t, s, "search_now", map[string]any{"mediaId": media.ID}); !bad {
		t.Error(text)
	}

	// Looking around.
	file := filepath.Join(m.library, "Alien (1979)", "alien.mkv")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("film"), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret")
	_ = os.WriteFile(outside, nil, 0o600)
	_ = os.Symlink(filepath.Dir(outside), filepath.Join(m.library, "link"))
	if _, text, bad = call(t, s, "look_on_disk", map[string]any{"path": filepath.Dir(file)}); bad || !strings.Contains(text, "alien.mkv") {
		t.Error(text)
	}
	for _, p := range []string{"/etc", filepath.Dir(outside), filepath.Join(m.library, "link"), m.library + "/../"} {
		if _, text, bad = call(t, s, "look_on_disk", map[string]any{"path": p}); !bad {
			t.Error("could look in", p, text)
		}
	}
	for _, p := range []string{"/account/1", "/movie/../account", "movie/1", "/movie/1?api_key=x", "//evil.example/movie"} {
		if _, text, bad = call(t, s, "tmdb_get", map[string]any{"path": p}); !bad {
			t.Error("asked TMDB", p, text)
		}
	}
	if _, text, bad = call(t, s, "tmdb_get", map[string]any{"path": "/movie/999"}); !bad || !strings.Contains(text, "[hidden]") {
		t.Error(text)
	}
	if _, text, _ = call(t, s, "search_downloads", map[string]any{"mediaId": media.ID, "text": "broken"}); !strings.Contains(text, "passkey=[hidden] 503") {
		t.Error(text)
	}
	if _, text, _ = call(t, s, "logs", map[string]any{"text": "indexer search failed"}); !strings.Contains(text, "[hidden]") {
		t.Error(text)
	}
	if out, text, _ = call(t, s, "judge_release", map[string]any{"name": "Alien.1979.HDCAM.x264-BAD", "mediaId": media.ID}); len(out["couldBe"].([]any)) != 1 || out["for"].(map[string]any)["accepted"] != false {
		t.Error(text)
	}
	if out, text, _ = call(t, s, "search_performance", nil); out["total"].(float64) < 2 || !strings.Contains(text, `"failed":1`) {
		t.Error(text)
	}
	for name, args := range map[string]map[string]any{
		"status": nil, "torrent_files": {"downloadId": d["id"]}, "needs_attention": nil, "get_title": {"mediaId": media.ID}, "history": nil, "torrents": nil, "requests": nil, "blocked_releases": nil,
		"settings": nil, "discover": {"list": "popular-movies"}, "related": {"mediaId": media.ID}, "test_service": {"service": "tmdb"},
		"show_titles": {"titles": []any{map[string]any{"type": "movie", "tmdbId": 348, "note": "a classic"}}},
	} {
		if out, text, bad := call(t, s, name, args); bad || out == nil {
			t.Errorf("%s: %s", name, text)
		}
	}
	if out, text, _ = call(t, s, "get_title", map[string]any{"type": "movie", "tmdbId": 348}); out["title"].(map[string]any)["mediaId"] != float64(media.ID) {
		t.Error(text)
	}
}

// A movie and a series can have the same name, and the same TMDB id.
func TestMCPJellyfinFiles(t *testing.T) {
	m := newMCP(t)
	s := m.session()
	item := func(id, typ, name, tmdb string) map[string]any {
		return map[string]any{"Id": id, "Type": typ, "Name": name, "Path": "/media/" + id, "ProviderIds": map[string]string{"Tmdb": tmdb}}
	}
	items := []map[string]any{
		item("movie", "Movie", "Fargo", "348"), item("series", "Series", "Fargo", "348"),
		item("other", "Movie", "Alien", "1"),
	}
	for i, season := range []int{1, 1, 2} {
		e := item(fmt.Sprint("episode", i), "Episode", "Episode", "")
		e["SeriesId"], e["ParentIndexNumber"], e["IndexNumber"] = "series", season, i+1
		items = append(items, e)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q, out := r.URL.Query(), []map[string]any{}
		for _, it := range items {
			if it["Type"] == q.Get("IncludeItemTypes") && strings.Contains(it["Name"].(string), q.Get("searchTerm")) &&
				(q.Get("ParentId") == "" || it["SeriesId"] == q.Get("ParentId")) {
				out = append(out, it)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"Items": out, "TotalRecordCount": len(out)})
	}))
	t.Cleanup(srv.Close)
	cfg := m.svc.Settings()
	cfg.Jellyfin.URL = srv.URL
	if err := m.svc.SaveSettings(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	movie, series := store.Media{Type: "movie", TMDBID: 348, Title: "Fargo"}, store.Media{Type: "tv", TMDBID: 348, Title: "Fargo"}
	for _, title := range []*store.Media{&movie, &series} {
		if err := m.svc.Store.UpsertMedia(t.Context(), title); err != nil {
			t.Fatal(err)
		}
	}

	// What is found, as type and number of files.
	for _, c := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"name", map[string]any{"name": "Fargo"}, "movie 1, tv 3"},
		{"name of a movie", map[string]any{"name": "Alien"}, "movie 1"},
		{"name and season", map[string]any{"name": "Fargo", "season": 1}, "tv 2"},
		{"name and movie", map[string]any{"name": "Fargo", "type": "movie"}, "movie 1"},
		{"name and tv", map[string]any{"name": "Fargo", "type": "tv"}, "tv 3"},
		{"name, tv and season", map[string]any{"name": "Fargo", "type": "tv", "season": 2}, "tv 1"},
		{"mediaId", map[string]any{"mediaId": movie.ID}, "movie 1"},
		{"mediaId and season", map[string]any{"mediaId": series.ID, "season": 1}, "tv 2"},
		{"tmdbId and movie", map[string]any{"tmdbId": 348, "type": "movie"}, "movie 1"},
		{"tmdbId and tv", map[string]any{"tmdbId": 348, "type": "tv", "season": 1}, "tv 2"},
	} {
		out, text, failed := call(t, s, "jellyfin_files", c.args)
		var got []string
		found, _ := out["found"].([]any)
		for _, f := range found {
			f := f.(map[string]any)
			got = append(got, fmt.Sprint(f["type"], " ", len(f["files"].([]any))))
		}
		if failed || strings.Join(got, ", ") != c.want {
			t.Errorf("%s: %q, want %q: %s", c.name, got, c.want, text)
		}
	}
	for want, args := range map[string]map[string]any{
		"type (movie or tv)":  {"tmdbId": 348},
		"type is movie or tv": {"name": "Fargo", "type": "series"},
	} {
		if _, text, failed := call(t, s, "jellyfin_files", args); !failed || !strings.Contains(text, want) {
			t.Errorf("%v: %s, want an error with %q", args, text, want)
		}
	}
}
