// Package webos steers an LG TV over the network, as LG's own phone app does. seer
// opens its app on the TV with it, and changes the volume. The TV asks once whether
// that is allowed, and gives a key for the next times.
package webos

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Port is where the TV listens.
const Port = "3001"

const (
	dialTime   = 4 * time.Second
	answerTime = 10 * time.Second
	promptTime = 125 * time.Second // the TV itself gives up after 120
	pingEvery  = 30 * time.Second
	maxMessage = 1 << 20
)

var (
	// ErrRefused is when somebody chose No on the TV.
	ErrRefused = errors.New("the TV doesn't allow seer to open its app")
	errClosed  = errors.New("the connection with the TV is closed")
	// ErrNo is what the TV answers when it doesn't do what seer asks.
	ErrNo = errors.New("the TV said")
)

// The permissions seer asks for: to open its app, turn the TV on and change the volume.
var permissions = []string{"LAUNCH", "CONTROL_POWER", "READ_POWER_STATE", "CONTROL_AUDIO"}

// Volume is how loud the TV is, from 0 to 1.
type Volume struct {
	Level float64
	Muted bool
	Fixed bool // it can't change, as with an amplifier behind the TV
}

type message struct {
	ID      string          `json:"id"`
	Type    string          `json:"type"`
	URI     string          `json:"uri,omitempty"`
	Error   string          `json:"error,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// TV is a connection with a TV that allowed it.
type TV struct {
	// Key is what the TV knows seer by, for the next connection.
	Key string

	ws     *websocket.Conn
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	last    int
	waiting map[string]chan message
	volume  *Volume
	changed func()
}

// Dial connects with the TV at an address ("host:port"). key is the one of before, or "".
// asks is called when the TV asks whoever is in front of it for permission, which
// Dial then waits for. changed is called when the volume is another one.
func Dial(ctx context.Context, address, key string, asks, changed func()) (*TV, error) {
	dialing, stop := context.WithTimeout(ctx, dialTime)
	defer stop()
	// Every TV signs its own certificate, so there is nothing to check it against.
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, DialContext: (&net.Dialer{}).DialContext}} //nolint:gosec
	ws, _, err := websocket.Dial(dialing, "wss://"+address, &websocket.DialOptions{HTTPClient: client})
	if err != nil {
		return nil, err
	}
	ws.SetReadLimit(maxMessage)
	t := &TV{Key: key, ws: ws, waiting: map[string]chan message{}, changed: changed}
	if err := t.register(ctx, asks); err != nil {
		_ = ws.CloseNow()
		return nil, err
	}
	t.ctx, t.cancel = context.WithCancel(context.Background())
	go t.read()
	go t.ping()
	return t, nil
}

func (t *TV) register(ctx context.Context, asks func()) error {
	payload := map[string]any{"forcePairing": false, "pairingType": "PROMPT",
		"manifest": map[string]any{"manifestVersion": 1, "appVersion": "1.0", "permissions": permissions}}
	if t.Key != "" {
		payload["client-key"] = t.Key
	}
	if err := t.write(ctx, "register", "register", "", payload); err != nil {
		return err
	}
	wait := answerTime
	for {
		m, err := t.next(ctx, wait)
		if err != nil {
			return err
		}
		switch m.Type {
		case "registered":
			var p struct {
				Key string `json:"client-key"`
			}
			_ = json.Unmarshal(m.Payload, &p)
			if p.Key != "" {
				t.Key = p.Key
			}
			if t.Key == "" {
				return errors.New("the TV gave no key")
			}
			return nil
		case "error":
			if strings.Contains(strings.ToLower(m.Error), "denied") {
				return ErrRefused
			}
			return fmt.Errorf("the TV said: %.200s", m.Error)
		case "response": // it shows the question
			wait = promptTime
			asks()
		}
	}
}

func (t *TV) next(ctx context.Context, wait time.Duration) (message, error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	var m message
	_, b, err := t.ws.Read(ctx)
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal(b, &m)
}

func (t *TV) write(ctx context.Context, id, kind, uri string, payload any) error {
	p, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	b, err := json.Marshal(message{ID: id, Type: kind, URI: uri, Payload: p})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, answerTime)
	defer cancel()
	return t.ws.Write(ctx, websocket.MessageText, b)
}

const volumeID = "volume"

func (t *TV) read() {
	defer t.Close()
	for {
		_, b, err := t.ws.Read(t.ctx)
		if err != nil {
			return
		}
		var m message
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		if m.ID == volumeID {
			t.hear(m)
			continue
		}
		t.mu.Lock()
		if ch := t.waiting[m.ID]; ch != nil {
			delete(t.waiting, m.ID)
			ch <- m
		}
		t.mu.Unlock()
	}
}

// ping finds out that the TV is gone, which is how it turns off.
func (t *TV) ping() {
	tick := time.NewTicker(pingEvery)
	defer tick.Stop()
	for {
		select {
		case <-t.ctx.Done():
			return
		case <-tick.C:
			ctx, cancel := context.WithTimeout(t.ctx, answerTime)
			err := t.ws.Ping(ctx)
			cancel()
			if err != nil {
				t.Close()
				return
			}
		}
	}
}

// Close ends the connection. What is on the TV stays.
func (t *TV) Close() {
	t.cancel()
	_ = t.ws.CloseNow()
}

// Closed tells whether the connection is over.
func (t *TV) Closed() bool { return t.ctx.Err() != nil }

func (t *TV) ask(ctx context.Context, uri string, payload, answer any) error {
	ctx, cancel := context.WithTimeout(ctx, answerTime)
	defer cancel()
	ch := make(chan message, 1)
	t.mu.Lock()
	t.last++
	id := fmt.Sprintf("seer_%d", t.last)
	t.waiting[id] = ch
	t.mu.Unlock()
	defer func() { t.mu.Lock(); delete(t.waiting, id); t.mu.Unlock() }()
	if err := t.write(ctx, id, "request", "ssap://"+uri, payload); err != nil {
		return err
	}
	select {
	case m := <-ch:
		var p struct {
			OK    *bool  `json:"returnValue"`
			Error string `json:"errorText"`
		}
		_ = json.Unmarshal(m.Payload, &p)
		if m.Type == "error" || p.OK != nil && !*p.OK {
			return fmt.Errorf("%w: %.200s", ErrNo, strings.TrimSpace(m.Error+" "+p.Error))
		}
		if answer != nil {
			return json.Unmarshal(m.Payload, answer)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-t.ctx.Done():
		return errClosed
	}
}

// Launch opens an app, or brings it to the front.
func (t *TV) Launch(ctx context.Context, app string) error {
	return t.ask(ctx, "system.launcher/launch", map[string]any{"id": app}, nil)
}

// Wake turns the screen on, for a TV that is off but still listens.
func (t *TV) Wake(ctx context.Context) error {
	var p struct {
		State string `json:"state"`
	}
	if err := t.ask(ctx, "com.webos.service.tvpower/power/getPowerState", map[string]any{}, &p); err != nil || p.State == "Active" {
		return err
	}
	return t.ask(ctx, "system/turnOn", map[string]any{}, nil)
}

// FollowVolume has the TV tell how loud it is, now and at every change.
func (t *TV) FollowVolume(ctx context.Context) error {
	return t.write(ctx, volumeID, "subscribe", "ssap://audio/getVolume", map[string]any{})
}

func (t *TV) hear(m message) {
	type status struct {
		Volume *float64 `json:"volume"`
		Max    float64  `json:"maxVolume"`
		Muted  bool     `json:"muteStatus"`
		Mute   bool     `json:"muted"`
		Adjust *bool    `json:"adjustVolume"`
	}
	var p struct {
		status
		Nested *status `json:"volumeStatus"` // newer TVs
	}
	if m.Type == "error" || json.Unmarshal(m.Payload, &p) != nil {
		return
	}
	s := p.status
	if p.Nested != nil {
		s = *p.Nested
	}
	if s.Volume == nil {
		return
	}
	if s.Max <= 0 {
		s.Max = 100
	}
	v := &Volume{Level: min(max(*s.Volume/s.Max, 0), 1), Muted: s.Muted || s.Mute, Fixed: *s.Volume < 0 || s.Adjust != nil && !*s.Adjust}
	t.mu.Lock()
	t.volume = v
	t.mu.Unlock()
	t.changed()
}

// Volume is how loud the TV is, when it told.
func (t *TV) Volume() (Volume, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.volume == nil {
		return Volume{}, false
	}
	return *t.volume, true
}

// SetVolume changes how loud the TV is.
func (t *TV) SetVolume(ctx context.Context, level float64) error {
	return t.ask(ctx, "audio/setVolume", map[string]any{"volume": int(min(max(level, 0), 1)*100 + .5)}, nil)
}

// Mute turns the sound off or on.
func (t *TV) Mute(ctx context.Context, on bool) error {
	return t.ask(ctx, "audio/setMute", map[string]any{"mute": on}, nil)
}
