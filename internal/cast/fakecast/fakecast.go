// Package fakecast is a Chromecast for tests: it speaks the protocol and
// fetches what it is told to play, but shows nothing.
package fakecast

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// TV is the fake.
type TV struct {
	Name, Model string
	// Refuses says whether the TV can't play what is in the playlist.
	Refuses func(playlist string) bool
	// Opens are the apps it can start besides Google's player.
	Opens []string

	ln net.Listener

	mu      sync.Mutex
	conns   map[net.Conn]bool
	app     string
	said    []map[string]any
	media   int
	state   string
	idle    string
	at      float64
	since   time.Time
	content string
	volume  float64
	keeps   bool // its volume
	muted   bool
	loads   []map[string]any
	edits   []map[string]any
	length  float64
}

// KeepVolume has the TV answer that it did, without another volume, as one with an
// amplifier does.
func (t *TV) KeepVolume(on bool) { t.mu.Lock(); t.keeps = on; t.mu.Unlock() }

// Start listens on an address, such as "127.0.0.1:0".
func Start(address string) (*TV, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	ln, err := tls.Listen("tcp", address, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
	if err != nil {
		return nil, err
	}
	t := &TV{Name: "Living room", Model: "OLED65B56LA", ln: ln, conns: map[net.Conn]bool{}, volume: .3}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go t.serve(conn)
		}
	}()
	return t, nil
}

func (t *TV) Address() string { return t.ln.Addr().String() }

func (t *TV) Close() { t.ln.Close(); t.Drop() }

// Drop breaks the connections, as a bad network does.
func (t *TV) Drop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	for c := range t.conns {
		c.Close()
	}
}

// Loads are the media it was told to play, the latest last.
func (t *TV) Loads() []map[string]any {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]map[string]any{}, t.loads...)
}

// Edits are the changes of the subtitles.
func (t *TV) Edits() []map[string]any {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]map[string]any{}, t.edits...)
}

// Said is what seer told its own player.
func (t *TV) Said() []map[string]any {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]map[string]any{}, t.said...)
}

// Say is what seer's own player says to who is connected.
func (t *TV) Say(v map[string]any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for c := range t.conns {
		send(c, "web-1", seer, v)
	}
}

// Content is the address of what plays.
func (t *TV) Content() string { t.mu.Lock(); defer t.mu.Unlock(); return t.content }

// Position is where the video is, and what it does.
func (t *TV) Position() (float64, string) { t.mu.Lock(); defer t.mu.Unlock(); return t.now(), t.state }

// Running tells whether the player is on the TV.
func (t *TV) Running() bool { t.mu.Lock(); defer t.mu.Unlock(); return t.app != "" }

// End is what happens when a video is over, or stops for another reason.
func (t *TV) End(reason string) {
	t.mu.Lock()
	t.at, t.state, t.idle = t.now(), "IDLE", reason
	t.mu.Unlock()
	t.tell(0)
}

func (t *TV) now() float64 {
	if t.state == "PLAYING" {
		return t.at + time.Since(t.since).Seconds()
	}
	return t.at
}

func field(b []byte, n byte, s string) []byte {
	b = append(b, n<<3|2)
	return append(binary.AppendUvarint(b, uint64(len(s))), s...)
}

func send(c net.Conn, from, ns string, v any) {
	payload, _ := json.Marshal(v)
	b := field(field(field(append(make([]byte, 4), 8, 0), 2, from), 3, "*"), 4, ns)
	b = field(append(b, 5<<3, 0), 6, string(payload))
	binary.BigEndian.PutUint32(b, uint32(len(b)-4))
	_, _ = c.Write(b)
}

const (
	receiver = "urn:x-cast:com.google.cast.receiver"
	media    = "urn:x-cast:com.google.cast.media"
	beat     = "urn:x-cast:com.google.cast.tp.heartbeat"
	seer     = "urn:x-cast:nl.sielcken.seer"
)

func (t *TV) receiverStatus(id int) map[string]any {
	apps := []any{}
	if t.app != "" {
		apps = append(apps, map[string]any{"appId": t.app, "sessionId": "s1", "transportId": "web-1", "namespaces": []any{map[string]any{"name": media}}})
	}
	return map[string]any{"type": "RECEIVER_STATUS", "requestId": id,
		"status": map[string]any{"applications": apps, "volume": map[string]any{"level": t.volume, "muted": t.muted}}}
}

func (t *TV) mediaStatus(id int) map[string]any {
	list := []any{}
	if t.media > 0 {
		s := map[string]any{"mediaSessionId": t.media, "playerState": t.state, "currentTime": t.now(), "media": map[string]any{"contentId": t.content}}
		if t.state == "IDLE" {
			s["idleReason"] = t.idle
		}
		list = append(list, s)
	}
	return map[string]any{"type": "MEDIA_STATUS", "requestId": id, "status": list}
}

func (t *TV) tell(id int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for c := range t.conns {
		send(c, "web-1", media, t.mediaStatus(id))
	}
}

func (t *TV) serve(c net.Conn) {
	t.mu.Lock()
	t.conns[c] = true
	t.mu.Unlock()
	defer func() { t.mu.Lock(); delete(t.conns, c); t.mu.Unlock(); c.Close() }()
	for {
		var head [4]byte
		if _, err := io.ReadFull(c, head[:]); err != nil {
			return
		}
		b := make([]byte, binary.BigEndian.Uint32(head[:]))
		if _, err := io.ReadFull(c, b); err != nil {
			return
		}
		// The payload is the last field and the only thing in braces.
		var m map[string]any
		if json.Unmarshal(b[strings.IndexByte(string(b), '{'):], &m) != nil {
			return
		}
		t.handle(c, m)
	}
}

func number(v any) float64 { f, _ := v.(float64); return f }

func (t *TV) handle(c net.Conn, m map[string]any) {
	id := int(number(m["requestId"]))
	kind, _ := m["type"].(string)
	t.mu.Lock()
	defer t.mu.Unlock()
	switch kind {
	case "PING":
		send(c, "receiver-0", beat, map[string]any{"type": "PONG"})
	case "LAUNCH":
		app, _ := m["appId"].(string)
		if app != "CC1AD845" && !slices.Contains(t.Opens, app) {
			send(c, "receiver-0", receiver, map[string]any{"type": "LAUNCH_ERROR", "requestId": id, "reason": "NOT_FOUND"})
			return
		}
		t.app = app
		send(c, "receiver-0", receiver, t.receiverStatus(id))
	case "STOP":
		t.app, t.media, t.state = "", 0, ""
		for c := range t.conns {
			send(c, "receiver-0", receiver, t.receiverStatus(0))
		}
	case "SET_VOLUME":
		v, _ := m["volume"].(map[string]any)
		if l, ok := v["level"].(float64); ok && !t.keeps {
			t.volume = l
		}
		if l, ok := v["muted"].(bool); ok {
			t.muted = l
		}
		send(c, "receiver-0", receiver, t.receiverStatus(id))
	case "GET_STATUS":
		// Both the TV and its player have one. Only the last has a session.
		send(c, "receiver-0", receiver, t.receiverStatus(id))
		if t.media > 0 {
			send(c, "web-1", media, t.mediaStatus(id))
		}
	case "LOAD":
		t.loads = append(t.loads, m)
		md, _ := m["media"].(map[string]any)
		address, _ := md["contentId"].(string)
		if !t.fetch(address) {
			send(c, "web-1", media, map[string]any{"type": "LOAD_FAILED", "requestId": id})
			return
		}
		t.media++
		t.content, t.at, t.since, t.length = address, number(m["currentTime"]), time.Now(), number(md["duration"])
		if t.state = "PLAYING"; m["autoplay"] == false {
			t.state = "PAUSED"
		}
		send(c, "web-1", media, t.mediaStatus(id))
	case "SHOW", "STAY":
		t.said = append(t.said, m)
	case "PLAY", "PAUSE", "SEEK", "EDIT_TRACKS_INFO":
		t.at, t.since = t.now(), time.Now()
		switch kind {
		case "PLAY":
			t.state = "PLAYING"
		case "PAUSE":
			t.state = "PAUSED"
		case "SEEK":
			t.at = number(m["currentTime"])
		default:
			t.edits = append(t.edits, m)
		}
		send(c, "web-1", media, t.mediaStatus(id))
	}
}

// fetch gets the video as a TV does, up to the first piece.
func (t *TV) fetch(address string) bool {
	get := func(a string) (string, bool) {
		req, _ := http.NewRequest(http.MethodGet, a, nil)
		req.Header.Set("Origin", "https://www.gstatic.com")
		req.Header.Set("Range", "bytes=0-65535")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return "", false
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return string(b), resp.StatusCode/100 == 2 && resp.Header.Get("Access-Control-Allow-Origin") == "*"
	}
	text, ok := get(address)
	for ok && strings.HasPrefix(text, "#EXTM3U") {
		if t.Refuses != nil && t.Refuses(text) {
			return false
		}
		next := ""
		for _, l := range strings.Split(text, "\n") {
			if l != "" && !strings.HasPrefix(l, "#") {
				next = l
				break
			}
		}
		base, _ := url.Parse(address)
		u, err := base.Parse(next)
		if err != nil || next == "" {
			return false
		}
		address = u.String()
		text, ok = get(address)
	}
	return ok
}

// Answer is what it says over mDNS to who asks for Chromecasts.
func (t *TV) Answer() []byte {
	host, port, _ := net.SplitHostPort(t.Address())
	name := func(b []byte, labels ...string) []byte {
		for _, l := range labels {
			b = append(append(b, byte(len(l))), l...)
		}
		return b
	}
	var n uint16
	for _, d := range port {
		n = n*10 + uint16(d-'0')
	}
	b := []byte{0, 0, 0x84, 0, 0, 0, 0, 1, 0, 0, 0, 3}
	record := func(owner []byte, kind uint16, data []byte) {
		b = append(b, owner...)
		b = binary.BigEndian.AppendUint16(b, kind)
		b = append(b, 0, 1, 0, 0, 0, 120)
		b = append(binary.BigEndian.AppendUint16(b, uint16(len(data))), data...)
	}
	service := append(name(nil, "_googlecast", "_tcp", "local"), 0) // at 12
	record(service, 12, append(name(nil, "tv"), 0xC0, 12))
	instance := append(name(nil, "tv"), 0xC0, 12)
	txt := name(nil, "id=0123abcd", "fn="+t.Name, "md="+t.Model, "ca=201221")
	target := append(name(nil, "tv-host", "local"), 0)
	record(instance, 33, append(binary.BigEndian.AppendUint16([]byte{0, 0, 0, 0}, n), target...))
	record(instance, 16, txt)
	record(target, 1, net.ParseIP(host).To4())
	return b
}
