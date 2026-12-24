package cast

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"time"
)

// GooglePlayer is Google's own player for videos. It needs no registration.
const GooglePlayer = "CC1AD845"

// nsSeer is how seer and its own player on the TV talk (web/tv).
const nsSeer = "urn:x-cast:nl.sielcken.seer"

const (
	pingEvery  = 5 * time.Second
	silentFor  = 20 * time.Second // then the connection is gone
	launchTime = 30 * time.Second // a TV that is off takes a while
	ownTime    = 20 * time.Second // to load the page of seer's own player as well
	answerTime = 30 * time.Second
)

// ErrLoad means that the Chromecast didn't play what it was sent.
var ErrLoad = errors.New("the TV could not play the video")

// ErrGone means that seer's player no longer runs on the Chromecast.
var ErrGone = errors.New("something else is on the TV now")

// Status is what a Chromecast is doing.
type Status struct {
	// Player is what the video does: IDLE, LOADING, BUFFERING, PLAYING or PAUSED.
	Player string
	// Ended is why it is IDLE: FINISHED, ERROR, CANCELLED or INTERRUPTED.
	Ended    string
	Position float64 // seconds
	At       time.Time
	Content  string // the address of what plays
	Volume   float64
	Muted    bool
	Fixed    bool // the TV says that its volume can't change
}

// Conn is a connection to the player on a Chromecast.
type Conn struct {
	// Changed is called after every change, not at the same time as another.
	changed func(Status)
	said    func(json.RawMessage)

	tls  net.Conn
	send sync.Mutex

	mu        sync.Mutex
	request   int
	waiting   map[int]chan answer
	apps      []string // the players it looks for
	app       string   // the one that runs
	transport string   // of the app
	session   string
	media     int
	status    Status
	receiver  chan struct{} // closed and made again with every receiver status
	err       error
	done      chan struct{}
}

type answer struct {
	Type string
	Data []byte
}

// Dial connects to a Chromecast. changed hears about everything that happens
// there, also when somebody uses the remote. said hears what seer's own player
// says, see Say.
func Dial(ctx context.Context, address string, changed func(Status), said func(json.RawMessage)) (*Conn, error) {
	// A Chromecast's certificate is signed by nobody a server knows.
	d := tls.Dialer{NetDialer: &net.Dialer{Timeout: 8 * time.Second}, Config: &tls.Config{InsecureSkipVerify: true}} //nolint:gosec
	raw, err := d.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	c := &Conn{changed: changed, said: said, tls: raw, waiting: map[int]chan answer{}, receiver: make(chan struct{}), done: make(chan struct{})}
	c.status.Player = "IDLE"
	go c.listen()
	go c.ping()
	if err := c.write(nsConnection, "receiver-0", map[string]any{"type": "CONNECT"}); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// Close lets go of the Chromecast. What plays there goes on.
func (c *Conn) Close() { c.end(net.ErrClosed) }

// Done is closed once the connection is over; Err says why.
func (c *Conn) Done() <-chan struct{} { return c.done }

func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

func (c *Conn) end(err error) {
	c.mu.Lock()
	first := c.err == nil
	if first {
		c.err = err
		close(c.done)
	}
	c.mu.Unlock()
	if first {
		c.tls.Close()
	}
}

func (c *Conn) write(ns, to string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.send.Lock()
	defer c.send.Unlock()
	_ = c.tls.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err = c.tls.Write(message{"sender-seer", to, ns, string(b)}.encode())
	return err
}

func (c *Conn) ping() {
	t := time.NewTicker(pingEvery)
	defer t.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-t.C:
			if err := c.write(nsHeartbeat, "receiver-0", map[string]any{"type": "PING"}); err != nil {
				c.end(err)
			}
		}
	}
}

func (c *Conn) listen() {
	for {
		_ = c.tls.SetReadDeadline(time.Now().Add(silentFor))
		m, err := read(c.tls)
		if err != nil {
			c.end(err)
			return
		}
		var head struct {
			Type      string `json:"type"`
			RequestID int    `json:"requestId"`
		}
		if json.Unmarshal([]byte(m.payload), &head) != nil {
			continue
		}
		switch {
		case head.Type == "PING":
			_ = c.write(nsHeartbeat, m.source, map[string]any{"type": "PONG"})
		case head.Type == "CLOSE" && c.isApp(m.source):
			c.end(ErrGone)
		case head.Type == "RECEIVER_STATUS":
			c.receiverStatus([]byte(m.payload))
		case head.Type == "MEDIA_STATUS":
			c.mediaStatus([]byte(m.payload))
		case m.namespace == nsSeer && c.isApp(m.source):
			c.said(json.RawMessage(m.payload))
		}
		if head.RequestID != 0 {
			c.mu.Lock()
			if ch := c.waiting[head.RequestID]; ch != nil {
				delete(c.waiting, head.RequestID)
				ch <- answer{head.Type, []byte(m.payload)}
			}
			c.mu.Unlock()
		}
	}
}

func (c *Conn) isApp(source string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.transport != "" && c.transport == source
}

type receiverStatus struct {
	Status struct {
		Applications []struct {
			AppID      string `json:"appId"`
			SessionID  string `json:"sessionId"`
			Transport  string `json:"transportId"`
			Namespaces []struct {
				Name string `json:"name"`
			} `json:"namespaces"`
		} `json:"applications"`
		Volume struct {
			Level   *float64 `json:"level"`
			Muted   *bool    `json:"muted"`
			Control string   `json:"controlType"`
		} `json:"volume"`
	} `json:"status"`
}

func (c *Conn) receiverStatus(b []byte) {
	var r receiverStatus
	if json.Unmarshal(b, &r) != nil {
		return
	}
	c.mu.Lock()
	had := c.session
	session, transport, app := "", "", ""
	for _, a := range r.Status.Applications {
		for _, ns := range a.Namespaces {
			if slices.Contains(c.apps, a.AppID) && ns.Name == nsMedia {
				session, transport, app = a.SessionID, a.Transport, a.AppID
			}
		}
	}
	if had == "" {
		c.session, c.transport, c.app = session, transport, app
	}
	if v := r.Status.Volume.Level; v != nil {
		c.status.Volume = *v
	}
	if v := r.Status.Volume.Muted; v != nil {
		c.status.Muted = *v
	}
	if v := r.Status.Volume.Control; v != "" {
		c.status.Fixed = strings.EqualFold(v, "fixed")
	}
	st := c.status
	close(c.receiver)
	c.receiver = make(chan struct{})
	c.mu.Unlock()
	if had != "" && session != had {
		c.end(ErrGone)
		return
	}
	c.changed(st)
}

func (c *Conn) mediaStatus(b []byte) {
	var m struct {
		Status []struct {
			ID       int      `json:"mediaSessionId"`
			Player   string   `json:"playerState"`
			Idle     string   `json:"idleReason"`
			Position *float64 `json:"currentTime"`
			Media    *struct {
				ContentID string `json:"contentId"`
			} `json:"media"`
			Extended *struct {
				Player string `json:"playerState"`
			} `json:"extendedStatus"`
		} `json:"status"`
	}
	if json.Unmarshal(b, &m) != nil || len(m.Status) == 0 {
		return
	}
	s := m.Status[0]
	c.mu.Lock()
	// The end of what played before a LOAD can come after the new one began.
	if s.ID < c.media {
		c.mu.Unlock()
		return
	}
	c.media = s.ID
	st := &c.status
	st.Player, st.Ended, st.At = s.Player, s.Idle, time.Now()
	if s.Player == "IDLE" && s.Extended != nil && s.Extended.Player == "LOADING" {
		st.Player, st.Ended = "LOADING", ""
	}
	if s.Position != nil {
		st.Position = *s.Position
	}
	if s.Media != nil {
		st.Content = s.Media.ContentID
	}
	now := *st
	c.mu.Unlock()
	c.changed(now)
}

// Status is the latest that is known.
func (c *Conn) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

// ask sends a request and waits for its answer.
func (c *Conn) ask(ctx context.Context, ns, to string, v map[string]any) (answer, error) {
	ctx, cancel := context.WithTimeout(ctx, answerTime)
	defer cancel()
	ch := make(chan answer, 1)
	c.mu.Lock()
	c.request++
	id := c.request
	c.waiting[id] = ch
	c.mu.Unlock()
	v["requestId"] = id
	defer func() { c.mu.Lock(); delete(c.waiting, id); c.mu.Unlock() }()
	if err := c.write(ns, to, v); err != nil {
		return answer{}, err
	}
	select {
	case a := <-ch:
		return a, nil
	case <-c.done:
		return answer{}, c.Err()
	case <-ctx.Done():
		return answer{}, errors.New("the TV doesn't answer")
	}
}

// App is the player that runs.
func (c *Conn) App() string { c.mu.Lock(); defer c.mu.Unlock(); return c.app }

// Own tells whether that is seer's own.
func (c *Conn) Own() bool { app := c.App(); return app != "" && app != GooglePlayer }

// Join connects to one of these players if it runs already, and reports whether
// one does.
func (c *Conn) Join(ctx context.Context, apps ...string) (bool, error) {
	c.mu.Lock()
	c.apps = apps
	c.mu.Unlock()
	if _, err := c.ask(ctx, nsReceiver, "receiver-0", map[string]any{"type": "GET_STATUS"}); err != nil {
		return false, err
	}
	c.mu.Lock()
	to := c.transport
	c.mu.Unlock()
	if to == "" {
		return false, nil
	}
	if err := c.write(nsConnection, to, map[string]any{"type": "CONNECT"}); err != nil {
		return false, err
	}
	_, err := c.ask(ctx, nsMedia, to, map[string]any{"type": "GET_STATUS"})
	return err == nil, err
}

// Launch starts a player, which turns most TVs on.
func (c *Conn) Launch(ctx context.Context, app string) error {
	wait := launchTime
	if app != GooglePlayer {
		wait += ownTime
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	c.mu.Lock()
	c.apps = []string{app}
	c.mu.Unlock()
	a, err := c.ask(ctx, nsReceiver, "receiver-0", map[string]any{"type": "LAUNCH", "appId": app})
	if err != nil {
		return err
	}
	if a.Type == "LAUNCH_ERROR" || a.Type == "INVALID_REQUEST" {
		var why struct {
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(a.Data, &why)
		return fmt.Errorf("the TV did not start the player: %s", why.Reason)
	}
	for {
		c.mu.Lock()
		to, next := c.transport, c.receiver
		c.mu.Unlock()
		if to != "" {
			return c.write(nsConnection, to, map[string]any{"type": "CONNECT"})
		}
		select {
		case <-next:
		case <-time.After(2 * time.Second):
			_ = c.write(nsReceiver, "receiver-0", map[string]any{"type": "GET_STATUS", "requestId": 0})
		case <-c.done:
			return c.Err()
		case <-ctx.Done():
			return errors.New("the player did not start on the TV")
		}
	}
}

// Load plays something. An answer that it can't is ErrLoad.
func (c *Conn) Load(ctx context.Context, v Video) error {
	msg := v.Message()
	c.mu.Lock()
	msg["sessionId"] = c.session
	to := c.transport
	c.mu.Unlock()
	a, err := c.ask(ctx, nsMedia, to, msg)
	if err != nil {
		return err
	}
	switch a.Type {
	case "LOAD_FAILED", "LOAD_CANCELLED", "INVALID_REQUEST", "INVALID_PLAYER_STATE", "ERROR":
		return fmt.Errorf("%w (%s)", ErrLoad, a.Type)
	}
	return nil
}

// media sends a command for what plays.
func (c *Conn) command(ctx context.Context, kind string, more map[string]any) error {
	c.mu.Lock()
	to, id := c.transport, c.media
	c.mu.Unlock()
	if to == "" || id == 0 {
		return ErrGone
	}
	msg := map[string]any{"type": kind, "mediaSessionId": id}
	for k, v := range more {
		msg[k] = v
	}
	a, err := c.ask(ctx, nsMedia, to, msg)
	if err == nil && (a.Type == "INVALID_REQUEST" || a.Type == "INVALID_PLAYER_STATE") {
		return fmt.Errorf("the TV did not do that (%s)", a.Type)
	}
	return err
}

func (c *Conn) Play(ctx context.Context) error  { return c.command(ctx, "PLAY", nil) }
func (c *Conn) Pause(ctx context.Context) error { return c.command(ctx, "PAUSE", nil) }

func (c *Conn) Seek(ctx context.Context, seconds float64) error {
	return c.command(ctx, "SEEK", map[string]any{"currentTime": seconds})
}

// Refresh asks where the video is. A Chromecast only says so by itself when
// something changes.
func (c *Conn) Refresh(ctx context.Context) error {
	c.mu.Lock()
	to := c.transport
	c.mu.Unlock()
	if to == "" {
		return ErrGone
	}
	_, err := c.ask(ctx, nsMedia, to, map[string]any{"type": "GET_STATUS"})
	return err
}

// Tracks turns on a subtitle track (0 is none) in a style.
func (c *Conn) Tracks(ctx context.Context, track int, style map[string]any) error {
	return c.command(ctx, "EDIT_TRACKS_INFO", TracksMessage(track, style))
}

// Say tells seer's own player something. It gives no answer.
func (c *Conn) Say(_ context.Context, v map[string]any) error {
	c.mu.Lock()
	to := c.transport
	c.mu.Unlock()
	if to == "" {
		return ErrGone
	}
	return c.write(nsSeer, to, v)
}

// TracksMessage is what tells the player to turn on a subtitle track.
func TracksMessage(track int, style map[string]any) map[string]any {
	ids := []int{}
	if track > 0 {
		ids = append(ids, track)
	}
	return map[string]any{"type": "EDIT_TRACKS_INFO", "activeTrackIds": ids, "textTrackStyle": style}
}

// Volume is 0 to 1.
func (c *Conn) Volume(ctx context.Context, level float64) error {
	_, err := c.ask(ctx, nsReceiver, "receiver-0", map[string]any{"type": "SET_VOLUME", "volume": map[string]any{"level": min(max(level, 0), 1)}})
	return err
}

// Mute turns the sound off or on.
func (c *Conn) Mute(ctx context.Context, on bool) error {
	_, err := c.ask(ctx, nsReceiver, "receiver-0", map[string]any{"type": "SET_VOLUME", "volume": map[string]any{"muted": on}})
	return err
}

// Stop ends the player on the TV.
func (c *Conn) Stop(ctx context.Context) error {
	c.mu.Lock()
	id := c.session
	c.mu.Unlock()
	if id == "" {
		return nil
	}
	err := c.write(nsReceiver, "receiver-0", map[string]any{"type": "STOP", "sessionId": id, "requestId": 0})
	// The answer is that the player is gone.
	select {
	case <-c.done:
	case <-time.After(3 * time.Second):
	case <-ctx.Done():
	}
	return err
}

// Video is something to play.
type Video struct {
	URL      string
	Type     string // its content type
	Title    string
	Subtitle string // the line below it
	Image    string
	Start    float64 // seconds
	Duration float64
	Paused   bool
	Tracks   []Track
	Active   int // the track that is on, 0 for none
	Style    map[string]any
	Own      any // what seer's own player gets besides
}

// Track is a subtitle the TV can show.
type Track struct {
	ID       int
	URL      string
	Name     string
	Language string
}

// Message is what tells the player to play it.
func (v Video) Message() map[string]any {
	meta := map[string]any{"metadataType": 0, "title": v.Title}
	if v.Subtitle != "" {
		meta["subtitle"] = v.Subtitle
	}
	if v.Image != "" {
		meta["images"] = []map[string]any{{"url": v.Image}}
	}
	media := map[string]any{"contentId": v.URL, "contentUrl": v.URL, "contentType": v.Type, "streamType": "BUFFERED", "metadata": meta}
	if v.Duration > 0 {
		media["duration"] = v.Duration
	}
	if v.Type == HLS {
		media["hlsSegmentFormat"], media["hlsVideoSegmentFormat"] = "fmp4", "fmp4"
	}
	if v.Own != nil {
		media["customData"] = v.Own
	}
	active := []int{}
	if len(v.Tracks) > 0 {
		tracks := []map[string]any{}
		for _, t := range v.Tracks {
			tracks = append(tracks, map[string]any{"trackId": t.ID, "type": "TEXT", "subtype": "SUBTITLES", "trackContentId": t.URL,
				"trackContentType": "text/vtt", "name": t.Name, "language": t.Language})
		}
		media["tracks"], media["textTrackStyle"] = tracks, v.Style
		if v.Active > 0 {
			active = append(active, v.Active)
		}
	}
	return map[string]any{"type": "LOAD", "autoplay": !v.Paused, "currentTime": v.Start, "activeTrackIds": active, "media": media}
}

// HLS is the content type of a video in pieces.
const HLS = "application/x-mpegURL"
