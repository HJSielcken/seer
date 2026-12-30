package play

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/cast"
)

// seer has a player of its own for the TV (web/tv), next to Google's. It draws
// the subtitles as the web player does, and shows a button to skip the intro
// and the next episode while the credits run. It is one page for every seer, on
// GitHub Pages (.github/workflows/cast.yml), registered with Google under one app ID.

// CastApp is that app ID. The build of the image fills it in, from the variable
// CAST_APP_ID in GitHub. Without it a TV gets Google's player.
var CastApp string

var appID = regexp.MustCompile(`^[0-9A-F]{8}$`)

// ownApp is the app ID of seer's own player, or "". The page is on https, so a TV
// may refuse to let it open seer's plain address in the same network. It then
// needs a public URL with https (reachable in web/tv/tv.jsx).
func (p *Player) ownApp() string {
	if id := strings.ToUpper(strings.TrimSpace(p.castApp)); appID.MatchString(id) && id != cast.GooglePlayer && strings.HasPrefix(p.Settings().Notify.SeerURL, "https://") {
		return id
	}
	return ""
}

// tryAgain is how long a TV that can't open seer's own player gets Google's.
const tryAgain = 5 * time.Minute

// launch starts seer's own player, or Google's when there is none or the TV
// can't open it.
func (c *casting) launch(ctx context.Context) (*cast.Conn, error) {
	try := func(app string) (*cast.Conn, error) {
		conn, err := c.dial(ctx)
		if err != nil {
			return nil, err
		}
		if err := conn.Launch(ctx, app); err != nil {
			conn.Close()
			return nil, err
		}
		return conn, nil
	}
	p, app := c.p, c.p.ownApp()
	key := c.tv.ID + app
	p.mu.Lock()
	failed := p.noOwn[key]
	p.mu.Unlock()
	if app != "" && time.Since(failed) > tryAgain {
		conn, err := try(app)
		if err == nil {
			return conn, nil
		}
		p.Log.Warn("the TV can't open seer's own player, so it gets Google's", "tv", c.tv.Name, "app", app, "err", err)
		p.mu.Lock()
		p.noOwn[key] = time.Now()
		p.mu.Unlock()
	}
	return try(cast.GooglePlayer)
}

// ownVideo is what seer's own player gets with a video, besides what Google's does.
type ownVideo struct {
	MediaID   int64   `json:"mediaId"`
	Season    int     `json:"season"`
	Episode   int     `json:"episode"`
	File      int64   `json:"file,omitempty"`
	Stream    string  `json:"stream,omitempty"`
	Subtitles []Track `json:"subtitles"`
	Subtitle  int     `json:"subtitle"`
	Style     Style   `json:"style"`
	Bars      Bars    `json:"bars"`
	Skips     []Skip  `json:"skips"`
	Next      *Next   `json:"next"`
	// The rest is for its menus, which are those of the player in the web app.
	Audio       int      `json:"audio"`
	AudioTracks []Track  `json:"audioTracks"`
	Quality     string   `json:"quality"`
	Qualities   []string `json:"qualities"`
	Converts    string   `json:"converts"`
	Resolution  string   `json:"resolution"`
	HDR         bool     `json:"hdr"`
	Width       int      `json:"width"`
	Height      int      `json:"height"`
	On          string   `json:"on"`
	Details     Details  `json:"details"`
	// Backdrop is the address of the picture to show while the video loads.
	Backdrop string `json:"backdrop,omitempty"`
	// Public is seer's public URL, for when the TV can't open the address of the video.
	Public string `json:"public,omitempty"`
	// ByPage has the page on an LG TV put the pieces together itself, for when
	// LG's own player could not play them.
	ByPage bool `json:"byPage,omitempty"`
}

func (s *session) own() ownVideo {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := ownVideo{MediaID: s.MediaID, Season: s.Season, Episode: s.Episode, File: s.File, Stream: s.Stream, Subtitles: s.Subtitles, Subtitle: s.Subtitle, Style: s.Style, Bars: s.Bars, Skips: s.Skips, Next: s.Next,
		Audio: s.Audio, AudioTracks: s.AudioTracks, Quality: s.Quality, Qualities: s.Qualities, Converts: s.Converts,
		Resolution: s.Resolution, HDR: s.HDR, Width: s.Width, Height: s.Height, On: s.On, Details: s.Details}
	if s.Backdrop != "" {
		v.Backdrop = "https://image.tmdb.org/t/p/w1280" + s.Backdrop
	}
	return v
}

// show has seer's own player draw the subtitle as it should be now.
func (s *session) show(ctx context.Context, conn screen) error {
	v := s.own()
	return conn.Say(ctx, map[string]any{"type": "SHOW", "subtitles": v.Subtitles, "subtitle": v.Subtitle, "style": v.Style})
}

// fromTV are the buttons of seer's own player that seer has to do something for.
// It pauses and jumps by itself.
var fromTV = []string{"tracks", "style", "delay", "subtitles", "torrent", "stop"}

// said takes in what seer's own player says: to go on with the next episode, that
// somebody doesn't want that yet, or what they chose with the remote of the TV.
func (c *casting) said(b json.RawMessage) {
	var m struct {
		Type    string `json:"type"`
		Content string `json:"content"`
		Action  string `json:"action"`
		Control
		// How far the TV is off, see Times.
		Times
		Says  float64 `json:"says"`
		What  string  `json:"what"`
		Shift float64 `json:"shift"`
	}
	if json.Unmarshal(b, &m) != nil {
		return
	}
	if m.Type == "KEY" { // the first time for each, to find out what a TV passes on
		c.p.Log.Info("a button of the TV's remote", "tv", c.tv.Name, "key", fmt.Sprintf("%.40q", m.Key))
		return
	}
	if m.Type == "SHIFT" {
		c.p.Log.Info("where the video on the TV really is", "tv", c.tv.Name, "piece", fmt.Sprintf("%.40q", m.Piece), "says", m.Says, "planned", m.Planned, "real", m.Real, "shift", m.Shift)
		return
	}
	if m.Type == "HAPPENED" {
		title := ""
		if s := c.current(); s != nil {
			title = s.Title
		}
		c.p.happened(c.tv.Name, title, m.What)
		return
	}
	c.mu.Lock()
	s, loading := c.s, c.loading
	this := s != nil && s.URL == m.Content
	if this && m.Type == "DO" && (!loading || m.Action == "stop") && slices.Contains(fromTV, m.Action) {
		c.mu.Unlock()
		// Not here: this is where the answers of the TV come in.
		go func() {
			if err := c.control(context.Background(), m.Action, m.Control); err != nil {
				c.p.Log.Warn("a button on the TV failed", "tv", c.tv.Name, "button", m.Action, "err", err)
				if conn, _ := c.link(); conn != nil && m.Action == "torrent" { // they wait for it
					_ = conn.Say(context.Background(), map[string]any{"type": "REFUSED", "error": err.Error()})
				}
			}
		}()
		return
	}
	ok := this && !loading && s.Next != nil
	if ok && m.Type == "STAYED" {
		c.stayed = s.ID
	}
	c.mu.Unlock()
	if ok && m.Type == "NEXT" {
		go c.goOn(context.Background())
	}
}

// happened logs a pause or a stop on a TV with what the page there knows of it
// (web/src/stuck.js), as nothing else tells why a video stands still.
func (p *Player) happened(tv, title, what string) {
	p.Log.Info("the video on the TV", "tv", tv, "title", title, "what", fmt.Sprintf("%.200q", what))
}

// goOn starts the next episode before this one is over.
func (c *casting) goOn(ctx context.Context) {
	conn, s := c.link()
	c.p.at(ctx, s, position(conn.Status()), true, true)
	c.toNext()
}

// counting tells whether the TV counts down to the next episode. The caller has c.mu.
func (c *casting) counting(position float64) bool {
	if c.conn == nil || !c.conn.Own() || c.s == nil || c.s.Next == nil || c.stayed == c.s.ID {
		return false
	}
	for _, x := range c.s.Skips {
		if x.Last && position >= x.Start && position < x.End-1 {
			return true
		}
	}
	return false
}
