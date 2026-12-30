package play

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/HJSielcken/seer/internal/store"
)

// player is what plays p on a phone or browser: it does what it is asked, until p is over.
type player struct {
	l    *lab
	id   string
	did  chan map[string]any
	left chan error
	says string // why it can't do anything
}

func (l *lab) plays(p Playback) *player {
	x := &player{l, p.ID, make(chan map[string]any, 20), make(chan error, 1), ""}
	x.tell("PLAYING", p.Position, 0)
	go func() {
		for after := int64(0); ; {
			list, err := l.OrdersHere(context.Background(), kid, p.ID, after)
			if err != nil {
				x.left <- err
				return
			}
			for _, o := range list {
				after = o.ID
				state, at := "PLAYING", 100.0
				switch o.Message["type"] {
				case "PAUSE":
					state = "PAUSED"
				case "SEEK":
					at = o.Message["currentTime"].(float64)
				}
				x.tell(state, at, o.ID)
				x.did <- o.Message
			}
		}
	}()
	return x
}

func (x *player) tell(state string, at float64, done int64) {
	on := 3
	_, _ = x.l.Seen(context.Background(), kid, x.id, Report{Position: at, Paused: state == "PAUSED", Plays: true,
		Steered: &Steered{Answer{Status: &RelayStatus{Player: state, Position: at, Volume: .5}, Done: done, Error: x.says}, &on}})
}

func (l *lab) there(id string) *Cast {
	list := l.CastsFor(kid, laptopID).Casts
	if i := slices.IndexFunc(list, func(c Cast) bool { return c.TV.ID == onScreen+id }); i >= 0 {
		return &list[i]
	}
	return nil
}

func TestSteerBrowser(t *testing.T) {
	t.Parallel()
	l, ctx := newLab(t, nil), context.Background()
	start := 100.0
	p := l.here(t, Request{Here: phoneID, Position: &start})
	x := l.plays(p)
	until(t, "it is in the list", func() bool { c := l.there(phoneID); return c != nil && c.State == "playing" })
	c := l.there(phoneID)
	if !c.ByTV || c.Volume != .5 || c.Playback.Subtitle != 3 || c.Playback.URL != "" || c.TV.Kind != Browser {
		t.Errorf("%+v", c)
	}
	if len(l.CastsFor(kid, phoneID).Casts) != 0 || len(l.CastsFor(tvUser, "").Casts) != 0 {
		t.Error("it is in its own list, or in that of somebody else")
	}
	if s := l.Screens(kid, laptopID); len(s) != 1 || s[0].ID != phoneID || s[0].Title == "" {
		t.Errorf("the devices are %+v", s)
	}
	if err := l.Steer(ctx, tvUser, onScreen+phoneID, "pause", Control{}); !errors.Is(err, ErrNoPlay) {
		t.Errorf("somebody else steers it: %v", err)
	}
	for _, b := range []struct {
		action, order string
		v             Control
	}{
		{"pause", "PAUSE", Control{}}, {"play", "PLAY", Control{}}, {"seek", "SEEK", Control{Position: ptr(900.0)}},
		{"volume", "SET_VOLUME", Control{Volume: ptr(.2)}}, {"tracks", "TRACKS", Control{Audio: ptr(1)}},
	} {
		if err := l.Steer(ctx, kid, onScreen+phoneID, b.action, b.v); err != nil {
			t.Fatal(b.action, err)
		}
		if m := <-x.did; m["type"] != b.order {
			t.Errorf("%s does %v", b.action, m)
		}
		if b.action == "pause" && l.there(phoneID).State != "paused" {
			t.Error("it isn't paused")
		}
		if b.action == "seek" && l.there(phoneID).Position < 900 {
			t.Error("it is still where it was")
		}
	}
	x.says = "NotAllowedError: a press first"
	if err := l.Steer(ctx, kid, onScreen+phoneID, "play", Control{}); err == nil {
		t.Error("a browser that can't start says nothing")
	}
}

// Stop closes the player, also one that doesn't do that by itself.
func TestStopBrowser(t *testing.T) {
	t.Parallel()
	l, ctx := newLab(t, nil), context.Background()
	x := l.plays(l.here(t, Request{Here: phoneID}))
	if err := l.Steer(ctx, kid, onScreen+phoneID, "stop", Control{}); err != nil {
		t.Fatal(err)
	}
	if err := <-x.left; !errors.Is(err, ErrStopped) {
		t.Errorf("it hears %v", err)
	}
	if l.there(phoneID) != nil {
		t.Error("it is still in the list")
	}
}

// Between two episodes the remote stays.
func TestNextOnBrowser(t *testing.T) {
	t.Parallel()
	l, ctx := newLab(t, nil), context.Background()
	p := l.here(t, Request{Here: phoneID})
	l.plays(p)
	if err := l.Stop(ctx, kid, p.ID, nil, true); err != nil {
		t.Fatal(err)
	}
	if c := l.there(phoneID); c == nil || c.State != "loading" {
		t.Errorf("between two episodes: %+v", c)
	}
	next := l.here(t, Request{Here: phoneID})
	l.plays(next)
	if c := l.there(phoneID); c == nil || c.State != "playing" || c.Playback.ID != next.ID {
		t.Errorf("the next one: %+v", c)
	}
	if err := l.Stop(ctx, kid, next.ID, nil, false); err != nil {
		t.Fatal(err)
	}
	if l.there(phoneID) != nil {
		t.Error("it is still there after it closed")
	}
}

// The remote takes over what plays on a browser, with the subtitle that is on.
func TestMoveFromSteered(t *testing.T) {
	t.Parallel()
	l := newLab(t, nil)
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	x := l.plays(l.here(t, Request{Here: phoneID}))
	x.tell("PLAYING", 640, 0)
	m, err := l.Move(ctx, kid, MoveRequest{From: Place{TV: onScreen + phoneID}})
	if err != nil {
		t.Fatal(err)
	}
	if (<-x.did)["type"] != "PAUSE" || l.there(phoneID).State != "paused" {
		t.Error("it plays on there")
	}
	if m.Position != 100 || m.Subtitle != 3 {
		t.Errorf("it goes on at %v with %d", m.Position, m.Subtitle)
	}
	p := l.here(t, Request{Move: m.ID, Here: laptopID})
	if _, err := l.Seen(ctx, kid, p.ID, Report{Position: 640, Plays: true}); err != nil {
		t.Fatal(err)
	}
	if err := <-x.left; !errors.Is(err, ErrMoved) {
		t.Errorf("the old one hears %v", err)
	}
}

func TestSteerWithoutCasting(t *testing.T) {
	t.Parallel()
	l := newLab(t, nil)
	l.plays(l.here(t, Request{Here: phoneID}))
	watches := kid
	watches.Admin, watches.Permissions = false, []string{store.PermWatch}
	if c := l.CastsFor(watches, ""); !c.Off || len(c.Devices) != 0 || len(c.Casts) != 1 {
		t.Errorf("%+v", c)
	}
	watches.Permissions = []string{store.PermCast}
	if c := l.CastsFor(watches, ""); len(c.Casts) != 0 {
		t.Error("who may not watch sees it")
	}
}

// The app for Linux gets a link too, as mpv has no cookies, but its page can be steered.
func TestSteerDesktop(t *testing.T) {
	t.Parallel()
	l := newLab(t, nil)
	starts := func(id string, d Device) Playback {
		p, err := l.Start(context.Background(), kid, Request{MediaID: l.film, Here: id, Device: d})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	x := l.plays(starts(phoneID, Device{Name: "laptop", Kind: Desktop, OpenLink: true, Mpv: true}))
	until(t, "it is in the list", func() bool { c := l.there(phoneID); return c != nil && c.TV.Kind == Desktop && c.TV.Name == "laptop" })
	if err := l.Steer(context.Background(), kid, onScreen+phoneID, "pause", Control{}); err != nil {
		t.Fatal(err)
	}
	if m := <-x.did; m["type"] != "PAUSE" {
		t.Errorf("pause does %v", m)
	}
	// An LG TV has a remote of its own.
	starts(laptopID, Device{Name: "LG TV", OpenLink: true})
	if l.playsOn(kid, laptopID) != nil {
		t.Error("the page on an LG TV waits for orders")
	}
}
