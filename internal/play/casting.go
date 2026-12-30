package play

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/cast"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/webos"
)

var (
	ErrNoTV    = errors.New("this TV can't be found now")
	ErrCastOff = errors.New("playing on a TV is turned off in the settings")
)

// TV is a TV to choose: a Chromecast, or an LG TV with seer's app.
type TV struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Model string `json:"model"`
	Kind  string `json:"kind"` // what plays there: webos or chromecast
	// Host is its address, by which the app knows a TV that it found itself.
	Host string `json:"host,omitempty"`
}

// Cast is what is on a TV.
type Cast struct {
	TV TV `json:"device"`
	// State is loading, buffering, playing or paused.
	State    string    `json:"state"`
	Position float64   `json:"position"`
	Volume   float64   `json:"volume"`
	Muted    bool      `json:"muted"`
	User     string    `json:"user"` // who started it
	Error    string    `json:"error"`
	Playback *Playback `json:"play"`
	// Allow is true while the TV asks whether seer may open its app there.
	Allow bool `json:"allow,omitempty"`
	// Counting is true while seer's own player counts down to the next episode.
	Counting bool `json:"counting,omitempty"`
	// Fixed is true when the volume can't change, as with an amplifier behind the TV.
	Fixed bool `json:"fixedVolume,omitempty"`
	// ByTV is true for what somebody started on the TV itself. The apps show that to
	// who connects with the TV.
	ByTV bool `json:"byTV,omitempty"`
}

// Casts is the state of everything that has to do with TVs.
type Casts struct {
	Devices []TV   `json:"devices"`
	Casts   []Cast `json:"casts"`
	// App is the ID of seer's own player, for who casts with Google's button.
	App string `json:"app,omitempty"`
	// Off is true when the settings don't allow TVs, so the apps don't offer them.
	Off bool `json:"off,omitempty"`
}

// casting is a TV that plays something, from the moment somebody picks it.
type casting struct {
	p    *Player
	tv   cast.Device
	user store.User

	work   sync.Mutex // one load at a time
	events chan struct{}
	over   chan struct{}
	once   sync.Once

	mu      sync.Mutex
	conn    screen
	s       *session
	ask     Request
	way     int // see sendBest
	loading bool
	allow   bool // the TV asks for permission
	byTV    bool // somebody started it on the TV itself
	error   string
	loaded  Style           // the style its subtitle files were made for
	heights int             // the subtitle it has for every height, see tvTracks
	delays  map[int]float64 // the delays its subtitle files were made with
	later   *time.Timer
	stayed  string // the session of which somebody watches the credits
	move    *move  // what brings the video here, until it plays
}

// keptCast is what it takes to find a TV again after a restart.
type keptCast struct {
	ID, Name, Model, Host string
	Port                  int
	User                  store.User
	Ask                   Request
	Way                   int
	Loaded                Style
	Heights               int
	Delays                map[int]float64
	Session               *session
	// Of a TV that a browser or app casts to.
	Key, Owner, Base string
	Own              bool   // it runs seer's own player
	LG               string // the ID of the LG TV whose app plays
	ByTV             bool
}

func (c *casting) current() *session { c.mu.Lock(); defer c.mu.Unlock(); return c.s }

func (c *casting) link() (screen, *session) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn, c.s
}

// TVs lists the TVs, and what is on them.
func (p *Player) TVs() Casts {
	out := Casts{Devices: []TV{}, Casts: []Cast{}}
	if st := p.Settings().Play; !st.Enabled || !st.Cast {
		out.Off = true
		return out
	}
	out.App = p.ownApp()
	out.Devices = p.devices()
	p.mu.Lock()
	list := make([]*casting, 0, len(p.casts))
	for _, c := range p.casts {
		list = append(list, c)
	}
	p.mu.Unlock()
	for _, c := range list {
		st := c.state()
		out.Casts = append(out.Casts, st)
		if conn, _ := c.link(); relayOf(conn) != nil {
			// To choose while it is on, in the place of the same TV.
			out.Devices = append(slices.DeleteFunc(out.Devices, func(d TV) bool {
				return d.ID == st.TV.ID || d.Host != "" && d.Host == st.TV.Host || st.TV.Host == "" && d.Name == st.TV.Name
			}), st.TV)
		}
	}
	return out
}

func (c *casting) state() Cast {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := Cast{TV: TV{c.tv.ID, c.tv.Name, c.p.modelOf(c.tv), c.kind(), c.tv.Host()}, State: "loading", User: c.user.Name, Error: c.error, Allow: c.allow, ByTV: c.byTV}
	if c.s != nil {
		pb := c.s.shown()
		out.Playback, out.Position = &pb, pb.Position
	}
	if c.conn != nil {
		st := c.conn.Status()
		out.Volume, out.Muted, out.Fixed = st.Volume, st.Muted, c.fixed(st)
		if !c.loading {
			out.Position = position(st)
			if out.Playback != nil && out.Playback.Duration > 0 {
				out.Position = min(out.Position, out.Playback.Duration)
			}
			switch st.Player {
			case "PLAYING", "PAUSED", "BUFFERING":
				out.State = strings.ToLower(st.Player)
			}
			out.Counting = c.counting(out.Position)
		}
	}
	return out
}

// shown is the playback for a remote: without the addresses, which are only for what plays it.
func (s *session) shown() Playback {
	s.mu.Lock()
	defer s.mu.Unlock()
	pb := s.Playback
	pb.URL = ""
	pb.Subtitles = append([]Track{}, pb.Subtitles...)
	for i := range pb.Subtitles {
		pb.Subtitles[i].URL = ""
	}
	return pb
}

// kind is what plays on the TV. c is locked.
func (c *casting) kind() string {
	if _, ok := c.conn.(*lgScreen); ok {
		return WebOS
	}
	if c.conn == nil {
		return c.p.kindOf(c.tv.Host())
	}
	return Chromecast
}

// position is where the video is now. The TV only says it now and then.
func position(st cast.Status) float64 {
	if st.Player == "PLAYING" && !st.At.IsZero() {
		return st.Position + time.Since(st.At).Seconds()
	}
	return st.Position
}

// Cast plays something on a TV. It returns at once: what comes of it is in TVs.
func (p *Player) Cast(ctx context.Context, u store.User, device string, r Request) error {
	st := p.Settings().Play
	if !st.Enabled || !st.Cast {
		return ErrCastOff
	}
	p.mu.Lock()
	c := p.casts[device]
	p.mu.Unlock()
	if c != nil {
		if conn, _ := c.link(); conn != nil {
			if s, ok := conn.(*lgScreen); ok && s.away() { // the app has to open again
				c.finish()
				c = nil
			}
		}
	}
	if c != nil {
		// The TV is on already: this takes the place of what it plays.
		c.gaveUp(errOtherPick)
		c.mu.Lock()
		c.user, c.ask, c.way, c.error, c.byTV, c.move = u, r, sendBest, "", false, p.move(r.Move)
		c.mu.Unlock()
		go c.load(context.WithoutCancel(ctx), true)
		return nil
	}
	d, ok := p.device(device)
	if !ok {
		return ErrNoTV
	}
	c = p.newCasting(d, u, r)
	c.loading = true
	p.mu.Lock()
	p.casts[device] = c
	p.mu.Unlock()
	go func() {
		ctx := context.WithoutCancel(ctx)
		if err := c.connect(ctx); err != nil {
			p.Log.Warn("can't reach the TV", "tv", d.Name, "err", err)
			c.fail(fmt.Errorf("can't reach %s. Is it on?", d.Name))
			return
		}
		go c.follow()
		c.load(ctx, true)
	}()
	return nil
}

func (p *Player) newCasting(d cast.Device, u store.User, r Request) *casting {
	return &casting{p: p, tv: d, user: u, ask: r, move: p.move(r.Move), events: make(chan struct{}, 1), over: make(chan struct{})}
}

func (c *casting) dial(ctx context.Context) (*cast.Conn, error) {
	return cast.Dial(ctx, c.tv.Address(), func(cast.Status) { c.happened() }, c.said)
}

// fixed tells whether the TV has a volume that can't change. A TV with an
// amplifier behind it may not say so, and then keeps the volume it has. Once
// that is another one, by its own remote, it can change again.
func (c *casting) fixed(st cast.Status) bool {
	at, ok := c.p.stuck.Load(c.tv.ID)
	return st.Fixed || ok && at == st.Volume
}

// volume asks for a volume and looks whether the TV does it.
func (c *casting) volume(ctx context.Context, conn screen, level float64) error {
	was := conn.Status().Volume
	if err := conn.Volume(ctx, level); err != nil {
		return c.refused(err, was)
	}
	if math.Abs(min(max(level, 0), 1)-was) < volumeStep {
		return nil // maybe less than its smallest step
	}
	for end := time.Now().Add(volumeTime); conn.Status().Volume == was; {
		if time.Now().After(end) {
			c.keeps(was, nil)
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	c.p.stuck.Delete(c.tv.ID)
	return nil
}

// refused is for a TV that says no to another volume, as an LG TV can with its sound on
// the optical output. That is no error: the remote then says that the volume is fixed.
func (c *casting) refused(err error, was float64) error {
	if !errors.Is(err, webos.ErrNo) {
		return err
	}
	c.keeps(was, err)
	return nil
}

func (c *casting) keeps(was float64, why error) {
	c.p.Log.Info("the TV doesn't change its volume", "tv", c.tv.Name, "volume", was, "err", why)
	c.p.stuck.Store(c.tv.ID, was)
}

const (
	volumeStep = .06
	volumeTime = 2 * time.Second // for the TV to do it
)

// happened has follow look at the TV.
func (c *casting) happened() {
	select {
	case c.events <- struct{}{}:
	default:
	}
}

func (c *casting) connect(ctx context.Context) error {
	if tv, ok := c.p.lg.at(c.tv.Host(), ""); ok {
		alive, cancel := c.alive(ctx)
		defer cancel()
		conn, err := c.inApp(alive, tv)
		switch {
		case err == nil:
			c.p.Log.Info("seer's app on the TV plays", "tv", c.tv.Name, "opened", conn.(*lgScreen).remote() != nil)
			return nil
		case alive.Err() != nil || c.tv.Port() == 0:
			return err
		}
		c.p.Log.Warn("seer's app on the TV can't play this, so it goes over Google Cast", "tv", c.tv.Name, "err", err)
	}
	conn, err := c.launch(ctx)
	if err != nil {
		return err
	}
	c.p.Log.Info("connected with the TV", "tv", c.tv.Name, "own player", conn.Own())
	c.mu.Lock()
	c.conn = conn
	c.mu.Unlock()
	return nil
}

// address is where the TV reaches seer. A TV in the server's network uses the
// server, and every other the public address.
func (p *Player) address(tv string) (string, error) {
	if conn, err := net.Dial("udp4", net.JoinHostPort(tv, "9")); err == nil {
		own := conn.LocalAddr().(*net.UDPAddr).IP.To4()
		conn.Close()
		there := net.ParseIP(tv).To4()
		_, port, err := net.SplitHostPort(p.Listen)
		if own != nil && there != nil && err == nil && (own.Mask(net.CIDRMask(24, 32)).Equal(there.Mask(net.CIDRMask(24, 32)))) {
			return "http://" + net.JoinHostPort(own.String(), port), nil
		}
	}
	if a := strings.TrimRight(p.Settings().Notify.SeerURL, "/"); a != "" {
		return a, nil
	}
	return "", errors.New("fill in the public URL, under Settings, General")
}

// load sends what c.ask says to the TV. When the TV can't play it, it gets a
// version that is easier.
func (c *casting) load(ctx context.Context, save bool) {
	c.work.Lock()
	defer c.work.Unlock()
	c.mu.Lock()
	c.loading, c.error = true, ""
	old, conn, u, r, m := c.s, c.conn, c.user, c.ask, c.move
	c.mu.Unlock()
	if conn == nil {
		return
	}
	if old != nil && save {
		c.p.at(ctx, old, position(conn.Status()), true, true)
	}
	base, err := c.p.address(c.tv.Host())
	if _, ok := conn.(*lgScreen); ok {
		base, err = "", nil // the page is from seer
	} else if r := relayOf(conn); r != nil && err != nil && r.base != "" {
		base, err = r.base, nil
	}
	if err != nil {
		c.fail(err)
		return
	}
	if m != nil { // where it plays now, it went on while this TV got ready
		r = m.request(c.p)
	}
	for {
		c.mu.Lock()
		way := c.way
		c.mu.Unlock()
		r.Device, r.plain = c.playable(way), !conn.Own()
		if r.Stream != "" {
			r.Device.pieces, r.Device.Redraw = r.Device.pieces || way >= sendStereo, way >= sendSafe
		}
		s, err := c.p.start(ctx, u, r, c.tv.Name, base)
		if err == nil {
			if way > sendBest && s.Converts != "" {
				s.Details.Reasons = append([]Reason{tvRefused(s.On)}, s.Details.Reasons...)
			}
			// From here the page shows the new one, also while the TV gets ready.
			c.mu.Lock()
			c.s = s
			c.mu.Unlock()
			if r := relayOf(conn); r != nil {
				r.s.Store(s)
			}
			if old != nil {
				c.p.drop(old)
			}
			old = s
			err = c.send(ctx, conn, s, r.Paused, way)
			if errors.Is(err, cast.ErrLoad) && nextWay(way, s) < sendWays {
				c.p.Log.Warn("the TV can't play this, trying a simpler version", "tv", c.tv.Name, "model", c.tv.Model, "title", s.Title, "way", way, "err", err)
				c.next(way, s)
				at := s.where()
				if r.Position = &at; m != nil {
					r = m.request(c.p)
				}
				continue
			}
		}
		if err != nil {
			c.fail(err)
			return
		}
		c.mu.Lock()
		c.loading = false
		c.mu.Unlock()
		c.arrived(ctx)
		c.p.keepCasts()
		return
	}
}

func (c *casting) next(way int, s *session) {
	c.mu.Lock()
	c.way = nextWay(way, s)
	c.mu.Unlock()
}

func (c *casting) send(ctx context.Context, conn screen, s *session, paused bool, way int) error {
	v := cast.Video{URL: s.URL, Type: s.Type, Title: s.Title, Subtitle: s.Line, Start: s.Position, Duration: s.Duration, Paused: paused, Style: s.Style.tvStyle()}
	if s.Poster != "" {
		v.Image = "https://image.tmdb.org/t/p/w500" + s.Poster
	}
	if conn.Own() {
		own := s.own()
		own.ByPage = way == sendSafe
		own.Public = strings.TrimRight(c.p.Settings().Notify.SeerURL, "/")
		v.Own = own
		return conn.Load(ctx, v)
	}
	v.Tracks = tvTracks(s, s.Style)
	delays := map[int]float64{}
	for _, t := range s.subtitles() {
		delays[t.Index] = t.Delay
	}
	v.Active = trackID(s, s.Subtitle, s.Subtitle, s.Style, s.Style, delays)
	c.mu.Lock()
	c.loaded, c.heights, c.delays = s.Style, s.Subtitle, delays
	c.mu.Unlock()
	return conn.Load(ctx, v)
}

// tvTracks are the subtitles for the TV. The one that is on is there once for
// each height (see nearest) and for a number of delays, the others only as they
// are now.
func tvTracks(s *session, st Style) []cast.Track {
	var out []cast.Track
	for i, t := range s.subtitles() {
		if t.Image {
			continue
		}
		add := func(id, position int, delay float64) {
			out = append(out, cast.Track{ID: id, Name: t.Name, Language: t.Lang,
				URL: fmt.Sprintf("%s?position=%d&size=%d&delay=%g", t.URL, position, st.Size, delay)})
		}
		add(i*100+100, st.Position, t.Delay)
		if t.Index == s.Subtitle {
			for p := 0; p <= maxPosition; p += stepPosition {
				add(i*100+101+p, p, t.Delay)
			}
			for n := -delaySteps; n <= delaySteps; n++ {
				if d := t.Delay + float64(n)/delaysASecond; n != 0 && math.Abs(d) < maxDelay+.5/delaysASecond {
					add(i*100+152+delaySteps+n, st.Position, cleanDelay(d))
				}
			}
		}
	}
	return out
}

// trackID finds the track for a subtitle in a style, among those the TV got: 0
// for none, -1 when it has to load again for it. heights is the one it got for
// every height, delays are those it got them with.
func trackID(s *session, index, heights int, want, loaded Style, delays map[int]float64) int {
	for i, t := range s.subtitles() {
		if t.Index != index || t.Image {
			continue
		}
		later := int(math.Round((t.Delay - delays[index]) * delaysASecond))
		if later != 0 {
			if want.sameFiles(loaded) && index == heights && max(later, -later) <= delaySteps {
				return i*100 + 152 + delaySteps + later
			}
			return -1
		}
		if want.sameFiles(loaded) {
			return i*100 + 100
		}
		if p, ok := nearest(want, loaded, s.Bars.onScreen(s.Width, s.Height)); ok && t.Index == heights {
			return i*100 + 101 + p
		}
		return -1
	}
	return 0
}

// follow keeps up with the TV until it is over.
func (c *casting) follow() {
	t := time.NewTicker(saveEvery)
	defer t.Stop()
	for {
		conn, _ := c.link()
		select {
		case <-c.over:
			return
		case <-c.events:
			c.changed()
		case <-t.C:
			ctx, cancel := context.WithTimeout(context.Background(), saveEvery)
			_ = conn.Refresh(ctx)
			cancel()
			c.changed()
		case <-conn.Done():
			if st := conn.Status(); relayOf(conn) != nil && errors.Is(conn.Err(), cast.ErrGone) && (st.Player == "PLAYING" || st.Player == "PAUSED") {
				if s := c.current(); s != nil && st.Content == s.URL {
					c.p.at(context.Background(), s, position(st), true, true)
				}
			}
			if errors.Is(conn.Err(), cast.ErrGone) || !c.reconnect() {
				c.finish()
				return
			}
		}
	}
}

// changed looks at what the TV does now.
func (c *casting) changed() {
	c.mu.Lock()
	loading, conn, s, way := c.loading, c.conn, c.s, c.way
	c.mu.Unlock()
	if loading || s == nil {
		return
	}
	ctx := context.Background()
	st := conn.Status()
	if st.Content != "" && st.Content != s.URL {
		c.finish() // somebody else plays something with the same player
		return
	}
	if st.Player != "IDLE" {
		if !c.arrived(ctx) {
			return // the device it comes from says where it is
		}
		c.p.at(ctx, s, position(st), st.Player == "PAUSED", false)
		return
	}
	switch st.Ended {
	case "ERROR":
		// It began, and then came something the TV can't play.
		if nextWay(way, s) < sendWays {
			c.p.Log.Warn("the TV stopped with an error, trying a simpler version", "tv", c.tv.Name, "title", s.Title, "way", way)
			c.next(way, s)
			c.again(nil)
			return
		}
		c.fail(cast.ErrLoad)
	case "FINISHED":
		c.p.at(ctx, s, s.Duration, true, true)
		if s.Next == nil {
			_ = c.stop(ctx)
			return
		}
		c.toNext()
	case "CANCELLED", "INTERRUPTED":
		c.finish()
	}
}

// again loads the same title where it is now, with other choices.
func (c *casting) again(change func(*Request)) {
	c.mu.Lock()
	r := c.fromHere()
	if change != nil {
		change(&r)
	}
	c.ask, c.loading = r, true
	c.mu.Unlock()
	go c.load(context.Background(), false)
}

// fromHere asks for what plays now, from where it is. The caller has c.mu.
func (c *casting) fromHere() Request {
	s, r := c.s, c.ask
	st := c.conn.Status()
	at := position(st)
	if st.Player == "IDLE" || c.loading {
		at = s.where()
	}
	r.Season, r.Episode, r.Position, r.Audio, r.Subtitle, r.Quality = s.Season, s.Episode, &at, &s.Audio, &s.Subtitle, s.Quality
	if s.Audio < 0 {
		r.Audio = nil
	}
	r.Paused = st.Player == "PAUSED"
	return r
}

func (c *casting) toNext() {
	c.mu.Lock()
	s, r := c.s, c.ask
	zero := 0.0
	r.Season, r.Episode, r.Position, r.Paused = s.Next.Season, s.Next.Episode, &zero, false
	// The same languages. The tracks have other numbers in another file.
	lang := func(l []Track, index int) *string { t, _ := byIndex(l, index); return &t.Lang }
	was, _ := byIndex(s.subtitles(), s.Subtitle)
	// One that was on by itself says nothing about the next episode, which may
	// have a better one.
	usual, ok := byLang(s.subtitles(), was.Lang)
	picked, byHand := c.p.chosen(context.Background(), s, s.subtitles())
	r.like, r.usual = &was, ok && usual.Index == s.Subtitle && !(byHand && picked == s.Subtitle)
	r.AudioLang, r.SubtitleLang, r.Audio, r.Subtitle, r.Quality = lang(s.AudioTracks, s.Audio), lang(s.subtitles(), s.Subtitle), nil, nil, s.Quality
	c.ask, c.loading = r, true
	c.mu.Unlock()
	go c.load(context.Background(), false)
}

// reconnect finds the TV again after the connection broke. What plays goes on
// without seer.
func (c *casting) reconnect() bool {
	if conn, _ := c.link(); relayOf(conn) != nil {
		return false
	}
	for _, wait := range []time.Duration{0, 2, 5, 10, 20, 30} {
		select {
		case <-c.over:
			return false
		case <-time.After(wait * time.Second):
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		conn, err := c.dial(ctx)
		if err != nil {
			cancel()
			continue
		}
		runs, err := conn.Join(ctx, cast.GooglePlayer, cmp.Or(c.p.ownApp(), cast.GooglePlayer))
		cancel()
		s := c.current()
		if err != nil || !runs || s == nil || conn.Status().Content != s.URL {
			conn.Close()
			if err != nil {
				continue
			}
			return false // the TV does something else now
		}
		c.mu.Lock()
		c.conn = conn
		c.mu.Unlock()
		return true
	}
	return false
}

// fail shows for a while why it doesn't play.
func (c *casting) fail(err error) {
	c.gaveUp(err)
	c.p.Log.Warn("playing on a TV failed", "tv", c.tv.Name, "model", c.tv.Model, "address", c.tv.Address(), "err", err)
	c.mu.Lock()
	c.error = err.Error()
	conn, byTV, r := c.conn, c.byTV, c.ask
	c.mu.Unlock()
	if byTV { // who is in front of the TV sees it there, and can try again
		go func() {
			_ = conn.Say(context.Background(), map[string]any{"type": "FAILED", "error": err.Error(), "mediaId": r.MediaID, "season": r.Season, "episode": r.Episode})
		}()
	}
	time.AfterFunc(15*time.Second, func() {
		c.mu.Lock()
		still := c.error != ""
		c.mu.Unlock()
		if still {
			_ = c.stop(context.Background())
		}
	})
}

// finish forgets the TV. It leaves alone what is on it.
func (c *casting) finish() {
	c.once.Do(func() {
		close(c.over)
		c.gaveUp(errStopped)
		conn, s := c.link()
		c.p.mu.Lock()
		if c.p.casts[c.tv.ID] == c {
			delete(c.p.casts, c.tv.ID)
		}
		c.p.mu.Unlock()
		if conn != nil {
			conn.Close()
		}
		if s != nil {
			c.p.drop(s)
		}
		c.p.keepCasts()
	})
}

func (c *casting) stop(ctx context.Context) error {
	conn, s := c.link()
	if conn != nil {
		c.mu.Lock()
		loading := c.loading
		c.mu.Unlock()
		if st := conn.Status(); s != nil && !loading && st.Player != "IDLE" {
			c.p.at(ctx, s, position(st), true, true)
		}
		_ = conn.Stop(ctx)
	}
	c.finish()
	return nil
}

// Control is a button on the remote.
type Control struct {
	Position *float64 `json:"position"`
	Volume   *float64 `json:"volume"`
	Muted    *bool    `json:"muted"`
	Audio    *int     `json:"audio"`
	Subtitle *int     `json:"subtitle"`
	Quality  *string  `json:"quality"`
	Style    *Style   `json:"style"`
	Delay    *float64 `json:"delay"` // of Subtitle
	Key      string   `json:"key"`   // see Changed
	Same     bool     `json:"same"`
	Stream   string   `json:"stream"` // another torrent, in place of the one that plays
}

var errControl = errors.New("seer doesn't know that button")

// Control does something with what is on a TV.
func (p *Player) Control(ctx context.Context, device, action string, v Control) error {
	p.mu.Lock()
	c := p.casts[device]
	p.mu.Unlock()
	if c == nil {
		return ErrNoPlay
	}
	return c.control(ctx, action, v)
}

func (c *casting) control(ctx context.Context, action string, v Control) error {
	if action == "stop" {
		return c.stop(ctx)
	}
	conn, s := c.link()
	if conn == nil || s == nil {
		return errors.New("the TV is not ready yet")
	}
	switch action {
	case "play":
		if lg, ok := conn.(*lgScreen); ok && lg.away() {
			return c.reopen(ctx)
		}
		return conn.Play(ctx)
	case "pause":
		return conn.Pause(ctx)
	case "seek":
		if v.Position == nil {
			return errControl
		}
		return conn.Seek(ctx, min(max(*v.Position, 0), max(s.Duration-2, 0)))
	case "volume":
		if v.Volume == nil {
			return errControl
		}
		return c.volume(ctx, conn, *v.Volume)
	case "mute":
		was := conn.Status().Volume
		return c.refused(conn.Mute(ctx, v.Muted != nil && *v.Muted), was)
	case "next":
		if s.Next == nil {
			return errors.New("there is no next episode")
		}
		c.goOn(ctx)
		return nil
	case "stay":
		if !conn.Own() {
			return errControl
		}
		c.mu.Lock()
		c.stayed = s.ID
		c.mu.Unlock()
		return conn.Say(ctx, map[string]any{"type": "STAY"})
	case "tracks":
		return c.tracks(ctx, v)
	case "torrent":
		return c.torrent(ctx, s, v.Stream)
	case "subtitles":
		return c.resubtitle(ctx, Changed{Key: v.Key, Same: v.Same})
	case "style":
		if v.Style == nil {
			return errControl
		}
		return c.restyle(ctx, *v.Style)
	case "delay":
		if v.Delay == nil || v.Subtitle == nil {
			return errControl
		}
		if err := c.p.setDelay(ctx, s, Delay{*v.Subtitle, *v.Delay}); err != nil {
			return err
		}
		c.p.keepCasts()
		return c.redraw(ctx)
	}
	return errControl
}

// tracks changes the sound, the subtitle or the quality. Only another subtitle
// goes without loading the video again.
func (c *casting) tracks(ctx context.Context, v Control) error {
	conn, s := c.link()
	if v.Subtitle != nil {
		c.p.pick(ctx, s, *v.Subtitle)
	}
	if v.Audio != nil && *v.Audio != s.Audio || v.Quality != nil && *v.Quality != s.Quality {
		c.again(func(r *Request) {
			if v.Audio != nil {
				r.Audio = v.Audio
			}
			if v.Subtitle != nil {
				r.Subtitle = v.Subtitle
			}
			r.Quality = cmp.Or(value(v.Quality), r.Quality)
		})
		return nil
	}
	if v.Subtitle == nil || *v.Subtitle == s.Subtitle {
		return nil
	}
	was, _ := byIndex(s.subtitles(), s.Subtitle)
	to, _ := byIndex(s.subtitles(), *v.Subtitle)
	c.mu.Lock()
	id := trackID(s, *v.Subtitle, c.heights, s.Style, c.loaded, c.delays)
	c.mu.Unlock()
	own := conn.Own()
	// Google's player has the text from before an edit.
	if was.Image || to.Image || !own && (id < 0 || *v.Subtitle >= 0 && s.edited()) {
		c.again(func(r *Request) { r.Subtitle = v.Subtitle })
		return nil
	}
	if !own {
		if err := conn.Tracks(ctx, id, s.Style.tvStyle()); err != nil {
			return err
		}
	}
	s.mu.Lock()
	s.Subtitle = *v.Subtitle
	s.mu.Unlock()
	if own {
		if err := s.show(ctx, conn); err != nil {
			return err
		}
	}
	c.p.keepCasts()
	return nil
}

// torrent goes on with another torrent, from where it is. One that the TV can't play
// changes nothing.
func (c *casting) torrent(ctx context.Context, s *session, id string) error {
	st, err := c.p.another(ctx, s, id, c.playable(sendBest), false, c.tv.Name)
	if err != nil {
		return err
	}
	lang := func(l []Track, index int) *string { t, _ := byIndex(l, index); return &t.Lang }
	c.mu.Lock()
	c.way = sendBest
	c.mu.Unlock()
	c.again(func(r *Request) {
		t := st.Source.Title
		r.Stream, r.MediaID, r.Season, r.Episode, r.Paused = st.ID, t.MediaID, t.Season, t.Episode, false
		// The tracks have other numbers in another file.
		r.AudioLang, r.SubtitleLang, r.Audio, r.Subtitle = lang(s.AudioTracks, s.Audio), lang(s.subtitles(), s.Subtitle), nil, nil
		r.Quality = ""
	})
	return nil
}

func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// restyle changes the size, place and look of the subtitles, for whoever started the
// video.
func (c *casting) restyle(ctx context.Context, want Style) error {
	c.mu.Lock()
	u := c.user
	s := c.s
	c.mu.Unlock()
	s.mu.Lock()
	want.Look = want.Look.or(s.Style.Look)
	s.mu.Unlock()
	want, err := c.p.SetStyle(ctx, u, want)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.Style = want
	s.mu.Unlock()
	return c.redraw(ctx)
}

// redraw shows the subtitle with the style and the delay it has now. Most of it
// goes at once. What the TV has no file for waits until you stop pressing, as
// the video starts again for it.
func (c *casting) redraw(ctx context.Context) error {
	conn, s := c.link()
	if conn.Own() {
		return s.show(ctx, conn)
	}
	s.mu.Lock()
	on, want := s.Subtitle, s.Style
	s.mu.Unlock()
	c.mu.Lock()
	if c.later != nil {
		c.later.Stop()
		c.later = nil
	}
	id := trackID(s, on, c.heights, want, c.loaded, c.delays)
	if id < 0 {
		c.later = time.AfterFunc(1500*time.Millisecond, func() { c.again(nil) })
	}
	c.mu.Unlock()
	if id < 0 {
		return nil
	}
	return conn.Tracks(ctx, id, want.tvStyle())
}

// keepCasts remembers what is on the TVs, for after a restart.
func (p *Player) keepCasts() {
	p.mu.Lock()
	list := []keptCast{}
	for _, c := range p.casts {
		c.mu.Lock()
		if c.s != nil && !c.loading {
			k := keptCast{ID: c.tv.ID, Name: c.tv.Name, Model: c.tv.Model, Host: c.tv.Host(), Port: c.tv.Port(), User: c.user, Ask: c.ask,
				Way: c.way, Loaded: c.loaded, Heights: c.heights, Delays: c.delays, Session: c.s.kept(), ByTV: c.byTV}
			if lg, ok := c.conn.(*lgScreen); ok {
				k.LG = lg.id
			}
			if r := relayOf(c.conn); r != nil {
				k.Key, k.Owner, k.Base, k.Own = r.key, r.owner, r.base, r.own
			}
			list = append(list, k)
		}
		c.mu.Unlock()
	}
	p.mu.Unlock()
	var v any
	if len(list) > 0 {
		v = list
	}
	if err := p.Store.KeepPlayState(context.Background(), "casts", v); err != nil {
		p.Log.Warn("remember what is on the TVs", "err", err)
	}
}

// resume goes on with what was on the TVs before seer restarted. The
// addresses the TVs have keep working right away.
func (p *Player) resume(ctx context.Context) {
	var list []keptCast
	if err := p.Store.PlayState(ctx, "casts", &list); err != nil {
		p.Log.Warn("read what was on the TVs", "err", err)
	}
	for _, k := range list {
		if k.Session == nil || k.Session.Stream != "" { // seer lost what came in of a torrent
			continue
		}
		c := p.newCasting(cast.Device{ID: k.ID, Name: k.Name, Model: k.Model}.At(k.Host, k.Port), k.User, k.Ask)
		c.s, c.way, c.loaded, c.heights, c.delays, c.byTV = k.Session, k.Way, k.Loaded, k.Heights, k.Delays, k.ByTV
		if k.Key != "" { // the browser or app goes on asking for orders
			r := newRelay(k.Key, k.Owner, k.Base, c)
			r.own = k.Own
			r.status = cast.Status{Player: "PLAYING", Position: k.Session.Position, At: time.Now(), Content: k.Session.URL}
			r.s.Store(k.Session)
			c.conn = r
			if k.LG != "" {
				s := c.newLG(r, k.LG, nil)
				c.conn = s
				if tv, ok := p.lg.at("", k.LG); ok && tv.Key != "" {
					go c.followLG(s, tv)
				}
			}
		}
		p.mu.Lock()
		p.casts[k.ID], p.sessions[k.Session.ID] = c, k.Session
		p.mu.Unlock()
		if k.Key != "" {
			go c.follow()
			continue
		}
		go func() {
			if c.reconnect() {
				p.Log.Info("still on the TV", "tv", k.Name, "title", k.Session.Title)
				c.follow()
				return
			}
			c.finish()
		}()
	}
}
