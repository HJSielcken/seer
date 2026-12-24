package cast

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/cast/fakecast"
)

func TestMessage(t *testing.T) {
	in := message{"sender-1", "receiver-0", nsReceiver, `{"type":"LAUNCH","name":"` + strings.Repeat("é", 200) + `"}`}
	out, err := read(bytes.NewReader(in.encode()))
	if err != nil || out != in {
		t.Fatalf("got %+v, %v", out, err)
	}
	for _, bad := range [][]byte{{0xff}, {2<<3 | 2, 200, 'a'}, {1<<3 | 5, 0}, {2<<3 | 2}} {
		if _, err := decode(bad); err == nil {
			t.Errorf("% x was read", bad)
		}
	}
	if _, err := read(bytes.NewReader([]byte{0xff, 0xff, 0xff, 0xff})); err == nil {
		t.Error("a message of 4 GB was read")
	}
}

func fake(t *testing.T) *fakecast.TV {
	t.Helper()
	tv, err := fakecast.Start("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tv.Close)
	return tv
}

func TestAnswer(t *testing.T) {
	tv := fake(t)
	b := tv.Answer()
	got, err := parseAnswer(b, "10.0.0.9")
	if err != nil || len(got) != 1 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if d := got[0]; d.ID != "0123abcd" || d.Name != "Living room" || d.Model != "OLED65B56LA" || d.audio || d.Address() != tv.Address() {
		t.Errorf("got %+v", d)
	}
	// Whatever comes in from the network must not break seer.
	for i := range b {
		_, _ = parseAnswer(b[:i], "")
		c := bytes.Clone(b)
		c[i] ^= 0xff
		_, _ = parseAnswer(c, "")
	}
	if _, err := parseAnswer([]byte{0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0xC0, 12}, ""); err == nil {
		t.Error("a name that points to itself was read")
	}
}

func TestSplitAddress(t *testing.T) {
	for in, want := range map[string]string{"192.168.1.20": "192.168.1.20 8009", " tv.lan:9000 ": "tv.lan 9000", "": "", "http://x": "", "a:b": "", "a:99999": ""} {
		host, port, ok := SplitAddress(in)
		got := ""
		if ok {
			got = net.JoinHostPort(host, "")
			got = strings.TrimSuffix(got, ":") + " " + map[int]string{8009: "8009", 9000: "9000"}[port]
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

// A TV that doesn't answer over mDNS is still there, by its address.
func TestFindByAddress(t *testing.T) {
	tv := fake(t)
	f := &Finder{Log: slog.New(slog.DiscardHandler), Enabled: func() bool { return true }, Addresses: func() []string { return []string{tv.Address()} }}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go f.Run(ctx)
	for range 80 {
		if l := f.Devices(); len(l) == 1 {
			if l[0].Name != "127.0.0.1" || l[0].Address() != tv.Address() {
				t.Errorf("got %+v", l[0])
			}
			f.remember(Device{ID: "real", Name: "TV", host: l[0].host, port: l[0].port})
			if l := f.Devices(); len(l) != 1 || l[0].ID != "real" {
				t.Errorf("listed twice: %+v", l)
			}
			f.remember(Device{ID: "speaker", Name: "Speaker", host: "10.0.0.1", audio: true})
			if l := f.Devices(); len(l) != 1 {
				t.Errorf("a speaker is listed: %+v", l)
			}
			f.remember(Device{ID: "ip10x0x0x1", Name: "10.0.0.1", host: "10.0.0.1", bare: true})
			if l := f.Devices(); len(l) != 1 {
				t.Errorf("a speaker that said nothing this time is listed: %+v", l)
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("not found")
}

func TestConn(t *testing.T) {
	video := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		_, _ = io.WriteString(w, "video")
	}))
	defer video.Close()
	tv := fake(t)
	ctx := t.Context()
	states := make(chan Status, 100)
	c, err := Dial(ctx, tv.Address(), func(s Status) { states <- s }, func(json.RawMessage) {})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if on, err := c.Join(ctx, GooglePlayer); on || err != nil {
		t.Fatalf("joined a player that isn't there: %v, %v", on, err)
	}
	if err := c.Launch(ctx, GooglePlayer); err != nil {
		t.Fatal(err)
	}
	if err := c.Load(ctx, Video{URL: video.URL + "/v.mp4", Type: "video/mp4", Title: "T", Start: 30, Duration: 100}); err != nil {
		t.Fatal(err)
	}
	if s := c.Status(); s.Player != "PLAYING" || s.Position < 30 || s.Content != video.URL+"/v.mp4" || s.Volume != .3 {
		t.Errorf("got %+v", s)
	}
	for _, do := range []error{c.Pause(ctx), c.Seek(ctx, 50), c.Volume(ctx, 2), c.Mute(ctx, true), c.Tracks(ctx, 3, nil), c.Refresh(ctx)} {
		if do != nil {
			t.Error(do)
		}
	}
	if s := c.Status(); s.Player != "PAUSED" || s.Position != 50 || s.Volume != 1 || !s.Muted {
		t.Errorf("got %+v", s)
	}
	if err := c.Load(ctx, Video{URL: "http://127.0.0.1:1/nothing", Type: "video/mp4"}); !errors.Is(err, ErrLoad) {
		t.Errorf("a video that isn't there: %v", err)
	}

	// Another connection finds the player that runs.
	c2, err := Dial(ctx, tv.Address(), func(Status) {}, func(json.RawMessage) {})
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	if on, err := c2.Join(ctx, GooglePlayer); !on || err != nil || c2.Status().Position != 50 {
		t.Errorf("join: %v, %v, %+v", on, err, c2.Status())
	}
	tv.End("FINISHED")
	for s := range states {
		if s.Ended == "FINISHED" {
			break
		}
	}
	if err := c.Stop(ctx); err != nil {
		t.Error(err)
	}
	<-c2.Done()
	if !errors.Is(c2.Err(), ErrGone) || tv.Running() {
		t.Errorf("after stopping: %v", c2.Err())
	}
}
