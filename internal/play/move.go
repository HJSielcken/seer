package play

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/store"
)

// A video moves to another device in one way, whatever the two devices are:
//
//  1. Somebody picks a device in the list. Where the video plays now, it pauses at once.
//  2. The new device gets the video, from where it is at that moment.
//  3. Only once it really plays there, the old one stops. Its last position is saved
//     first, and from then on only the new device says where the video is.
//
// So when the new device is off, can't play it or never answers, nothing is lost: the old one
// stays where it is, paused, and goes on when somebody presses Play there.
// seer does all of this itself: the device that asked may lose its connection.

var (
	// ErrMoved is what the old device hears when it tells where it is.
	ErrMoved     = errors.New("this goes on on another device")
	errOtherPick = errors.New("another device was chosen")
	errSame      = errors.New("it already plays there")
	errStopped   = errors.New("it was stopped there")
)

// The states of a move.
const (
	moveWaits  = "waiting"
	moveTap    = "tap" // the browser there wants somebody to press Play first
	moveDone   = "done"
	moveFailed = "failed"
)

const (
	answersIn = 8 * time.Second  // for a phone or browser that has seer open
	startsIn  = 75 * time.Second // for the video to play there: a TV may have to turn on
	tapIn     = 5 * time.Minute
)

const (
	forgetMove = 15 * time.Minute
	catchUp    = 5 // seconds that a device may be behind the old one
)

// Place is a device in a move.
type Place struct {
	TV     string `json:"device"` // among the TVs
	Screen string `json:"screen"` // among the phones and browsers that have seer open
	Play   string `json:"play"`   // a playback of the browser or app that asks
	Link   string `json:"link"`   // the app on an LG TV that asks, by the key of its orders
}

// MoveRequest is what the list of devices asks. Without From, a phone or browser starts
// what Wish says, as somebody pressed Play for it on another one. Without To, the device that asks
// starts the video itself: here, or on a TV that only it can reach.
type MoveRequest struct {
	From Place `json:"from"`
	To   Place `json:"to"`
	Wish Request
}

// Moving is how a move goes.
type Moving struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	To    string `json:"to,omitempty"` // the name of the new device
	// What plays, for the device that starts it itself.
	MediaID  int64   `json:"mediaId"`
	Season   int     `json:"season"`
	Episode  int     `json:"episode"`
	Stream   string  `json:"stream,omitempty"`
	Position float64 `json:"position"`
	Audio    int     `json:"audio"`
	Subtitle int     `json:"subtitle"`
}

type move struct {
	id   string
	user store.User
	from *casting // the TV it leaves, or
	tv   string   // the TV it goes to
	play string   // the playback it leaves

	mu     sync.Mutex
	wish   Request
	to     string
	state  string
	err    error
	called bool          // off, as they picked another device
	more   chan struct{} // closed and made again when the state changes
	at     time.Time
}

func (m *move) set(state string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state == moveDone || m.state == moveFailed || m.state == state {
		return
	}
	m.state, m.err = state, err
	close(m.more)
	m.more = make(chan struct{})
}

func (m *move) fail(err error) {
	if m != nil {
		m.set(moveFailed, err)
	}
}

func (m *move) done() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state == moveDone
}

func (m *move) news() (Moving, chan struct{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := Moving{ID: m.id, State: m.state, To: m.to, MediaID: m.wish.MediaID, Season: m.wish.Season, Episode: m.wish.Episode, Stream: m.wish.Stream, Audio: -1, Subtitle: -1}
	if m.err != nil {
		out.Error = m.err.Error()
	}
	if m.wish.Position != nil {
		out.Position = *m.wish.Position
	}
	if m.wish.Audio != nil {
		out.Audio = *m.wish.Audio
	}
	if m.wish.Subtitle != nil {
		out.Subtitle = *m.wish.Subtitle
	}
	return out, m.more
}

// now is where a playback is at this moment. A browser only tells it now and then.
func (s *session) now() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := s.Position
	if !s.paused {
		at += min(time.Since(s.seen), 2*saveEvery).Seconds()
	}
	if s.Duration > 0 {
		at = min(at, s.Duration)
	}
	return at
}

// pausesIn is how long a move waits for the old device to pause.
const pausesIn = 3 * time.Second

// pause has the video stand still where it plays now, so that it goes on from there. The
// player of a phone or browser that asks for the move itself already did that.
func (m *move) pause(ctx context.Context, p *Player) {
	ctx, cancel := context.WithTimeout(ctx, pausesIn)
	defer cancel()
	var err error
	if m.from != nil {
		if conn, _ := m.from.link(); conn != nil && conn.Status().Player != "PAUSED" {
			err = conn.Pause(ctx)
		}
	} else {
		p.mu.Lock()
		s := p.sessions[m.play]
		p.mu.Unlock()
		if s != nil && s.listens() && s.steer.Status().Player != "PAUSED" {
			err = s.steer.Pause(ctx)
		}
	}
	if err != nil {
		p.Log.Info("the old device did not pause for the new one", "err", err)
	}
}

// request is what the new device has to play: what plays on the old one now. When
// that is gone, it is what it was.
func (m *move) request(p *Player) Request {
	if c := m.from; c != nil { // paused, but somebody can go on or jump there meanwhile
		select {
		case <-c.over:
		default:
			c.mu.Lock()
			if c.s != nil && c.conn != nil {
				r := c.fromHere()
				r.Paused, r.like, r.Move = false, nil, ""
				m.mu.Lock()
				m.wish = r
				m.mu.Unlock()
			}
			c.mu.Unlock()
		}
	} else {
		p.mu.Lock()
		s := p.sessions[m.play]
		p.mu.Unlock()
		if s != nil {
			at := s.now()
			m.mu.Lock()
			m.wish.Position = &at
			m.mu.Unlock()
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.wish
}

// closed is for a player that somebody left while its video moves: that still goes on, from
// where they left.
func (p *Player) closed(s *session) {
	at := s.where()
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, m := range p.moves {
		if m.play == s.ID {
			m.mu.Lock()
			m.wish.Position = &at
			m.mu.Unlock()
		}
	}
}

// takesOver is for a player that starts its video again while that moves.
func (p *Player) takesOver(old, id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, m := range p.moves {
		if old != "" && m.play == old {
			m.play = id
		}
	}
}

func (p *Player) isMoved(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.moved[id]
	return ok
}

func (p *Player) move(id string) *move {
	if id == "" {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.moves[id]
}

// Move has a video go on on another device. It returns at once: Moved tells how it goes.
func (p *Player) Move(ctx context.Context, u store.User, r MoveRequest) (Moving, error) {
	m := &move{id: newID(), user: u, state: moveWaits, more: make(chan struct{}), at: time.Now()}
	if id, ok := strings.CutPrefix(r.From.TV, onScreen); ok { // the remote of a phone or browser asks
		s := p.playsOn(u, id)
		if s == nil {
			return Moving{}, ErrNoPlay
		}
		if r.To.Screen == id {
			return Moving{}, errSame
		}
		s.mu.Lock()
		on := s.Subtitle
		s.mu.Unlock()
		r.From, r.Wish.Subtitle = Place{Play: s.ID}, &on
	}
	starts := r.From == Place{}
	switch {
	case starts && r.To.Screen != "" && (r.Wish.MediaID > 0 || r.Wish.Stream != ""):
		m.wish = Request{MediaID: r.Wish.MediaID, Season: r.Wish.Season, Episode: r.Wish.Episode, Stream: r.Wish.Stream, Position: r.Wish.Position}
	case r.From.Play != "":
		s, err := p.find(u, r.From.Play)
		if err != nil {
			return Moving{}, err
		}
		m.play = s.ID
		// The browser knows better what is on: seer doesn't hear of every choice.
		m.wish = Request{MediaID: s.MediaID, Season: s.Season, Episode: s.Episode, Stream: s.Stream, Audio: r.Wish.Audio, Subtitle: r.Wish.Subtitle}
		if m.wish.Audio == nil && s.Audio >= 0 {
			m.wish.Audio = &s.Audio
		}
		if r.Wish.Position != nil {
			p.at(ctx, s, max(*r.Wish.Position, 0), r.Wish.Paused, false)
		}
	default:
		p.mu.Lock()
		c := p.casts[r.From.TV]
		for _, x := range p.casts {
			if conn, _ := x.link(); r.From.Link != "" && relayOf(conn) != nil && relayOf(conn).key == r.From.Link && relayOf(conn).owner == u.ID {
				c = x
			}
		}
		p.mu.Unlock()
		if c == nil {
			return Moving{}, ErrNoPlay
		}
		if conn, s := c.link(); conn == nil || s == nil {
			return Moving{}, errors.New("the TV is not ready yet")
		}
		if c.tv.ID == r.To.TV {
			return Moving{}, errSame
		}
		m.from = c
	}
	var screen *openScreen
	if r.To.Screen != "" {
		if screen = p.openScreen(u, r.To.Screen); screen == nil {
			return Moving{}, errNotOpen
		}
		m.to = screen.name()
	} else if d, ok := p.device(r.To.TV); ok {
		m.to = d.Name
	}
	m.tv = r.To.TV
	if !starts {
		m.pause(ctx, p)
	}
	wish := m.request(p)
	p.mu.Lock()
	var instead []*casting
	for _, x := range p.moves { // they picked another device while the first one starts
		if !starts && x.from == m.from && x.play == m.play {
			x.mu.Lock()
			x.called = x.state != moveDone
			x.mu.Unlock()
			x.fail(errOtherPick)
			if c := p.casts[x.tv]; c != nil && x.tv != m.tv && c.brings(x) {
				instead = append(instead, c)
			}
		}
	}
	p.moves[m.id] = m
	p.mu.Unlock()
	for _, c := range instead {
		go func() { _ = c.stop(context.WithoutCancel(ctx)) }()
	}
	switch {
	case screen != nil:
		go p.handTo(screen, m)
	case r.To.TV != "":
		who := u
		if m.from != nil { // it stays with who watches it
			m.from.mu.Lock()
			who = m.from.user
			m.from.mu.Unlock()
		}
		wish.Move = m.id
		if err := p.Cast(ctx, who, r.To.TV, wish); err != nil {
			m.fail(err)
			return Moving{}, err
		}
	}
	time.AfterFunc(startsIn, func() {
		if x, _ := m.news(); x.State == moveWaits {
			m.fail(fmt.Errorf("%s did not start the video", cmp.Or(m.to, "the other device")))
		}
	})
	time.AfterFunc(tapIn, func() { m.fail(errNotOpen) })
	out, _ := m.news()
	return out, nil
}

// Moved waits until a move is in another state than was, or for a while.
func (p *Player) Moved(ctx context.Context, u store.User, id, was string) (Moving, error) {
	m := p.move(id)
	if m == nil || m.user.ID != u.ID {
		return Moving{}, ErrNoPlay
	}
	end := time.After(pollFor)
	for {
		x, more := m.news()
		if x.State != was {
			return x, nil
		}
		select {
		case <-more:
		case <-end:
			return x, nil
		case <-ctx.Done():
			return x, ctx.Err()
		}
	}
}

// handOver is for when the video plays on the new device: it ends it on the old one.
// It gives where that was, and false when somebody chose another device meanwhile.
func (p *Player) handOver(ctx context.Context, m *move) (at float64, ok bool) {
	m.mu.Lock()
	called, done := m.called, m.state == moveDone
	if !called && !done {
		m.state, m.err = moveDone, nil // also when it seemed to fail before
		close(m.more)
		m.more = make(chan struct{})
	}
	m.mu.Unlock()
	if called {
		return 0, false
	}
	if done {
		return 0, true
	}
	p.Log.Info("it goes on on another device", "to", m.to, "user", m.user.Name)
	if m.from != nil {
		return m.from.leave(ctx), true
	}
	if m.play == "" {
		return 0, true // it played nowhere before
	}
	p.mu.Lock()
	s := p.sessions[m.play]
	p.moved[m.play] = time.Now()
	p.mu.Unlock()
	if s == nil {
		return 0, true
	}
	at = s.now()
	s.end()
	p.drop(s)
	return at, true
}

// end has nothing change where the video is any more: another device says that now.
func (s *session) end() { s.mu.Lock(); s.ended = true; s.mu.Unlock() }

// leave stops a TV whose video plays on another device. It gives where it was.
func (c *casting) leave(ctx context.Context) float64 {
	select {
	case <-c.over:
		return 0
	default:
	}
	c.mu.Lock()
	conn, s, loading := c.conn, c.s, c.loading
	c.mu.Unlock()
	at := 0.0
	if s != nil {
		at = s.where()
		if conn != nil && !loading && conn.Status().Player != "IDLE" {
			at = position(conn.Status())
			c.p.at(ctx, s, at, true, true)
		}
		s.end()
	}
	// The TV may take a while to answer, and the new device doesn't wait for that.
	go func() { _ = c.stop(context.WithoutCancel(ctx)) }()
	return at
}

// arrived ends the move that brought the video to this TV, once it plays here. It is
// false while it doesn't, or when it has to stop again.
func (c *casting) arrived(ctx context.Context) bool {
	c.mu.Lock()
	m, conn, s := c.move, c.conn, c.s
	c.mu.Unlock()
	if m == nil {
		return true
	}
	if st := conn.Status(); s == nil || st.Player != "PLAYING" || st.Content != s.URL {
		return false
	}
	c.mu.Lock()
	mine := c.move == m
	if mine {
		c.move = nil
	}
	c.mu.Unlock()
	if !mine {
		return false
	}
	if _, ok := c.p.handOver(ctx, m); !ok {
		s.end()
		go func() { _ = c.stop(context.WithoutCancel(ctx)) }()
		return false
	}
	return true
}

func (c *casting) brings(m *move) bool { c.mu.Lock(); defer c.mu.Unlock(); return c.move == m }

// gaveUp tells the device it came from that it doesn't play on this TV.
func (c *casting) gaveUp(err error) {
	c.mu.Lock()
	m := c.move
	c.mu.Unlock()
	m.fail(err)
}

// started takes in that a phone or browser plays what moved to it. It gives where to go
// on, or below zero when it is there already.
func (p *Player) started(ctx context.Context, s *session, r Report) (float64, error) {
	m := p.move(s.moved)
	if m == nil {
		return -1, nil
	}
	if r.Tap {
		m.set(moveTap, nil)
		return -1, nil
	}
	if !r.Plays {
		return -1, nil
	}
	at, ok := p.handOver(ctx, m)
	if !ok {
		s.end()
		p.drop(s)
		return -1, ErrMoved
	}
	if at > r.Position+catchUp {
		return at, nil
	}
	return -1, nil
}

func (p *Player) sweepMoves() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, m := range p.moves {
		if time.Since(m.at) > forgetMove {
			delete(p.moves, id)
		}
	}
	for id, t := range p.moved {
		if time.Since(t) > 12*time.Hour { // a browser that slept
			delete(p.moved, id)
		}
	}
}

// ---------------------------------------------------------------- phones and browsers

// A phone or browser that has seer open asks all the time whether something has to play
// there. That is how seer knows it is there, and how a video gets to it. Only who is
// signed in there sees it in the list.

var errNotOpen = errors.New("seer is no longer open there")

// Screen is a phone or browser in the list of devices.
type Screen struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Title  string `json:"title,omitempty"` // what it plays now
	Paused bool   `json:"paused,omitempty"`
}

// OpenOn is what a phone or browser says of itself.
type OpenOn struct {
	ID   string `json:"id"` // it made this up
	Name string `json:"name"`
	App  bool   `json:"app"`
	Kind string `json:"kind"` // Desktop for the app for Linux
	Got  string `json:"got"`  // the last move it took
	From From   `json:"-"`
}

type openScreen struct {
	OpenOn
	user string

	mu    sync.Mutex
	host  string // the name of the computer, when the network knows it
	polls int
	heard time.Time
	next  *move // to take
	taken time.Time
	got   chan struct{} // closed when it has that
	more  chan struct{}
}

func (s *openScreen) name() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host == "" {
		return cmp.Or(s.Name, "Browser")
	}
	return onHost(s.Name, s.host)
}

// here tells whether seer is open there.
func (s *openScreen) here() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.polls > 0 || time.Since(s.heard) < betweens
}

func (p *Player) openScreen(u store.User, id string) *openScreen {
	p.mu.Lock()
	s := p.open[u.ID+" "+id]
	p.mu.Unlock()
	if s == nil || !s.here() {
		return nil
	}
	return s
}

// Screens lists where somebody has seer open, but for the one that asks.
func (p *Player) Screens(u store.User, self string) []Screen {
	p.mu.Lock()
	type plays struct {
		title  string
		paused bool
	}
	list, on := []*openScreen{}, map[string]plays{}
	steered := p.steered(u)
	titleThere := func(s *session) plays { s.mu.Lock(); defer s.mu.Unlock(); return plays{s.Title, s.paused} }
	for _, s := range p.open {
		if s.user == u.ID && s.ID != self {
			list = append(list, s)
		}
	}
	for _, s := range p.sessions {
		s.mu.Lock()
		if s.TV == "" && s.from.Session != "" && time.Since(s.seen) < 3*saveEvery {
			on[s.from.Session] = plays{s.Title, s.paused}
		}
		s.mu.Unlock()
	}
	p.mu.Unlock()
	out := []Screen{}
	for _, s := range list {
		if s.here() {
			s.mu.Lock()
			from := s.From.Session
			s.mu.Unlock()
			x := on[from]
			if s := steered[s.ID]; s != nil {
				x = titleThere(s)
			}
			delete(steered, s.ID)
			out = append(out, Screen{s.ID, s.name(), s.kind(), x.title, x.paused})
		}
	}
	// One that plays on behind another tab or app doesn't wait for a video, and can be steered.
	for id, s := range steered {
		if x := titleThere(s); id != self {
			out = append(out, Screen{id, s.nameThere(), s.kind(), x.title, x.paused})
		}
	}
	slices.SortFunc(out, func(a, b Screen) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
	return out
}

func (s *openScreen) kind() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.App {
		return Android
	}
	if s.Kind == Desktop {
		return Desktop
	}
	return Browser
}

// Open is a phone or browser that waits for a video. It gets what to play, or nil when
// nobody wanted anything for a while.
func (p *Player) Open(ctx context.Context, u store.User, o OpenOn) (*Moving, error) {
	if !appOnTVID.MatchString(o.ID) {
		return nil, errControl
	}
	o.Name = Device{Name: o.Name}.name()
	key := u.ID + " " + o.ID
	p.mu.Lock()
	s := p.open[key]
	if s == nil || s.Name != o.Name || s.From != o.From {
		was := s
		s = &openScreen{OpenOn: o, user: u.ID, more: make(chan struct{})}
		if was == nil {
			p.open[key] = s
		} else { // it has another address now, and what it waits for stays
			was.mu.Lock()
			was.OpenOn = o
			was.mu.Unlock()
			s = was
		}
		if !o.App && o.Kind != Desktop { // those say it themselves
			go p.hostOf(o.From.Address, func(host string) { s.mu.Lock(); s.host = host; s.mu.Unlock() })
		}
	}
	p.mu.Unlock()
	s.mu.Lock()
	s.polls++
	if s.next != nil && o.Got == s.next.id {
		close(s.got)
		s.next = nil
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.polls--
		if ctx.Err() == nil {
			s.heard = time.Now()
		}
		s.mu.Unlock()
	}()
	end := time.NewTimer(pollFor)
	defer end.Stop()
	for {
		s.mu.Lock()
		m, more := s.next, s.more
		// The answer can get lost on its way, and then it asks again.
		if m != nil && time.Since(s.taken) > 2*time.Second {
			s.taken = time.Now()
			s.mu.Unlock()
			m.request(p)
			x, _ := m.news()
			return &x, nil
		}
		s.mu.Unlock()
		again := (<-chan time.Time)(nil)
		if m != nil {
			again = time.After(500 * time.Millisecond)
		}
		select {
		case <-more:
		case <-again:
		case <-end.C:
			return nil, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// handTo gives a phone or browser the video, and waits until it says that it has it.
func (p *Player) handTo(s *openScreen, m *move) {
	got := make(chan struct{})
	s.mu.Lock()
	was := s.next
	s.next, s.taken, s.got = m, time.Time{}, got
	close(s.more)
	s.more = make(chan struct{})
	s.mu.Unlock()
	was.fail(errOtherPick)
	select {
	case <-got:
	case <-time.After(p.answers):
		s.mu.Lock()
		if s.next == m {
			s.next = nil
		}
		s.mu.Unlock()
		m.fail(fmt.Errorf("%s did not answer. Is seer still open there?", s.name()))
	}
}

func (p *Player) sweepScreens() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for key, s := range p.open {
		s.mu.Lock()
		if s.polls == 0 && time.Since(s.heard) > time.Minute {
			delete(p.open, key)
		}
		s.mu.Unlock()
	}
}
