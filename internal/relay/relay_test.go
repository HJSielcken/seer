package relay

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

const hash = "0123456789abcdef0123456789abcdef01234567"

func allowLocal(t *testing.T) {
	old := public
	public = func(netip.Addr) bool { return true }
	t.Cleanup(func() { public = old })
}

// listen is a peer that answers the handshake with this info hash and then
// sends back what it gets.
func listen(t *testing.T, infoHash string) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	h, _ := hex.DecodeString(infoHash)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				if _, err := io.ReadFull(c, make([]byte, 68)); err != nil {
					return
				}
				_, _ = c.Write([]byte(protocol + "\x00\x00\x00\x00\x00\x10\x00\x00" + string(h) + strings.Repeat("p", 20)))
				_, _ = io.Copy(c, c)
			}()
		}
	}()
	return l.Addr().String()
}

type got struct {
	id   uint32
	kind byte
	data []byte
}

func start(t *testing.T, r *Relay, trackers ...string) (string, <-chan got) {
	key, err := r.New("anna", hash, trackers)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	out := make(chan got, 100)
	go func() {
		_ = r.Run(ctx, key, "anna", func(f []byte, _ bool) error {
			if f[4] != Alive {
				out <- got{binary.BigEndian.Uint32(f), f[4], bytes.Clone(f[9:])}
			}
			return nil
		})
	}()
	return key, out
}

func next(t *testing.T, c <-chan got) got {
	t.Helper()
	select {
	case g := <-c:
		return g
	case <-time.After(5 * time.Second):
		t.Fatal("nothing came")
		return got{}
	}
}

func TestTalk(t *testing.T) {
	allowLocal(t)
	r := &Relay{}
	key, out := start(t, r)
	send := func(frames ...[]byte) {
		t.Helper()
		if err := r.Send(key, "anna", bytes.NewReader(bytes.Join(frames, nil))); err != nil {
			t.Fatal(err)
		}
	}
	send(frame(1, Connect, []byte(listen(t, hash))))
	if g := next(t, out); g.id != 1 || g.kind != Open || g.data[5] != 0x10 {
		t.Fatalf("got %+v, want it open", g)
	}
	send(frame(1, Data, []byte("hello")))
	if g := next(t, out); g.kind != Data || string(g.data) != "hello" {
		t.Fatalf("got %+v", g)
	}
	send(frame(1, Close, nil))
	if g := next(t, out); g.id != 1 || g.kind != Close {
		t.Fatalf("got %+v, want it closed", g)
	}

	// A server that isn't a peer of this torrent gives nothing to the page.
	send(frame(2, Connect, []byte(listen(t, strings.Repeat("ff", 20)))))
	if g := next(t, out); g.id != 2 || g.kind != Close {
		t.Fatalf("got %+v, want it closed", g)
	}

	if err := r.Send(key, "bob", strings.NewReader("")); !errors.Is(err, ErrGone) {
		t.Errorf("someone else's stream: %v", err)
	}
	if err := r.Send(key, "anna", strings.NewReader("nonsense!")); err == nil {
		t.Error("took something that isn't a frame")
	}
}

// Addresses in the network of the server are never connected to.
func TestOnlyPublic(t *testing.T) {
	r := &Relay{}
	key, out := start(t, r)
	for i, a := range []string{listen(t, hash), "192.168.1.1:80", "[::ffff:10.0.0.1]:80", "100.64.0.1:80", "localhost:80"} {
		if err := r.Send(key, "anna", bytes.NewReader(frame(uint32(i+1), Connect, []byte(a)))); err != nil {
			t.Fatal(err)
		}
		if g := next(t, out); g.kind != Close {
			t.Errorf("%s: got %c", a, g.kind)
		}
	}
	for a, want := range map[string]bool{"8.8.8.8": true, "2a00:1450::1": true, "127.0.0.1": false, "::1": false, "fd00::1": false,
		"169.254.1.1": false, "172.17.0.2": false, "0.0.0.0": false, "224.0.0.1": false} {
		if public(netip.MustParseAddr(a)) != want {
			t.Errorf("public(%s) is not %v", a, want)
		}
	}
}

func TestTooMany(t *testing.T) {
	r := &Relay{}
	for range maxSessions {
		if _, err := r.New("anna", hash, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.New("anna", hash, nil); !errors.Is(err, ErrBusy) {
		t.Errorf("got %v", err)
	}
	if _, err := (&Relay{}).New("anna", "nohash", nil); err == nil {
		t.Error("took a wrong hash")
	}
}

func TestTrackers(t *testing.T) {
	allowLocal(t)
	peers := "\x01\x02\x03\x04\x1a\xe1\x05\x06\x07\x08\x00\x00" // the second has no port
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hex.EncodeToString([]byte(r.URL.Query().Get("info_hash"))) != hash {
			t.Errorf("asked for %q", r.URL.RawQuery)
		}
		_, _ = io.WriteString(w, "d8:intervali900e5:peers12:"+peers+"e")
	}))
	defer web.Close()

	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	go func() {
		buf := make([]byte, 200)
		for {
			n, from, err := udp.ReadFrom(buf)
			if err != nil {
				return
			}
			answer := append([]byte{0, 0, 0, buf[11]}, buf[12:16]...)
			if n == 16 {
				answer = append(answer, "12345678"...)
			} else if string(buf[:8]) == "12345678" && hex.EncodeToString(buf[16:36]) == hash {
				answer = append(answer, make([]byte, 12)...)
				answer = append(answer, peers...)
			}
			_, _ = udp.WriteTo(answer, from)
		}
	}()

	magnet := "magnet:?xt=urn:btih:" + hash + "&tr=" + web.URL + "/announce&tr=udp://" + udp.LocalAddr().String() + "&tr=wss://x"
	trackers := Trackers(magnet)
	if len(trackers) != 2 {
		t.Fatalf("got %v", trackers)
	}
	for _, tr := range trackers {
		_, out := start(t, &Relay{}, tr)
		var got []string
		if g := next(t, out); g.kind != Peers || json.Unmarshal(g.data, &got) != nil || len(got) != 1 || got[0] != "1.2.3.4:6881" {
			t.Errorf("%s: got %s", tr, g.data)
		}
	}
}
