// Package arr reads a library from Sonarr and Radarr through their v3 APIs.
// It only ever sends GET requests, so nothing changes on their side.
package arr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	Name    string // "Sonarr" or "Radarr"; also checked against what answers
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

func New(name, baseURL, apiKey string) *Client {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL != "" && !strings.Contains(baseURL, "://") {
		baseURL = "http://" + baseURL
	}
	return &Client{Name: name, BaseURL: baseURL, APIKey: strings.TrimSpace(apiKey), HTTP: &http.Client{
		Timeout: 60 * time.Second,
		// Following a redirect would hand the API key to another address.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	u := c.BaseURL + "/api/v3/" + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return fmt.Errorf("%s: the URL is not valid", c.Name)
	}
	req.Header.Set("X-Api-Key", c.APIKey)
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("can't reach %s at %s: %w", c.Name, c.BaseURL, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("%s did not accept the API key (Settings → General → API Key)", c.Name)
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return fmt.Errorf("%s redirects to %s; check the URL, including a URL base such as /%s", c.Name,
			resp.Header.Get("Location"), strings.ToLower(c.Name))
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("%s answered %s for %s", c.Name, resp.Status, path)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("%s: %s did not return what the v3 API should: %w", c.Name, path, err)
	}
	return nil
}

// Check makes sure the right app answers and accepts the key.
func (c *Client) Check(ctx context.Context) (version string, err error) {
	var st struct {
		AppName string `json:"appName"`
		Version string `json:"version"`
	}
	if err := c.get(ctx, "system/status", nil, &st); err != nil {
		return "", err
	}
	if !strings.EqualFold(st.AppName, c.Name) {
		return "", fmt.Errorf("%s answers at %s, not %s", st.AppName, c.BaseURL, c.Name)
	}
	return st.Version, nil
}

type Quality struct {
	Name       string `json:"name"`
	Resolution int    `json:"resolution"`
}

type profileItem struct {
	Quality *Quality      `json:"quality"`
	Items   []profileItem `json:"items"`
	Allowed bool          `json:"allowed"`
}

type Profile struct {
	ID    int64         `json:"id"`
	Name  string        `json:"name"`
	Items []profileItem `json:"items"` // worst first
}

// Resolutions are the resolutions the profile allows, best first, e.g.
// ["2160p"] for Ultra-HD. SD qualities count as 480p.
func (p Profile) Resolutions() []string {
	out := []string{}
	var walk func(items []profileItem, parent bool)
	walk = func(items []profileItem, parent bool) {
		for _, it := range slices.Backward(items) {
			allowed := it.Allowed || parent // a group's own flag counts for its members
			if len(it.Items) > 0 {
				walk(it.Items, allowed)
				continue
			}
			if !allowed || it.Quality == nil {
				continue
			}
			res := ""
			switch r := it.Quality.Resolution; {
			case r >= 480:
				res = strconv.Itoa(r) + "p"
			case r > 0 || strings.Contains(it.Quality.Name, "SDTV") || strings.HasPrefix(it.Quality.Name, "DVD"):
				res = "480p"
			}
			if res != "" && !slices.Contains(out, res) {
				out = append(out, res)
			}
		}
	}
	walk(p.Items, false)
	return out
}

func (c *Client) Profiles(ctx context.Context) ([]Profile, error) {
	var out []Profile
	return out, c.get(ctx, "qualityprofile", nil, &out)
}

type Season struct {
	Number    int  `json:"seasonNumber"`
	Monitored bool `json:"monitored"`
}

type Series struct {
	ID              int64    `json:"id"`
	Title           string   `json:"title"`
	Year            int      `json:"year"`
	TVDBID          int64    `json:"tvdbId"`
	TMDBID          int64    `json:"tmdbId"` // Sonarr 4 and later
	IMDBID          string   `json:"imdbId"`
	Monitored       bool     `json:"monitored"`
	MonitorNewItems string   `json:"monitorNewItems"` // "all" or "none"; empty before Sonarr 4
	ProfileID       int64    `json:"qualityProfileId"`
	Path            string   `json:"path"`
	RootFolder      string   `json:"rootFolderPath"`
	Seasons         []Season `json:"seasons"`
}

func (c *Client) Series(ctx context.Context) ([]Series, error) {
	var out []Series
	return out, c.get(ctx, "series", nil, &out)
}

type Episode struct {
	Season     int       `json:"seasonNumber"`
	Episode    int       `json:"episodeNumber"`
	AirDateUTC time.Time `json:"airDateUtc"` // zero when unknown
	Monitored  bool      `json:"monitored"`
	HasFile    bool      `json:"hasFile"`
	FileID     int64     `json:"episodeFileId"`
}

func (c *Client) Episodes(ctx context.Context, seriesID int64) ([]Episode, error) {
	var out []Episode
	return out, c.get(ctx, "episode", url.Values{"seriesId": {strconv.FormatInt(seriesID, 10)}}, &out)
}

// File is a video in the library of Sonarr or Radarr.
type File struct {
	ID        int64  `json:"id"`
	Path      string `json:"path"` // as Sonarr or Radarr sees it
	Size      int64  `json:"size"`
	SceneName string `json:"sceneName"` // release it came from, when known
	Quality   struct {
		Quality Quality `json:"quality"`
	} `json:"quality"`
}

func (f File) Resolution() string {
	if r := f.Quality.Quality.Resolution; r > 0 {
		return strconv.Itoa(r) + "p"
	}
	return ""
}

func (c *Client) EpisodeFiles(ctx context.Context, seriesID int64) ([]File, error) {
	var out []File
	return out, c.get(ctx, "episodefile", url.Values{"seriesId": {strconv.FormatInt(seriesID, 10)}}, &out)
}

type Movie struct {
	ID         int64  `json:"id"`
	Title      string `json:"title"`
	Year       int    `json:"year"`
	TMDBID     int64  `json:"tmdbId"`
	IMDBID     string `json:"imdbId"`
	Monitored  bool   `json:"monitored"`
	HasFile    bool   `json:"hasFile"`
	Available  bool   `json:"isAvailable"`
	ProfileID  int64  `json:"qualityProfileId"`
	Path       string `json:"path"`
	RootFolder string `json:"rootFolderPath"`
	File       *File  `json:"movieFile"`
}

func (c *Client) Movies(ctx context.Context) ([]Movie, error) {
	var out []Movie
	return out, c.get(ctx, "movie", nil, &out)
}

// Blocked is a release that must not be downloaded again. ItemID is the
// series or movie id.
type Blocked struct {
	ItemID   int64
	Title    string
	InfoHash string // empty when the history no longer knows it
	Message  string
}

type record struct {
	SeriesID    int64  `json:"seriesId"`
	MovieID     int64  `json:"movieId"`
	SourceTitle string `json:"sourceTitle"`
	Protocol    string `json:"protocol"`
	Message     string `json:"message"`
	DownloadID  string `json:"downloadId"`
}

const pageSize = 1000

func (c *Client) records(ctx context.Context, path string, q url.Values) ([]record, error) {
	var all []record
	for page := 1; ; page++ {
		q.Set("page", strconv.Itoa(page))
		q.Set("pageSize", strconv.Itoa(pageSize))
		var res struct {
			Total   int      `json:"totalRecords"`
			Records []record `json:"records"`
		}
		if err := c.get(ctx, path, q, &res); err != nil {
			return nil, err
		}
		all = append(all, res.Records...)
		if len(res.Records) == 0 || len(all) >= res.Total {
			return all, nil
		}
	}
}

var reInfoHash = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Blocklist returns the blocked torrents, each release once. The blocklist
// API leaves out the torrent hash, so that comes from the history: the
// download id of a grabbed torrent is its hash.
func (c *Client) Blocklist(ctx context.Context) ([]Blocked, error) {
	recs, err := c.records(ctx, "blocklist", url.Values{})
	if err != nil {
		return nil, err
	}
	recs = slices.DeleteFunc(recs, func(r record) bool { return r.SourceTitle == "" || strings.EqualFold(r.Protocol, "usenet") })
	if len(recs) == 0 {
		return nil, nil
	}
	const grabbed = "1"
	hist, err := c.records(ctx, "history", url.Values{"eventType": {grabbed}})
	if err != nil {
		return nil, err
	}
	type key struct {
		item  int64
		title string
	}
	hashes := map[key][]string{}
	for _, h := range hist {
		k, hash := key{h.SeriesID + h.MovieID, h.SourceTitle}, strings.ToLower(h.DownloadID)
		if reInfoHash.MatchString(hash) && !slices.Contains(hashes[k], hash) {
			hashes[k] = append(hashes[k], hash)
		}
	}
	var out []Blocked
	seen := map[key]bool{}
	for _, r := range recs {
		k := key{r.SeriesID + r.MovieID, r.SourceTitle}
		if seen[k] {
			continue
		}
		seen[k] = true
		b := Blocked{ItemID: k.item, Title: r.SourceTitle, Message: r.Message}
		// The same name can belong to several torrents. Which one was bad
		// isn't recorded, so then only the name is blocked.
		if len(hashes[k]) == 1 {
			b.InfoHash = hashes[k][0]
		}
		out = append(out, b)
	}
	return out, nil
}
