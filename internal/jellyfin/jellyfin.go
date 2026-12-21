// Package jellyfin reads the Jellyfin library so seer knows what you
// already own, and asks Jellyfin to rescan after imports.
package jellyfin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

func New(baseURL, apiKey string) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), APIKey: apiKey, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

func (c *Client) Configured() bool { return c.BaseURL != "" && c.APIKey != "" }

func (c *Client) req(ctx context.Context, method, path string, q url.Values, out any) error {
	return c.reqBody(ctx, method, path, q, nil, out)
}

func (c *Client) reqBody(ctx context.Context, method, path string, q url.Values, in, out any) error {
	u := c.BaseURL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", fmt.Sprintf(`MediaBrowser Client="seer", Device="seer", DeviceId="seer", Version="0.1", Token="%s"`, c.APIKey))
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("jellyfin %s: %s", path, resp.Status)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

type Item struct {
	ID                string            `json:"Id"`
	Name              string            `json:"Name"`
	Type              string            `json:"Type"`
	ProductionYear    int               `json:"ProductionYear"`
	ProviderIDs       map[string]string `json:"ProviderIds"`
	SeriesID          string            `json:"SeriesId"`
	ParentIndexNumber int               `json:"ParentIndexNumber"`
	IndexNumber       int               `json:"IndexNumber"`
	IndexNumberEnd    int               `json:"IndexNumberEnd"`
	LocationType      string            `json:"LocationType"`
}

// Provider returns a provider id case-insensitively (Tmdb, Imdb, Tvdb).
func (i Item) Provider(name string) string {
	for k, v := range i.ProviderIDs {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// Items lists all items of the given type ("Movie", "Series", "Episode").
func (c *Client) Items(ctx context.Context, itemType string) ([]Item, error) {
	var out []Item
	const pageSize = 1000
	for start := 0; ; start += pageSize {
		var resp struct {
			Items            []Item `json:"Items"`
			TotalRecordCount int    `json:"TotalRecordCount"`
		}
		q := url.Values{
			"IncludeItemTypes": {itemType},
			"Recursive":        {"true"},
			"Fields":           {"ProviderIds"},
			"IsMissing":        {"false"},
			"StartIndex":       {fmt.Sprint(start)},
			"Limit":            {fmt.Sprint(pageSize)},
		}
		if err := c.req(ctx, http.MethodGet, "/Items", q, &resp); err != nil {
			return nil, err
		}
		out = append(out, resp.Items...)
		if len(resp.Items) < pageSize || len(out) >= resp.TotalRecordCount {
			return out, nil
		}
	}
}

// Refresh asks Jellyfin to scan all libraries.
func (c *Client) Refresh(ctx context.Context) error {
	return c.req(ctx, http.MethodPost, "/Library/Refresh", nil, nil)
}

// Ping checks the connection and API key.
func (c *Client) Ping(ctx context.Context) (string, error) {
	var info struct {
		ServerName string `json:"ServerName"`
		Version    string `json:"Version"`
	}
	err := c.req(ctx, http.MethodGet, "/System/Info", nil, &info)
	return info.ServerName + " " + info.Version, err
}

// MediaUpdated tells Jellyfin that files under these paths were created or
// replaced, so it only rescans those folders.
func (c *Client) MediaUpdated(ctx context.Context, paths []string) error {
	type update struct {
		Path       string `json:"Path"`
		UpdateType string `json:"UpdateType"`
	}
	body := struct {
		Updates []update `json:"Updates"`
	}{}
	for _, p := range paths {
		body.Updates = append(body.Updates, update{Path: p, UpdateType: "Created"})
	}
	return c.reqBody(ctx, http.MethodPost, "/Library/Media/Updated", nil, body, nil)
}

// FindByTMDB returns the Jellyfin item id of a movie or series by TMDB id.
func (c *Client) FindByTMDB(ctx context.Context, mediaType string, tmdbID int64) (string, error) {
	itemType := "Movie"
	if mediaType == "tv" {
		itemType = "Series"
	}
	var resp struct {
		Items []Item `json:"Items"`
	}
	q := url.Values{"IncludeItemTypes": {itemType}, "Recursive": {"true"}, "Fields": {"ProviderIds"},
		"AnyProviderIdEquals": {fmt.Sprintf("tmdb.%d", tmdbID)}, "Limit": {"5"}}
	if err := c.req(ctx, http.MethodGet, "/Items", q, &resp); err != nil {
		return "", err
	}
	for _, it := range resp.Items {
		if it.Provider("Tmdb") == fmt.Sprint(tmdbID) {
			return it.ID, nil
		}
	}
	return "", nil
}
