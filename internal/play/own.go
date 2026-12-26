package play

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/cast"
)

// seer has a player of its own for the TV (web/tv), next to Google's. It draws
// the subtitles as the web player does, and shows a button to skip the intro
// and the next episode while the credits run. Google only starts it on a TV when
// somebody registered it with them, so there is only one with an app ID in the
// settings or in SEER_CAST_APP.

var appID = regexp.MustCompile(`^[0-9A-F]{8}$`)

// ownApp is the app ID of seer's own player, or "".
func (p *Player) ownApp() string {
	if id := strings.ToUpper(strings.TrimSpace(cmp.Or(p.Settings().Play.CastApp, os.Getenv("SEER_CAST_APP")))); appID.MatchString(id) && id != cast.GooglePlayer {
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
	Subtitles []Track `json:"subtitles"`
	Subtitle  int     `json:"subtitle"`
	Style     Style   `json:"style"`
	Bars      Bars    `json:"bars"`
	Skips     []Skip  `json:"skips"`
	Next      *Next   `json:"next"`
	// Backdrop is the address of the picture to show while the video loads.
	Backdrop string `json:"backdrop,omitempty"`
}

func (s *session) own() ownVideo {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := ownVideo{Subtitles: s.Subtitles, Subtitle: s.Subtitle, Style: s.Style, Bars: s.Bars, Skips: s.Skips, Next: s.Next}
	if s.Backdrop != "" {
		v.Backdrop = "https://image.tmdb.org/t/p/w1280" + s.Backdrop
	}
	return v
}

// show has seer's own player draw the subtitle as it should be now.
func (s *session) show(ctx context.Context, conn screen) error {
	v := s.own()
	t, _ := byIndex(v.Subtitles, v.Subtitle)
	return conn.Say(ctx, map[string]any{"type": "SHOW", "subtitles": v.Subtitles, "subtitle": v.Subtitle, "delay": t.Delay, "style": v.Style})
}

// said takes in what seer's own player says: to go on with the next episode, or
// that somebody doesn't want that yet.
func (c *casting) said(b json.RawMessage) {
	var m struct {
		Type    string `json:"type"`
		Content string `json:"content"`
	}
	if json.Unmarshal(b, &m) != nil {
		return
	}
	c.mu.Lock()
	s, loading := c.s, c.loading
	ok := s != nil && !loading && s.URL == m.Content && s.Next != nil
	if ok && m.Type == "STAYED" {
		c.stayed = s.ID
	}
	c.mu.Unlock()
	if ok && m.Type == "NEXT" {
		go c.goOn(context.Background())
	}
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
