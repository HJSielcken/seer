// Package qbit is a client for the qBittorrent Web API v2.
package qbit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Client struct {
	BaseURL  string
	Username string
	Password string

	mu       sync.Mutex
	http     *http.Client
	loggedIn bool
}

func New(baseURL, username, password string) *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{
		BaseURL:  strings.TrimRight(baseURL, "/"),
		Username: username,
		Password: password,
		http:     &http.Client{Timeout: 20 * time.Second, Jar: jar},
	}
}

var ErrAuth = errors.New("qbittorrent: login failed")

// SetTransport sets what makes the calls.
func (c *Client) SetTransport(t http.RoundTripper) { c.http.Transport = t }

func (c *Client) login(ctx context.Context) error {
	form := url.Values{"username": {c.Username}, "password": {c.Password}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/v2/auth/login", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", c.BaseURL) // qBittorrent checks Referer/Origin (CSRF protection)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	// Older qBittorrent answers 200 "Ok." or 200 "Fails."; newer versions
	// answer 204 No Content on success (and when auth is bypassed for the
	// client's subnet) and 401 on bad credentials.
	if resp.StatusCode < 200 || resp.StatusCode > 299 || strings.TrimSpace(string(body)) == "Fails." {
		return fmt.Errorf("%w: %s %s", ErrAuth, resp.Status, strings.TrimSpace(string(body)))
	}
	c.loggedIn = true
	return nil
}

// do performs an API call, logging in first and once more on 403.
func (c *Client) do(ctx context.Context, method, path string, form url.Values) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for attempt := 0; attempt < 2; attempt++ {
		if !c.loggedIn {
			if err := c.login(ctx); err != nil {
				return nil, err
			}
		}
		var body io.Reader
		u := c.BaseURL + path
		if method == http.MethodGet && form != nil {
			u += "?" + form.Encode()
		} else if form != nil {
			body = strings.NewReader(form.Encode())
		}
		req, err := http.NewRequestWithContext(ctx, method, u, body)
		if err != nil {
			return nil, err
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		req.Header.Set("Referer", c.BaseURL)
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
			c.loggedIn = false
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("qbittorrent %s: %s %s", path, resp.Status, strings.TrimSpace(string(data)))
		}
		return data, nil
	}
	return nil, ErrAuth
}

// Version returns the qBittorrent application version (useful as a test).
func (c *Client) Version(ctx context.Context) (string, error) {
	b, err := c.do(ctx, http.MethodGet, "/api/v2/app/version", nil)
	return strings.TrimSpace(string(b)), err
}

type AddOptions struct {
	SavePath string
	Category string
	Tags     []string
	Paused   bool
}

// Add adds a torrent by magnet link or .torrent URL.
func (c *Client) Add(ctx context.Context, link string, o AddOptions) error {
	f := url.Values{"urls": {link}}
	if o.SavePath != "" {
		f.Set("savepath", o.SavePath)
	}
	if o.Category != "" {
		f.Set("category", o.Category)
	}
	if len(o.Tags) > 0 {
		f.Set("tags", strings.Join(o.Tags, ","))
	}
	if o.Paused {
		f.Set("paused", "true")
		f.Set("stopped", "true") // qBittorrent 5 renamed paused to stopped
	}
	b, err := c.do(ctx, http.MethodPost, "/api/v2/torrents/add", f)
	if err != nil {
		return err
	}
	if s := strings.TrimSpace(string(b)); s == "Fails." {
		return errors.New("qbittorrent refused the torrent")
	}
	return nil
}

// EnsureCategory creates the category if it does not exist yet.
func (c *Client) EnsureCategory(ctx context.Context, name, savePath string) error {
	b, err := c.do(ctx, http.MethodGet, "/api/v2/torrents/categories", nil)
	if err != nil {
		return err
	}
	var cats map[string]json.RawMessage
	if err := json.Unmarshal(b, &cats); err == nil {
		if _, ok := cats[name]; ok {
			return nil
		}
	}
	_, err = c.do(ctx, http.MethodPost, "/api/v2/torrents/createCategory", url.Values{"category": {name}, "savePath": {savePath}})
	return err
}

// CategoryPaths returns where qBittorrent saves each category: its own
// save path, or (when empty) the default save path plus the category name.
func (c *Client) CategoryPaths(ctx context.Context) (map[string]string, string, error) {
	b, err := c.do(ctx, http.MethodGet, "/api/v2/torrents/categories", nil)
	if err != nil {
		return nil, "", err
	}
	var cats map[string]struct {
		SavePath string `json:"savePath"`
	}
	if err := json.Unmarshal(b, &cats); err != nil {
		return nil, "", err
	}
	def, err := c.do(ctx, http.MethodGet, "/api/v2/app/defaultSavePath", nil)
	if err != nil {
		return nil, "", err
	}
	base := strings.TrimRight(strings.TrimSpace(string(def)), "/")
	out := map[string]string{}
	for name, cat := range cats {
		p := cat.SavePath
		if p == "" {
			p = base + "/" + name
		}
		out[name] = p
	}
	return out, base, nil
}

type Torrent struct {
	Hash        string  `json:"hash"`
	InfohashV1  string  `json:"infohash_v1"`
	InfohashV2  string  `json:"infohash_v2"`
	Name        string  `json:"name"`
	State       string  `json:"state"`
	Progress    float64 `json:"progress"`
	Size        int64   `json:"size"`
	DLSpeed     int64   `json:"dlspeed"`
	UPSpeed     int64   `json:"upspeed"`
	ETA         int64   `json:"eta"`
	NumSeeds    int     `json:"num_seeds"`
	NumLeechs   int     `json:"num_leechs"`
	Ratio       float64 `json:"ratio"`
	Downloaded  int64   `json:"downloaded"`
	ForceStart  bool    `json:"force_start"`
	Priority    int     `json:"priority"`
	Category    string  `json:"category"`
	Tags        string  `json:"tags"`
	SavePath    string  `json:"save_path"`
	ContentPath string  `json:"content_path"`
	AddedOn     int64   `json:"added_on"`
}

// Errored reports whether qBittorrent gave up on the torrent.
func (t Torrent) Errored() bool { return t.State == "error" || t.State == "missingFiles" }

// Done reports whether all data has been downloaded.
func (t Torrent) Done() bool { return t.Progress >= 1 }

// Torrents lists torrents, filtered by category and/or hashes when given.
func (c *Client) Torrents(ctx context.Context, category string, hashes ...string) ([]Torrent, error) {
	f := url.Values{}
	if category != "" {
		f.Set("category", category)
	}
	if len(hashes) > 0 {
		f.Set("hashes", strings.Join(hashes, "|"))
	}
	b, err := c.do(ctx, http.MethodGet, "/api/v2/torrents/info", f)
	if err != nil {
		return nil, err
	}
	var out []Torrent
	return out, json.Unmarshal(b, &out)
}

// Delete removes torrents, optionally with their data.
func (c *Client) Delete(ctx context.Context, deleteFiles bool, hashes ...string) error {
	_, err := c.do(ctx, http.MethodPost, "/api/v2/torrents/delete", url.Values{
		"hashes": {strings.Join(hashes, "|")}, "deleteFiles": {fmt.Sprint(deleteFiles)}})
	return err
}

type File struct {
	Name         string  `json:"name"` // path relative to the save path
	Size         int64   `json:"size"`
	Progress     float64 `json:"progress"`
	Priority     int     `json:"priority"` // 0 = do not download
	Availability float64 `json:"availability"`
}

// How early qBittorrent downloads a file.
const (
	PriorityHigh = 6 // normal is 1
	PriorityMax  = 7
)

// Files lists the files of a torrent. It is empty until metadata is known.
func (c *Client) Files(ctx context.Context, hash string) ([]File, error) {
	b, err := c.do(ctx, http.MethodGet, "/api/v2/torrents/files", url.Values{"hash": {hash}})
	if err != nil {
		return nil, err
	}
	var out []File
	return out, json.Unmarshal(b, &out)
}

// SetFilePriority sets how soon files of a torrent are downloaded, by their
// place in what Files returns: 0 is not at all, or one of the priorities above.
func (c *Client) SetFilePriority(ctx context.Context, hash string, priority int, files ...int) error {
	ids := make([]string, len(files))
	for i, f := range files {
		ids[i] = strconv.Itoa(f)
	}
	_, err := c.do(ctx, http.MethodPost, "/api/v2/torrents/filePrio", url.Values{
		"hash": {hash}, "id": {strings.Join(ids, "|")}, "priority": {strconv.Itoa(priority)}})
	return err
}

// Stalled reports torrents that are stuck fetching metadata or peers.
func (t Torrent) Stalled() bool {
	return t.State == "metaDL" || t.State == "stalledDL" || t.State == "forcedMetaDL"
}

// Paused reports whether the torrent is paused/stopped.
func (t Torrent) Paused() bool {
	return strings.HasPrefix(t.State, "paused") || strings.HasPrefix(t.State, "stopped")
}

func (c *Client) hashAction(ctx context.Context, path string, hashes []string, extra url.Values) error {
	f := url.Values{"hashes": {strings.Join(hashes, "|")}}
	for k, v := range extra {
		f[k] = v
	}
	_, err := c.do(ctx, http.MethodPost, path, f)
	return err
}

// Pause stops torrents (qBittorrent 5 "stop", falling back to 4.x "pause").
func (c *Client) Pause(ctx context.Context, hashes ...string) error {
	if err := c.hashAction(ctx, "/api/v2/torrents/stop", hashes, nil); err == nil {
		return nil
	}
	return c.hashAction(ctx, "/api/v2/torrents/pause", hashes, nil)
}

// Resume starts torrents (qBittorrent 5 "start", falling back to "resume").
func (c *Client) Resume(ctx context.Context, hashes ...string) error {
	if err := c.hashAction(ctx, "/api/v2/torrents/start", hashes, nil); err == nil {
		return nil
	}
	return c.hashAction(ctx, "/api/v2/torrents/resume", hashes, nil)
}

func (c *Client) ForceStart(ctx context.Context, on bool, hashes ...string) error {
	return c.hashAction(ctx, "/api/v2/torrents/setForceStart", hashes, url.Values{"value": {fmt.Sprint(on)}})
}

func (c *Client) Recheck(ctx context.Context, hashes ...string) error {
	return c.hashAction(ctx, "/api/v2/torrents/recheck", hashes, nil)
}

func (c *Client) Reannounce(ctx context.Context, hashes ...string) error {
	return c.hashAction(ctx, "/api/v2/torrents/reannounce", hashes, nil)
}

// TopPriority moves torrents to the top of the download queue.
func (c *Client) TopPriority(ctx context.Context, hashes ...string) error {
	return c.hashAction(ctx, "/api/v2/torrents/topPrio", hashes, nil)
}

type TransferInfo struct {
	DLSpeed    int64  `json:"dl_info_speed"`
	UPSpeed    int64  `json:"up_info_speed"`
	DLLimit    int64  `json:"dl_rate_limit"`
	UPLimit    int64  `json:"up_rate_limit"`
	Connection string `json:"connection_status"`
	DHTNodes   int    `json:"dht_nodes"`
}

func (c *Client) Transfer(ctx context.Context) (TransferInfo, error) {
	var out TransferInfo
	b, err := c.do(ctx, http.MethodGet, "/api/v2/transfer/info", nil)
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal(b, &out)
}

// Index maps every hash a torrent is known by to the torrent. qBittorrent 5
// identifies hybrid (v1+v2) torrents by their truncated v2 hash, while
// indexers and magnets use the v1 hash.
func Index(ts []Torrent) map[string]Torrent {
	out := make(map[string]Torrent, len(ts)*2)
	for _, t := range ts {
		for _, h := range []string{t.Hash, t.InfohashV1, t.InfohashV2} {
			h = strings.ToLower(h)
			if len(h) > 40 {
				h = h[:40]
			}
			if h != "" {
				out[h] = t
			}
		}
	}
	return out
}
