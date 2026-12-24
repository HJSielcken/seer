package jellyfin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Ticks are Jellyfin's unit of time: ten million in a second.
const Ticks = 10_000_000

// ErrNotVisible means that the user's Jellyfin account can't see an item.
var ErrNotVisible = errors.New("your Jellyfin account can't see this title")

// Stream is a picture, sound or subtitle track in a file.
type Stream struct {
	Index          int     `json:"Index"`
	Type           string  `json:"Type"` // Video, Audio or Subtitle
	Codec          string  `json:"Codec"`
	Profile        string  `json:"Profile"`
	BitRate        int64   `json:"BitRate"`
	Language       string  `json:"Language"`
	Title          string  `json:"Title"`
	DisplayTitle   string  `json:"DisplayTitle"`
	Channels       int     `json:"Channels"`
	Width          int     `json:"Width"`
	Height         int     `json:"Height"`
	AspectRatio    string  `json:"AspectRatio"`
	VideoRangeType string  `json:"VideoRangeType"`
	Forced         bool    `json:"IsForced"`
	HI             bool    `json:"IsHearingImpaired"`
	External       bool    `json:"IsExternal"`
	Text           bool    `json:"IsTextSubtitleStream"`
	FrameRate      float64 `json:"RealFrameRate"`
}

// Source is a file of an item, with how Jellyfin wants to send it.
type Source struct {
	ID              string   `json:"Id"`
	Path            string   `json:"Path"`
	Container       string   `json:"Container"`
	Bitrate         int64    `json:"Bitrate"`
	RunTimeTicks    int64    `json:"RunTimeTicks"`
	DirectPlay      bool     `json:"SupportsDirectPlay"`
	TranscodingURL  string   `json:"TranscodingUrl"`
	Streams         []Stream `json:"MediaStreams"`
	DefaultAudio    *int     `json:"DefaultAudioStreamIndex"`
	DefaultSubtitle *int     `json:"DefaultSubtitleStreamIndex"`
}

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
func (c *Client) StopEncoding(ctx context.Context, device, session string) error {
	return c.as(device).req(ctx, http.MethodDelete, "/Videos/ActiveEncodings", url.Values{"deviceId": {device}, "playSessionId": {session}}, nil)
}

// PlayItems are items with how far a user is in them.
func (c *Client) PlayItems(ctx context.Context, userID string, q url.Values) ([]Item, error) {
	q.Set("userId", userID)
	q.Set("enableUserData", "true")
	return c.items(ctx, q)
}

// Continue is what a user is halfway in, the last one first, and then the next
// episode of the series they follow.
func (c *Client) Continue(ctx context.Context, userID string) ([]Item, error) {
	var resume, next struct {
		Items []Item `json:"Items"`
	}
	if err := c.req(ctx, http.MethodGet, "/UserItems/Resume", url.Values{"userId": {userID}, "mediaTypes": {"Video"}, "limit": {"24"}, "enableUserData": {"true"}}, &resume); err != nil {
		return nil, err
	}
	err := c.req(ctx, http.MethodGet, "/Shows/NextUp", url.Values{"userId": {userID}, "limit": {"24"}, "enableResumable": {"false"}, "enableUserData": {"true"}}, &next)
	return append(resume.Items, next.Items...), err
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
