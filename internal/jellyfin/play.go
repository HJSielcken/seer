package jellyfin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Ticks are Jellyfin's unit of time: ten million in a second.
const Ticks = 10_000_000

// ErrNotVisible means that the user's Jellyfin account can't see an item.
var ErrNotVisible = errors.New("your Jellyfin account can't see this title")

// Playback is Jellyfin's answer to how an item can be played.
type Playback struct {
	Sources   []Source `json:"MediaSources"`
	SessionID string   `json:"PlaySessionId"`
	Error     string   `json:"ErrorCode"`
}

// PlayRequest is what to ask PlaybackInfo.
type PlayRequest struct {
	UserID    string         `json:"UserId"`
	SourceID  string         `json:"MediaSourceId,omitempty"`
	Audio     *int           `json:"AudioStreamIndex,omitempty"`
	Subtitle  *int           `json:"SubtitleStreamIndex,omitempty"`
	MaxBits   int            `json:"MaxStreamingBitrate"`
	Profile   map[string]any `json:"DeviceProfile"`
	Direct    bool           `json:"EnableDirectPlay"`
	Remux     bool           `json:"EnableDirectStream"`
	Transcode bool           `json:"EnableTranscoding"`
}

// PlaybackInfo asks how to play an item on what the profile describes. device
// tells apart what plays at the same time.
func (c *Client) PlaybackInfo(ctx context.Context, device, itemID string, r PlayRequest) (Playback, error) {
	var out Playback
	r.Direct, r.Remux, r.Transcode = true, true, true
	err := c.as(device).reqBody(ctx, http.MethodPost, "/Items/"+url.PathEscape(itemID)+"/PlaybackInfo", nil, r, &out)
	if IsNotFound(err) {
		return out, ErrNotVisible
	}
	if err == nil && (out.Error != "" || len(out.Sources) == 0) {
		err = fmt.Errorf("Jellyfin can't play this file (%s)", out.Error)
	}
	return out, err
}

// as is the client with a device id of its own.
func (c *Client) as(device string) *Client {
	d := *c
	d.device = device
	return &d
}

func (c *Client) authorization() string {
	device := c.device
	if device == "" {
		device = "seer"
	}
	return fmt.Sprintf(`MediaBrowser Client="seer", Device="seer", DeviceId="%s", Version="0.1", Token="%s"`, device, c.APIKey)
}

// Open gets a part of a video or subtitle. The caller closes the body. There
// is no time limit on reading it, only on the start of the answer.
func (c *Client) Open(ctx context.Context, device, path string, header http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("Authorization", c.as(device).authorization())
	return streams.Do(req)
}

// streams has no time limit for the whole answer. Starting to convert, or
// taking subtitles out of a large file, can take Jellyfin a while.
var streams = &http.Client{Transport: func() http.RoundTripper {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 3 * time.Minute
	t.MaxIdleConnsPerHost = 16
	return t
}()}

// WithoutKey takes the API key out of an address from Jellyfin, which puts it
// in every one. It gives nothing for an address outside Jellyfin.
func WithoutKey(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.IsAbs() || u.Host != "" {
		return ""
	}
	parts := strings.Split(u.RawQuery, "&")
	keep := parts[:0]
	for _, p := range parts {
		name, _, _ := strings.Cut(p, "=")
		if name = strings.ToLower(name); name != "apikey" && name != "api_key" && p != "" {
			keep = append(keep, p)
		}
	}
	u.RawQuery = strings.Join(keep, "&")
	return u.String()
}

// StopEncoding ends a conversion and removes what it made.
// Segment is a part of an item, such as its intro. Type is Intro, Outro, Recap,
// Preview, Commercial or Unknown.
type Segment struct {
	Type  string `json:"Type"`
	Start int64  `json:"StartTicks"`
	End   int64  `json:"EndTicks"`
}

// Segments are the parts Jellyfin knows of an item. It finds none by itself: a
// plugin does that. Before version 10.10 it had none.
func (c *Client) Segments(ctx context.Context, itemID string) ([]Segment, error) {
	var out struct{ Items []Segment }
	err := c.req(ctx, http.MethodGet, "/MediaSegments/"+url.PathEscape(itemID), nil, &out)
	if IsNotFound(err) {
		return nil, nil
	}
	return out.Items, err
}

func (c *Client) StopEncoding(ctx context.Context, device, session string) error {
	return c.as(device).req(ctx, http.MethodDelete, "/Videos/ActiveEncodings", url.Values{"deviceId": {device}, "playSessionId": {session}}, nil)
}

// PlayItems are items with how far a user is in them.
func (c *Client) PlayItems(ctx context.Context, userID string, q url.Values) ([]Item, error) {
	q.Set("userId", userID)
	q.Set("enableUserData", "true")
	return c.items(ctx, q)
}

// Continue is what a user is halfway in and the next episode of the series they
// follow, together with what they watched last first. The date of a next episode is that of
// the last one they watched.
func (c *Client) Continue(ctx context.Context, userID string) ([]Item, error) {
	var resume, next, seen struct {
		Items []Item `json:"Items"`
	}
	if err := c.req(ctx, http.MethodGet, "/UserItems/Resume", url.Values{"userId": {userID}, "mediaTypes": {"Video"}, "limit": {"24"}, "enableUserData": {"true"}, "fields": {"Path"}}, &resume); err != nil {
		return nil, err
	}
	if err := c.req(ctx, http.MethodGet, "/Shows/NextUp", url.Values{"userId": {userID}, "limit": {"24"}, "enableResumable": {"false"}, "enableUserData": {"true"}, "fields": {"Path"}}, &next); err != nil {
		return resume.Items, err
	}
	// Nobody watched a next episode yet, so it counts from the last one they
	// did watch of its series.
	err := c.req(ctx, http.MethodGet, "/Items", url.Values{"userId": {userID}, "Recursive": {"true"}, "IncludeItemTypes": {"Episode"}, "Filters": {"IsPlayed"},
		"SortBy": {"DatePlayed"}, "SortOrder": {"Descending"}, "Limit": {"300"}, "enableUserData": {"true"}, "enableImages": {"false"}, "enableTotalRecordCount": {"false"}}, &seen)
	return lastFirst(resume.Items, next.Items, seen.Items), err
}

// lastFirst puts what is halfway and the next episodes in one list. What has no
// date comes last, in the order Jellyfin gave it.
func lastFirst(resume, next, seen []Item) []Item {
	watched := map[string]time.Time{}
	for _, it := range seen {
		if at := it.UserData.LastPlayedDate.Time; at.After(watched[it.SeriesID]) {
			watched[it.SeriesID] = at
		}
	}
	type dated struct {
		Item
		at time.Time
	}
	var all []dated
	for _, it := range resume {
		all = append(all, dated{it, it.UserData.LastPlayedDate.Time})
	}
	for _, it := range next {
		it.UserData.LastPlayedDate.Time = watched[it.SeriesID]
		all = append(all, dated{it, watched[it.SeriesID]})
	}
	slices.SortStableFunc(all, func(a, b dated) int { return b.at.Compare(a.at) })
	out := make([]Item, len(all))
	for i, x := range all {
		out[i] = x.Item
	}
	return out
}

// SetPosition remembers how far a user is in an item.
func (c *Client) SetPosition(ctx context.Context, userID, itemID string, seconds float64) error {
	return c.reqBody(ctx, http.MethodPost, "/UserItems/"+url.PathEscape(itemID)+"/UserData", url.Values{"userId": {userID}},
		map[string]any{"PlaybackPositionTicks": int64(seconds * Ticks), "LastPlayedDate": time.Now().UTC().Format(time.RFC3339)}, nil)
}

// SetUnplayed marks an item, or everything in it, as not watched. That also
// forgets where the user was.
func (c *Client) SetUnplayed(ctx context.Context, userID, itemID string) error {
	return c.req(ctx, http.MethodDelete, "/UserPlayedItems/"+url.PathEscape(itemID), url.Values{"userId": {userID}}, nil)
}

// SetPlayed marks an item, or everything in it, as watched.
func (c *Client) SetPlayed(ctx context.Context, userID, itemID string) error {
	return c.req(ctx, http.MethodPost, "/UserPlayedItems/"+url.PathEscape(itemID), url.Values{"userId": {userID}}, nil)
}

// Favorites are the movies and series a user marked as a favorite.
func (c *Client) Favorites(ctx context.Context, userID string) ([]Item, error) {
	return c.items(ctx, url.Values{"userId": {userID}, "IncludeItemTypes": {"Movie,Series"}, "Filters": {"IsFavorite"}, "Fields": {"ProviderIds"}})
}

// SetFavorite marks an item as a favorite of a user, or takes that back.
func (c *Client) SetFavorite(ctx context.Context, userID, itemID string, on bool) error {
	method := http.MethodPost
	if !on {
		method = http.MethodDelete
	}
	return c.req(ctx, method, "/UserFavoriteItems/"+url.PathEscape(itemID), url.Values{"userId": {userID}}, nil)
}
