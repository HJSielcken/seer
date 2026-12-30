package play

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/store"
)

// A phone or browser that plays can be steered from the other devices of the same person,
// with the remote that a TV has. Its player asks for orders all the time and tells how it is
// doing, as a browser that casts does for its TV (relay). It does everything itself, as if
// somebody pressed its own buttons, so seer only passes those on. In the list of what plays
// (Casts) it has the ID it has in the list of devices, after onScreen.

const (
	onScreen = "screen:"
	nextIn   = 15 * time.Second // for the next episode to start on a phone or browser
	leavesIn = 2 * time.Second  // for its player to close
)

var errTap = errors.New("NotAllowedError") // what a browser says of a video that starts by itself

// IsScreen tells whether a device in Casts is a phone or browser.
func IsScreen(device string) bool { return strings.HasPrefix(device, onScreen) }

// Steered is what a player says of itself with where it is, for who steers it.
type Steered struct {
	Answer
	Subtitle *int `json:"subtitle"` // the one that is on, -1 for none
}

// onward is a phone or browser between two episodes.
type onward struct {
	s     *session
	until time.Time
}

// steerable has a new playback listen to orders. Nobody else knows s yet.
func (s *session) steerable(id string) {
	if s.TV != "" || s.kind() == WebOS || !appOnTVID.MatchString(id) {
		return
	}
	s.here, s.since = id, time.Now()
	s.steer = &relay{changed: func() {}, said: func(json.RawMessage) {}, last: time.Now().UnixMilli(), more: make(chan struct{}),
		waiting: map[int64]chan string{}, heard: time.Now(), done: make(chan struct{})}
}

// listens tells whether its player asks for orders now.
func (s *session) listens() bool {
	if s.steer == nil {
		return false
	}
	s.steer.mu.Lock()
	defer s.steer.mu.Unlock()
	return s.steer.err == nil && s.steer.here()
}

// steered are the latest playbacks of somebody on phones and browsers that listen, by the ID
// of the device. The caller has p.mu.
func (p *Player) steered(u store.User) map[string]*session {
	out := map[string]*session{}
	for _, s := range p.sessions {
		if s.UserID == u.ID && s.listens() && (out[s.here] == nil || s.since.After(out[s.here].since)) {
			out[s.here] = s
		}
	}
	return out
}

func (p *Player) playsOn(u store.User, id string) *session {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.steered(u)[id]
}

// goesOn is for a player that closes to start the next episode: until that plays, the
// remote stays.
func (p *Player) goesOn(s *session) {
	if s.steer == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, x := range p.sessions {
		if x.UserID == s.UserID && x.here == s.here && x.since.After(s.since) {
			return // it was there first
		}
	}
	p.onward[s.UserID+" "+s.here] = onward{s, time.Now().Add(nextIn)}
}

// CastsFor is what somebody can steer: the TVs, when they may play there, and their own phones
// and browsers, but for the one that asks.
func (p *Player) CastsFor(u store.User, self string) Casts {
	out := Casts{Devices: []TV{}, Casts: []Cast{}, Off: true}
	if u.Can(store.PermCast) {
		out = p.TVs()
	}
	if !u.Can(store.PermWatch) {
		return out
	}
	p.mu.Lock()
	list := p.steered(u)
	waits := []*session{}
	for key, x := range p.onward {
		switch {
		case time.Now().After(x.until):
			delete(p.onward, key)
		case x.s.UserID == u.ID && x.s.here != self && list[x.s.here] == nil:
			waits = append(waits, x.s)
		}
	}
	p.mu.Unlock()
	for id, s := range list {
		if id != self {
			out.Casts = append(out.Casts, p.stateThere(s))
		}
	}
	for _, s := range waits {
		c := p.stateThere(s)
		c.State = "loading"
		out.Casts = append(out.Casts, c)
	}
	return out
}

// nameThere is what the phone or browser is called in the list of devices.
func (s *session) nameThere() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host != "" {
		return onHost(s.Screen.name(), s.host)
	}
	if name := s.Screen.name(); name != "" {
		return name
	}
	return "Browser"
}

// stateThere is how it goes on a phone or browser.
func (p *Player) stateThere(s *session) Cast {
	pb := s.shown()
	name := s.nameThere()
	// The apps show it to who connects with that device, as with a TV that somebody watches.
	out := Cast{TV: TV{ID: onScreen + s.here, Name: name, Model: name, Kind: s.kind()}, State: "loading", Position: pb.Position, User: s.UserName, Playback: &pb, ByTV: true}
	st := s.steer.Status()
	s.steer.mu.Lock()
	out.Counting = s.steer.counting
	s.steer.mu.Unlock()
	out.Volume, out.Muted, out.Fixed = st.Volume, st.Muted, st.Fixed
	if m := p.move(s.moved); m != nil {
		if x, _ := m.news(); x.State != moveDone {
			return out // it still plays on the device it comes from
		}
	}
	switch st.Player {
	case "PLAYING", "PAUSED", "BUFFERING":
		out.State, out.Position = strings.ToLower(st.Player), position(st)
		if pb.Duration > 0 {
			out.Position = min(out.Position, pb.Duration)
		}
	}
	return out
}

// told takes in what a player says of itself.
func (s *session) told(v *Steered) {
	if s.steer == nil || v == nil {
		return
	}
	if v.Subtitle != nil {
		s.mu.Lock()
		s.Subtitle = *v.Subtitle
		s.mu.Unlock()
	}
	s.steer.hear(Answer{Status: v.Status, Done: v.Done, Error: v.Error})
}

// OrdersHere waits for what the player of a phone or browser has to do after an order.
func (p *Player) OrdersHere(ctx context.Context, u store.User, id string, after int64) ([]Order, error) {
	s, err := p.find(u, id)
	if err != nil {
		return nil, err
	}
	if s.steer == nil {
		return nil, ErrNoPlay
	}
	list, err := s.steer.wait(ctx, after)
	if errors.Is(err, ErrNoPlay) {
		if _, why := p.find(u, id); why != nil {
			return nil, why // it goes on on another device, or somebody stopped it
		}
	}
	return list, err
}

// Steer does something with what plays on a phone or browser of the same person. device is as
// in CastsFor.
func (p *Player) Steer(ctx context.Context, u store.User, device, action string, v Control) error {
	s := p.playsOn(u, strings.TrimPrefix(device, onScreen))
	if s == nil {
		return ErrNoPlay
	}
	name := s.nameThere()
	do := func(m map[string]any) error {
		err := s.steer.ask(ctx, m)
		switch {
		case err == nil, errors.Is(err, net.ErrClosed): // it does that by closing, or starting again
			return nil
		case strings.Contains(err.Error(), errTap.Error()):
			return fmt.Errorf("press Play on %s once. The browser there wants that first", name)
		}
		p.Log.Info("a phone or browser did not do what the remote asked", "on", name, "button", m["type"], "err", err)
		return fmt.Errorf("%s did not do that. Is seer still open there?", name)
	}
	switch action {
	case "play", "pause", "stay":
		return do(map[string]any{"type": strings.ToUpper(action)})
	case "stop":
		return p.stopThere(ctx, s)
	case "seek":
		if v.Position == nil {
			return errControl
		}
		return do(map[string]any{"type": "SEEK", "currentTime": min(max(*v.Position, 0), max(s.Duration-2, 0))})
	case "volume":
		if v.Volume == nil {
			return errControl
		}
		return do(map[string]any{"type": "SET_VOLUME", "volume": map[string]any{"level": min(max(*v.Volume, 0), 1)}})
	case "mute":
		return do(map[string]any{"type": "SET_VOLUME", "volume": map[string]any{"muted": v.Muted != nil && *v.Muted}})
	case "next":
		if s.Next == nil {
			return errors.New("there is no next episode")
		}
		return do(map[string]any{"type": "NEXT"})
	case "tracks":
		m := map[string]any{"type": "TRACKS"}
		if v.Audio != nil {
			m["audio"] = *v.Audio
		}
		if v.Subtitle != nil {
			m["subtitle"] = *v.Subtitle
		}
		if v.Quality != nil {
			m["quality"] = *v.Quality
		}
		return do(m)
	case "torrent":
		s.mu.Lock()
		d, app := s.Screen, s.App
		s.mu.Unlock()
		if _, err := p.another(ctx, s, v.Stream, d, app, name); err != nil {
			return err
		}
		return do(map[string]any{"type": "TORRENT", "stream": v.Stream})
	case "subtitles":
		return do(map[string]any{"type": "SUBTITLES", "key": v.Key, "same": v.Same})
	case "style":
		if v.Style == nil {
			return errControl
		}
		want := *v.Style
		s.mu.Lock()
		want.Look = want.Look.or(s.Style.Look)
		s.mu.Unlock()
		want, err := p.SetStyle(ctx, u, want)
		if err != nil {
			return err
		}
		return do(map[string]any{"type": "STYLE", "style": want})
	case "delay":
		if v.Delay == nil || v.Subtitle == nil {
			return errControl
		}
		if err := p.setDelay(ctx, s, Delay{*v.Subtitle, *v.Delay}); err != nil {
			return err
		}
		return do(map[string]any{"type": "DELAY", "subtitle": *v.Subtitle, "delay": cleanDelay(*v.Delay)})
	}
	return errControl
}

// stopThere closes the player of a phone or browser. One that doesn't answer hears it later.
func (p *Player) stopThere(ctx context.Context, s *session) error {
	err := s.steer.Stop(ctx)
	if err == nil {
		select {
		case <-s.steer.Done():
			return nil
		case <-time.After(leavesIn):
		}
	}
	p.mu.Lock()
	still := p.sessions[s.ID] == s
	if still {
		p.stopped[s.ID] = time.Now()
	}
	p.mu.Unlock()
	if still {
		p.drop(s)
	}
	return nil
}
