// Package fakewebos is an LG TV for tests: what it does with an app is up to the test.
package fakewebos

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"

	"github.com/coder/websocket"
)

// TV answers as an LG TV with webOS 25 does.
type TV struct {
	*httptest.Server
	// Allow is what somebody answers when the TV asks.
	Allow bool
	// Installed says whether the app is there, and OnLaunch opens it.
	Installed bool
	OnLaunch  func(app string)
	Off       bool

	mu     sync.Mutex
	asked  int
	volume int
	keeps  bool // its volume
	calls  []string
}

const key = "the-client-key"

// Start makes a TV.
func Start() *TV {
	t := &TV{Allow: true, Installed: true, volume: 20}
	t.Server = httptest.NewTLSServer(http.HandlerFunc(t.serve))
	return t
}

// Address is where it listens.
func (t *TV) Address() string { return t.Listener.Addr().String() }

// Asked is how often it asked for permission.
func (t *TV) Asked() int { t.mu.Lock(); defer t.mu.Unlock(); return t.asked }

// Calls are what it was told to do.
func (t *TV) Calls() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]string{}, t.calls...)
}

// KeepVolume has the TV refuse another volume without having said so, as with its sound on
// the optical output.
func (t *TV) KeepVolume(on bool) { t.mu.Lock(); t.keeps = on; t.mu.Unlock() }

func (t *TV) serve(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ctx, in := r.Context(), false
	say := func(id, kind, wrong string, payload any) {
		b, _ := json.Marshal(map[string]any{"id": id, "type": kind, "error": wrong, "payload": payload})
		_ = ws.Write(ctx, websocket.MessageText, b)
	}
	follows := ""
	loud := func() map[string]any {
		t.mu.Lock()
		defer t.mu.Unlock()
		return map[string]any{"returnValue": true, "volumeStatus": map[string]any{"volume": t.volume, "maxVolume": 100, "muteStatus": false, "adjustVolume": true}}
	}
	for {
		_, b, err := ws.Read(ctx)
		if err != nil {
			return
		}
		var m struct {
			ID, Type, URI string
			Payload       map[string]any
		}
		_ = json.Unmarshal(b, &m)
		if m.Type == "register" {
			if m.Payload["client-key"] != key {
				t.mu.Lock()
				t.asked++
				t.mu.Unlock()
				say(m.ID, "response", "", map[string]any{"pairingType": "PROMPT", "returnValue": true})
				if !t.Allow {
					say(m.ID, "error", "403 Error!! User denied access", nil)
					continue
				}
			}
			in = true
			say(m.ID, "registered", "", map[string]any{"client-key": key})
			continue
		}
		if !in {
			say(m.ID, "error", "401 insufficient permissions", nil)
			continue
		}
		t.mu.Lock()
		t.calls = append(t.calls, m.URI)
		t.mu.Unlock()
		ok := map[string]any{"returnValue": true}
		t.mu.Lock()
		keeps := t.keeps
		t.mu.Unlock()
		if keeps && (m.URI == "ssap://audio/setVolume" || m.URI == "ssap://audio/setMute") {
			say(m.ID, "error", "500 Application error", map[string]any{"returnValue": false})
			continue
		}
		switch m.URI {
		case "ssap://system.launcher/launch":
			if !t.Installed {
				say(m.ID, "error", "500 Application error", map[string]any{"returnValue": false, "errorText": "No such app"})
				continue
			}
			say(m.ID, "response", "", ok)
			if t.OnLaunch != nil {
				go t.OnLaunch(m.Payload["id"].(string))
			}
		case "ssap://com.webos.service.tvpower/power/getPowerState":
			state := "Active"
			if t.Off {
				state = "Active Standby"
			}
			say(m.ID, "response", "", map[string]any{"returnValue": true, "state": state})
		case "ssap://audio/getVolume":
			follows = m.ID
			say(m.ID, "response", "", loud())
		case "ssap://audio/setVolume":
			t.mu.Lock()
			t.volume = int(m.Payload["volume"].(float64))
			t.mu.Unlock()
			say(m.ID, "response", "", ok)
			if follows != "" {
				say(follows, "response", "", loud())
			}
		default:
			say(m.ID, "response", "", ok)
		}
	}
}
