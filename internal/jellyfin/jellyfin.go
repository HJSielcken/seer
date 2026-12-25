// Package jellyfin reads the Jellyfin library so seer knows what you
// already own, and asks Jellyfin to rescan after imports.
package jellyfin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

type Client struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client

	device string // see as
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
	req.Header.Set("Authorization", c.authorization())
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return statusError{path, resp.Status, resp.StatusCode}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// statusError is an answer that isn't a good one.
type statusError struct {
	path, status string
	code         int
}

func (e statusError) Error() string { return fmt.Sprintf("jellyfin %s: %s", e.path, e.status) }

// IsNotFound tells whether Jellyfin doesn't have something, or hides it.
func IsNotFound(err error) bool {
	var e statusError
	return errors.As(err, &e) && e.code == http.StatusNotFound
}

type Item struct {
	ID                string            `json:"Id"`
	Name              string            `json:"Name"`
	Type              string            `json:"Type"`
	ProductionYear    int               `json:"ProductionYear"`
	ProviderIDs       map[string]string `json:"ProviderIds"`
	SeriesID          string            `json:"SeriesId"`
	SeasonID          string            `json:"SeasonId"`
	ParentIndexNumber int               `json:"ParentIndexNumber"`
	IndexNumber       int               `json:"IndexNumber"`
	IndexNumberEnd    int               `json:"IndexNumberEnd"`
	LocationType      string            `json:"LocationType"`
	DateCreated       Time              `json:"DateCreated"` // when Jellyfin first saw it
	UserData          UserData          `json:"UserData"`    // only from Watched and PlayItems
	RunTimeTicks      int64             `json:"RunTimeTicks"`
	Path              string            `json:"Path"`
	MediaSources      []struct {
		Path string `json:"Path"`
	} `json:"MediaSources"` // every version of a movie
}

// Paths are the files of an item, as Jellyfin sees them.
func (i Item) Paths() []string {
	var out []string
	add := func(p string) {
		if p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	add(i.Path)
	for _, v := range i.MediaSources {
		add(v.Path)
	}
	return out
}

// UserData is what one user did with an item.
type UserData struct {
	Played         bool `json:"Played"`
	LastPlayedDate Time `json:"LastPlayedDate"` // zero when it was only ticked as watched
	// PositionTicks is where they stopped, 0 when it is done or not started.
	PositionTicks int64 `json:"PlaybackPositionTicks"`
}

// Time is a date from Jellyfin. Not all of them say their time zone, which is
// UTC then. One that can't be read is zero, rather than losing the whole list.
type Time struct{ time.Time }

func (t *Time) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05"} {
		if v, err := time.Parse(layout, s); err == nil {
			t.Time = v.UTC()
			return nil
		}
	}
	t.Time = time.Time{}
	return nil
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
	fields := "ProviderIds,DateCreated,Path"
	if itemType == "Movie" {
		fields += ",MediaSources"
	}
	return c.items(ctx, url.Values{"IncludeItemTypes": {itemType}, "Fields": {fields}, "IsMissing": {"false"}})
}

// ItemPaths are the files of one item.
func (c *Client) ItemPaths(ctx context.Context, id string) ([]string, error) {
	items, err := c.items(ctx, url.Values{"Ids": {id}, "Fields": {"Path,MediaSources"}})
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return items[0].Paths(), nil
}

// Find lists the movies or series with this TMDB id, or with this in their
// name when tmdbID is 0.
func (c *Client) Find(ctx context.Context, mediaType string, tmdbID int64, name string) ([]Item, error) {
	q := url.Values{"IncludeItemTypes": {"Movie"}, "Fields": {"ProviderIds,Path,MediaSources"}}
	if mediaType == "tv" {
		q = url.Values{"IncludeItemTypes": {"Series"}, "Fields": {"ProviderIds,Path"}}
	}
	if tmdbID == 0 {
		q.Set("searchTerm", name)
		return c.items(ctx, q)
	}
	return c.withTMDB(ctx, q, tmdbID)
}

// withTMDB lists the items with this TMDB id. Jellyfin can't look for an id
// (it ignores AnyProviderIdEquals, which is Emby's), so this goes through all
// of them.
func (c *Client) withTMDB(ctx context.Context, q url.Values, tmdbID int64) ([]Item, error) {
	q.Set("HasTmdbId", "true")
	items, err := c.items(ctx, q)
	return slices.DeleteFunc(items, func(i Item) bool { return i.Provider("Tmdb") != fmt.Sprint(tmdbID) }), err
}

// EpisodesOf lists the episodes of a series that have a file.
func (c *Client) EpisodesOf(ctx context.Context, seriesID string) ([]Item, error) {
	return c.items(ctx, url.Values{"ParentId": {seriesID}, "IncludeItemTypes": {"Episode"}, "Fields": {"Path,MediaSources"}, "IsMissing": {"false"}})
}

// Watched lists the movies and episodes a user finished or stopped halfway.
func (c *Client) Watched(ctx context.Context, userID string) ([]Item, error) {
	var out []Item
	for _, filter := range []string{"IsPlayed", "IsResumable"} {
		items, err := c.items(ctx, url.Values{"userId": {userID}, "IncludeItemTypes": {"Movie,Episode"}, "Filters": {filter}, "enableUserData": {"true"}})
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			// Something finished before and started again is in both lists.
			if filter == "IsResumable" {
				it.UserData.Played = false
			}
			out = append(out, it)
		}
	}
	return out, nil
}

func (c *Client) items(ctx context.Context, q url.Values) ([]Item, error) {
	var out []Item
	const pageSize = 1000
	q.Set("Recursive", "true")
	q.Set("Limit", fmt.Sprint(pageSize))
	for start := 0; ; start += pageSize {
		var resp struct {
			Items            []Item `json:"Items"`
			TotalRecordCount int    `json:"TotalRecordCount"`
		}
		q.Set("StartIndex", fmt.Sprint(start))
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
	items, err := c.withTMDB(ctx, url.Values{"IncludeItemTypes": {itemType}, "Fields": {"ProviderIds"}}, tmdbID)
	if err != nil || len(items) == 0 {
		return "", err
	}
	return items[0].ID, nil
}

// User is a Jellyfin account as returned by a sign-in.
type User struct {
	ID    string
	Name  string
	Admin bool
}

// ErrBadLogin means Jellyfin rejected the user name or password.
var ErrBadLogin = errors.New("wrong user name or password")

// signInClient names seer to Jellyfin while somebody signs in. Jellyfin shows
// it to the person who enters a Quick Connect code.
const signInClient = `MediaBrowser Client="seer", Device="seer", DeviceId="seer-login", Version="0.1"`

// Authenticate checks a user's Jellyfin credentials and returns the user.
func (c *Client) Authenticate(ctx context.Context, username, password string) (User, error) {
	return c.authenticate(ctx, "/Users/AuthenticateByName", map[string]string{"Username": username, "Pw": password})
}

// authenticate signs in with what a person gave. The access token Jellyfin
// hands out is revoked right away; seer keeps its own session.
func (c *Client) authenticate(ctx context.Context, path string, with map[string]string) (User, error) {
	if c.BaseURL == "" {
		return User{}, errors.New("jellyfin is not configured")
	}
	var out struct {
		User struct {
			ID     string `json:"Id"`
			Name   string `json:"Name"`
			Policy struct {
				IsAdministrator bool `json:"IsAdministrator"`
				IsDisabled      bool `json:"IsDisabled"`
			} `json:"Policy"`
		} `json:"User"`
		AccessToken string `json:"AccessToken"`
	}
	status, err := c.signInCall(ctx, http.MethodPost, path, with, &out)
	if err != nil {
		return User{}, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return User{}, ErrBadLogin
	}
	if status/100 != 2 {
		return User{}, fmt.Errorf("jellyfin login: HTTP %d", status)
	}
	if out.AccessToken != "" {
		lo, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/Sessions/Logout", nil)
		lo.Header.Set("Authorization", signInClient+`, Token="`+out.AccessToken+`"`)
		if r, err := c.HTTP.Do(lo); err == nil {
			r.Body.Close()
		}
	}
	if out.User.Policy.IsDisabled {
		return User{}, ErrBadLogin
	}
	return User{ID: out.User.ID, Name: out.User.Name, Admin: out.User.Policy.IsAdministrator}, nil
}

// signInCall calls Jellyfin without the API key, and reads out when it said yes.
func (c *Client) signInCall(ctx context.Context, method, path string, in, out any) (int, error) {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", signInClient)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return resp.StatusCode, nil
	}
	return resp.StatusCode, json.NewDecoder(resp.Body).Decode(out)
}

// Users lists all Jellyfin accounts (needs an admin API key).
func (c *Client) Users(ctx context.Context) ([]User, []bool, error) {
	var raw []struct {
		ID     string `json:"Id"`
		Name   string `json:"Name"`
		Policy struct {
			IsAdministrator bool `json:"IsAdministrator"`
			IsDisabled      bool `json:"IsDisabled"`
		} `json:"Policy"`
	}
	if err := c.req(ctx, http.MethodGet, "/Users", nil, &raw); err != nil {
		return nil, nil, err
	}
	users := make([]User, len(raw))
	disabled := make([]bool, len(raw))
	for i, r := range raw {
		users[i] = User{ID: r.ID, Name: r.Name, Admin: r.Policy.IsAdministrator}
		disabled[i] = r.Policy.IsDisabled
	}
	return users, disabled, nil
}

// Library is a Jellyfin library with its folders.
type Library struct {
	Name      string   `json:"Name"`
	Type      string   `json:"CollectionType"`
	Locations []string `json:"Locations"`
}

// Libraries lists Jellyfin's libraries and their folders.
func (c *Client) Libraries(ctx context.Context) ([]Library, error) {
	var out []Library
	err := c.req(ctx, http.MethodGet, "/Library/VirtualFolders", nil, &out)
	return out, err
}
