package play

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HJSielcken/seer/internal/cast"
	"github.com/HJSielcken/seer/internal/store"
)

// screen is a connection to the player on a TV: seer's own (cast.Conn), or one
// that goes through a browser or app that casts by itself (relay).
type screen interface {
	Status() cast.Status
	Load(context.Context, cast.Video) error
	Play(context.Context) error
	Pause(context.Context) error
	Seek(ctx context.Context, seconds float64) error
	Volume(ctx context.Context, level float64) error
	Mute(ctx context.Context, on bool) error
	Tracks(ctx context.Context, track int, style map[string]any) error
	// Own tells whether seer's own player runs there, which listens to Say.
	Own() bool
	Say(ctx context.Context, v map[string]any) error
	Refresh(context.Context) error
	Stop(context.Context) error
	Close()
	Done() <-chan struct{}
	Err() error
}

const (
	pollFor    = 25 * time.Second // a call for orders waits this long
	awayAfter  = 8 * time.Second  // without a call the browser or app is gone
	orderTime  = 45 * time.Second
	stillLoads = time.Minute // a TV that fetched this long ago still plays
)

var errAway = errors.New("the browser or app that casts this is not open")

// Order is what a browser or app has to do on its TV: a message as the TV's
// own player takes it (LOAD, PLAY, PAUSE, SEEK, EDIT_TRACKS_INFO), SET_VOLUME,
// STOP, or SEER with a message for seer's own player.
type Order struct {
	ID      int64          `json:"id"`
	Message map[string]any `json:"message"`
}

// Answer is what a browser or app tells about its TV.
type Answer struct {
	Status *RelayStatus `json:"status"`
	Done   int64        `json:"done"`  // the order it did
	Error  string       `json:"error"` // when that failed
	Gone   bool         `json:"gone"`  // the TV is let go of
	// Said is a message of seer's own player.
	Said json.RawMessage `json:"said"`
}

// RelayStatus is what the TV does.
type RelayStatus struct {
	Player   string  `json:"player"` // IDLE, LOADING, BUFFERING, PLAYING or PAUSED
	Ended    string  `json:"ended"`  // why it is IDLE: FINISHED, ERROR, CANCELLED or INTERRUPTED
	Position float64 `json:"position"`
	Content  string  `json:"content"` // the address of what plays
	Volume   float64 `json:"volume"`
	Muted    bool    `json:"muted"`
	Hidden   bool    `json:"hidden"`   // another app is in front of it
	Fixed    bool    `json:"fixed"`    // the volume can't change
	Counting bool    `json:"counting"` // a phone or browser offers the next episode
}

// relay is a TV that a browser or app casts to with Google's own button. That
// may be a TV seer can't reach. seer decides what plays and the browser or app
// passes it on, so everything else is as with a TV that seer casts to.
type relay struct {
	key, owner, base string
	own              bool
	patient          bool // a video waits for a TV whose network is away for a moment
	changed          func()
	said             func(json.RawMessage)
	s                atomic.Pointer[session] // what it plays

	mu       sync.Mutex
	last     int64
	orders   []Order
	more     chan struct{} // closed and made again with every order
	waiting  map[int64]chan string
	polls    int
	heard    time.Time
	status   cast.Status
	hidden   bool
	counting bool
	err      error
	done     chan struct{}
}

func newRelay(key, owner, base string, c *casting) *relay {
	return &relay{key: key, owner: owner, base: base, changed: c.happened, said: c.said, last: time.Now().UnixMilli(), more: make(chan struct{}),
		waiting: map[int64]chan string{}, heard: time.Now(), status: cast.Status{Player: "IDLE"}, done: make(chan struct{})}
}

// fetched is when the TV last got a bit of the video.
func (r *relay) fetched() time.Time {
	if s := r.s.Load(); s != nil {
		return s.lastFetch()
	}
	return time.Time{}
}

// here tells if the browser or app is there. The caller has r.mu.
func (r *relay) here() bool { return r.polls > 0 || time.Since(r.heard) < awayAfter }

func (r *relay) Close()                { r.end(net.ErrClosed) }
func (r *relay) Done() <-chan struct{} { return r.done }
func (r *relay) Err() error            { r.mu.Lock(); defer r.mu.Unlock(); return r.err }

func (r *relay) end(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err == nil {
		r.err = err
		close(r.done)
	}
}

// Status is the latest that is known. Without the browser or app, the TV plays
// for as long as it fetches the video.
func (r *relay) Status() cast.Status {
	r.mu.Lock()
	st, here := r.status, r.here()
	r.mu.Unlock()
	if at := r.fetched(); !here && st.Player == "PLAYING" && time.Since(at) > stillLoads {
		st.Player = "PAUSED"
		if at.After(st.At) {
			st.Position += at.Sub(st.At).Seconds()
		}
	}
	return st
}

// ask gives an order and waits until it is done.
func (r *relay) ask(ctx context.Context, m map[string]any) error {
	ctx, cancel := context.WithTimeout(ctx, orderTime)
	defer cancel()
	ch := make(chan string, 1)
	r.mu.Lock()
	r.last++
	id := r.last
	r.orders, r.waiting[id] = append(r.orders, Order{id, m}), ch
	close(r.more)
	r.more = make(chan struct{})
	r.mu.Unlock()
	defer func() {
		// An order that took too long must not happen later.
		r.mu.Lock()
		delete(r.waiting, id)
		r.orders = slices.DeleteFunc(r.orders, func(o Order) bool { return o.ID == id })
		r.mu.Unlock()
	}()
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case why := <-ch:
			switch {
			case why == "":
				return nil
			case m["type"] == "LOAD":
				return fmt.Errorf("%w (%s)", cast.ErrLoad, why)
			}
			return fmt.Errorf("the TV did not do that (%s)", why)
		case <-r.done:
			return r.Err()
		case <-ctx.Done():
			return errors.New("the TV doesn't answer")
		case <-t.C:
			r.mu.Lock()
			here := r.here()
			r.mu.Unlock()
			if !here && !(r.patient && m["type"] == "LOAD") {
				return errAway
			}
		}
	}
}

func (r *relay) Load(ctx context.Context, v cast.Video) error { return r.ask(ctx, v.Message()) }
func (r *relay) Play(ctx context.Context) error {
	return r.ask(ctx, map[string]any{"type": "PLAY"})
}
func (r *relay) Pause(ctx context.Context) error {
	return r.ask(ctx, map[string]any{"type": "PAUSE"})
}
func (r *relay) Seek(ctx context.Context, seconds float64) error {
	return r.ask(ctx, map[string]any{"type": "SEEK", "currentTime": seconds})
}
func (r *relay) Volume(ctx context.Context, level float64) error {
	return r.ask(ctx, map[string]any{"type": "SET_VOLUME", "volume": map[string]any{"level": min(max(level, 0), 1)}})
}
func (r *relay) Mute(ctx context.Context, on bool) error {
	return r.ask(ctx, map[string]any{"type": "SET_VOLUME", "volume": map[string]any{"muted": on}})
}
func (r *relay) Tracks(ctx context.Context, track int, style map[string]any) error {
	return r.ask(ctx, cast.TracksMessage(track, style))
}

func (r *relay) Own() bool { return r.own }
func (r *relay) Say(ctx context.Context, v map[string]any) error {
	return r.ask(ctx, map[string]any{"type": "SEER", "message": v})
}

func (r *relay) Stop(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return r.ask(ctx, map[string]any{"type": "STOP"})
}

// Refresh lets go of a TV that nobody heard of for long. The browser or app
// says by itself where the video is.
func (r *relay) Refresh(context.Context) error {
	r.mu.Lock()
	gone := !r.here() && time.Since(r.heard) > forgetIdle
	r.mu.Unlock()
	if gone && time.Since(r.fetched()) > forgetIdle {
		r.end(cast.ErrGone)
	}
	return nil
}

// wait gives the orders after one, as soon as there are any.
func (r *relay) wait(ctx context.Context, after int64) ([]Order, error) {
	r.mu.Lock()
	r.polls++
	r.mu.Unlock()
	defer func() { r.mu.Lock(); r.polls--; r.heard = time.Now(); r.mu.Unlock() }()
	end := time.After(pollFor)
	for {
		out := []Order{}
		r.mu.Lock()
		for _, o := range r.orders {
			if o.ID > after {
				out = append(out, o)
			}
		}
		more := r.more
		r.mu.Unlock()
		if len(out) > 0 {
			return out, nil
		}
		select {
		case <-more:
		case <-end:
			return out, nil
		case <-r.done:
			return nil, ErrNoPlay
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (r *relay) hear(a Answer) {
	r.mu.Lock()
	r.heard = time.Now()
	if s := a.Status; s != nil {
		r.hidden, r.counting = s.Hidden, s.Counting
		r.status = cast.Status{Player: s.Player, Ended: s.Ended, Position: max(s.Position, 0), At: time.Now(), Content: s.Content, Volume: s.Volume, Muted: s.Muted, Fixed: s.Fixed}
	}
	if ch := r.waiting[a.Done]; ch != nil {
		delete(r.waiting, a.Done)
		ch <- a.Error
	}
	r.mu.Unlock()
	if a.Gone {
		r.end(cast.ErrGone)
		return
	}
	if a.Status != nil {
		r.changed()
	}
	if len(a.Said) > 0 {
		r.said(a.Said)
	}
}

// Link is a TV that a browser or app is connected to by itself.
type Link struct {
	Name    string `json:"name"`
	Model   string `json:"model"`   // when it knows
	Host    string `json:"host"`    // the TV's address, when it knows
	Address string `json:"address"` // where it reaches seer itself, for without a public URL
	App     string `json:"app"`     // the player that runs there, when it isn't Google's
}

// Linked is what the browser or app needs to go on.
type Linked struct {
	Key    string `json:"key"`    // for the orders
	Device string `json:"device"` // the TV, among the others
}

// CastThrough plays something on the TV of a browser or app. It has to ask for
// orders right after this.
func (p *Player) CastThrough(ctx context.Context, u store.User, l Link, r Request) (Linked, error) {
	st := p.Settings().Play
	if !st.Enabled || !st.Cast {
		return Linked{}, ErrCastOff
	}
	key := newID()
	d := cast.Device{ID: "link-" + key[:12], Name: cmp.Or(strings.TrimSpace(l.Name), "TV"), Model: l.Model}.At(l.Host, 0)
	if d.Model == "" { // Chrome doesn't tell
		d.Model = d.Name
		for _, x := range p.Finder.Devices() {
			if x.Name == d.Name {
				d.Model = x.Model
			}
		}
	}
	c := p.newCasting(d, u, r)
	c.loading = true
	link := newRelay(key, u.ID, outside(l.Address), c)
	link.own = l.App != "" && l.App == p.ownApp()
	c.conn = link
	p.mu.Lock()
	p.casts[d.ID] = c
	p.mu.Unlock()
	go c.follow()
	go c.load(context.WithoutCancel(ctx), true)
	return Linked{key, d.ID}, nil
}

// outside is an address of seer that another device can use, or "".
func outside(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || u.Hostname() == "localhost" {
		return ""
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && ip.IsLoopback() {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func (p *Player) relay(u store.User, key string) (*relay, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.casts {
		conn, _ := c.link()
		if r := relayOf(conn); r != nil && r.key == key && r.owner == u.ID {
			return r, nil
		}
	}
	return nil, ErrNoPlay
}

// Orders waits for what a browser or app has to do on its TV after an order.
func (p *Player) Orders(ctx context.Context, u store.User, key string, after int64) ([]Order, error) {
	r, err := p.relay(u, key)
	if err != nil {
		return nil, err
	}
	return r.wait(ctx, after)
}

// Answered takes in what a browser or app says about its TV.
func (p *Player) Answered(u store.User, key string, a Answer) error {
	r, err := p.relay(u, key)
	if err != nil {
		return err
	}
	r.hear(a)
	return nil
}
