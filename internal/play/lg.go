package play

import (
	"context"
	"errors"
	"net"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/cast"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/webos"
)

// An LG TV with seer's app on it plays with that instead of with Google's player:
// LG's own player takes the original file. The app tells seer that it is open and
// waits for something to play, and seer opens it over the network when it isn't
// (internal/webos). After that it is as a browser that casts by itself, see relay.
//
// Such a TV mostly has Google Cast too. It is one TV to whoever chooses: the app
// says at which address it is, and that is where the Chromecast is.

const (
	lgApp     = "nl.sielcken.seer"
	lgPrefix  = "lg-" // of the ID of a TV that has no Google Cast
	lgName    = "LG TV"
	betweens  = 3 * time.Second     // the app asks again within this
	askAgain  = 30 * 24 * time.Hour // after somebody said no on the TV
	forgetApp = 180 * 24 * time.Hour
)

// lgOpens is how long the app may take: the TV turns on, and the app looks for seer.
var lgOpens = 40 * time.Second

var errAppAway = errors.New("seer's app on the TV did not open")

// AppOnTV is what the app on an LG TV says of itself.
type AppOnTV struct {
	ID        string   `json:"id"`        // it made this up, to know it by at another address
	Addresses []string `json:"addresses"` // of the TV in its network
	Device    Device   `json:"device"`
	Model     string   `json:"model"`
	Less      Device   `json:"less"` // what surely plays, for a video that didn't start
}

// lgTV is a TV that has the app. What has a capital is kept in the database.
type lgTV struct {
	ID, Host     string
	Key          string // from the TV, for opening the app
	Model        string
	Device, Less Device
	Seen         time.Time // the app was open
	Refused      time.Time

	open    []*lgWait
	heard   time.Time // the app asked for something to play
	failed  time.Time // it could not be opened
	answers time.Time // the TV is on, as far as seer knows
}

// lgWait is the app that waits for something to play.
type lgWait struct {
	user string
	key  chan string
}

// lgTVs are the TVs with the app.
type lgTVs struct {
	mu   sync.Mutex
	list []*lgTV
	port string
}

func (l *lgTVs) hosts() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []string{}
	for _, t := range l.list {
		out = append(out, t.Host)
	}
	return out
}

// at gives a copy of what is known of the TV at an address, or of one by its ID.
func (l *lgTVs) at(host, id string) (lgTV, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, t := range l.list {
		if host != "" && t.Host == host || id != "" && t.ID == id {
			return *t, true
		}
	}
	return lgTV{}, false
}

// change does something with the TV itself.
func (l *lgTVs) change(id string, does func(*lgTV)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, t := range l.list {
		if t.ID == id {
			does(t)
		}
	}
}

func (p *Player) keepLGs() {
	p.lg.mu.Lock()
	list := []lgTV{}
	for _, t := range p.lg.list {
		list = append(list, lgTV{ID: t.ID, Host: t.Host, Key: t.Key, Model: t.Model, Device: t.Device, Less: t.Less, Seen: t.Seen, Refused: t.Refused})
	}
	p.lg.mu.Unlock()
	if err := p.Store.KeepPlayState(context.Background(), "lg", list); err != nil {
		p.Log.Warn("remember the LG TVs", "err", err)
	}
}

func (p *Player) readLGs(ctx context.Context) {
	var list []*lgTV
	if err := p.Store.PlayState(ctx, "lg", &list); err != nil {
		p.Log.Warn("read the LG TVs", "err", err)
	}
	list = slices.DeleteFunc(list, func(t *lgTV) bool { return time.Since(t.Seen) > forgetApp })
	p.lg.mu.Lock()
	defer p.lg.mu.Unlock()
	for _, t := range list { // an app may have been quicker than this
		if !slices.ContainsFunc(p.lg.list, func(x *lgTV) bool { return x.ID == t.ID }) {
			p.lg.list = append(p.lg.list, t)
		}
	}
}

// watchLGs looks which TVs are on that have no Google Cast to tell it.
func (p *Player) watchLGs(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		if st := p.Settings().Play; st.Enabled && st.Cast {
			for _, host := range p.lg.hosts() {
				if _, ok := p.castAt(host); ok {
					continue
				}
				conn, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(host, p.lg.port))
				if err != nil {
					continue
				}
				conn.Close()
				if tv, ok := p.lg.at(host, ""); ok {
					p.lg.change(tv.ID, func(t *lgTV) { t.answers = time.Now() })
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// castAt is the Chromecast at an address.
func (p *Player) castAt(host string) (cast.Device, bool) {
	for _, d := range p.Finder.Devices() {
		if d.Host() == host {
			return d, true
		}
	}
	return cast.Device{}, false
}

// kindOf is what would play on the TV at an address.
func (p *Player) kindOf(host string) string {
	if _, ok := p.lg.at(host, ""); ok {
		return WebOS
	}
	return Chromecast
}

// modelOf is the model of a TV, which one that seer has by its address often only
// tells its app.
func (p *Player) modelOf(d cast.Device) string {
	if t, ok := p.lg.at(d.Host(), ""); ok && t.Model != "" {
		return t.Model
	}
	return d.Model
}

// devices are the TVs to choose from, each once: the Chromecasts, and the LG TVs
// with seer's app that aren't one.
func (p *Player) devices() []TV {
	out := []TV{}
	for _, d := range p.Finder.Devices() {
		tv := TV{d.ID, d.Name, p.modelOf(d), p.kindOf(d.Host()), d.Host()}
		if _, ok := p.lg.at(d.Host(), ""); ok && d.Name == d.Host() {
			tv.Name = lgName // it only took a connection
		}
		out = append(out, tv)
	}
	p.lg.mu.Lock()
	defer p.lg.mu.Unlock()
	for _, t := range p.lg.list {
		on := len(t.open) > 0 || time.Since(t.heard) < betweens || time.Since(t.answers) < 100*time.Second
		if on && !slices.ContainsFunc(out, func(d TV) bool { return d.Host == t.Host }) {
			out = append(out, TV{lgPrefix + t.ID, lgName, t.Model, WebOS, t.Host})
		}
	}
	return out
}

// device finds a TV that somebody chose.
func (p *Player) device(id string) (cast.Device, bool) {
	if d, ok := p.Finder.Device(id); ok {
		return d, true
	}
	if len(id) > len(lgPrefix) && id[:len(lgPrefix)] == lgPrefix {
		if t, ok := p.lg.at("", id[len(lgPrefix):]); ok {
			if d, ok := p.castAt(t.Host); ok { // it turned out to be a Chromecast as well
				return d, true
			}
			return cast.Device{ID: id, Name: lgName}.At(t.Host, 0), true
		}
	}
	return cast.Device{}, false
}

var appOnTVID = regexp.MustCompile(`^[0-9a-z]{16,64}$`)

// lgHost is the address of the TV that its app is on. from is where the call came from.
func (p *Player) lgHost(a AppOnTV, from string) string {
	hosts := []string{}
	for _, x := range a.Addresses {
		if ip := net.ParseIP(x).To4(); ip != nil && (ip.IsPrivate() || ip.IsLoopback()) {
			hosts = append(hosts, ip.String())
		}
	}
	// Behind a proxy it is that of the proxy, where no TV is.
	for _, h := range append(slices.Clone(hosts), from) {
		if _, ok := p.castAt(h); ok {
			return h
		}
	}
	if len(hosts) > 0 {
		return hosts[0]
	}
	return ""
}

// meet takes in what the app on an LG TV says of itself, and gives the address of
// the TV.
func (p *Player) meet(a AppOnTV, from string) (string, error) {
	if st := p.Settings().Play; !st.Enabled || !st.Cast {
		return "", ErrCastOff
	}
	if !appOnTVID.MatchString(a.ID) {
		return "", errControl
	}
	host := p.lgHost(a, from)
	if host == "" {
		return "", errors.New("seer doesn't know at which address this TV is")
	}
	a.Device, a.Less = a.Device.clean(), a.Less.clean()
	a.Device.OpenLink, a.Less.OpenLink = true, true
	p.lg.mu.Lock()
	i := slices.IndexFunc(p.lg.list, func(t *lgTV) bool { return t.ID == a.ID })
	if i < 0 {
		i = len(p.lg.list)
		p.lg.list = append(p.lg.list, &lgTV{ID: a.ID})
	}
	tv := p.lg.list[i]
	moved := tv.Host != host
	if moved {
		// The app was installed again, or another TV had this address.
		p.lg.list = slices.DeleteFunc(p.lg.list, func(t *lgTV) bool {
			if t != tv && t.Host == host && tv.Key == "" {
				tv.Key = t.Key
			}
			return t != tv && t.Host == host
		})
	}
	model := Device{Name: a.Model}.name()
	keep := moved || model != tv.Model || time.Since(tv.Seen) > 24*time.Hour
	tv.Model, tv.Host, tv.Device, tv.Less, tv.failed = model, host, a.Device, a.Less, time.Time{}
	if keep {
		tv.Seen = time.Now()
	}
	p.lg.mu.Unlock()
	if moved {
		p.Log.Info("seer's app is on an LG TV", "address", host)
		p.Finder.Look() // for its name
	}
	if keep {
		p.keepLGs()
	}
	return host, nil
}

// AppOpen is the app on an LG TV that waits for something to play. It gives the
// key to get it with (Orders), or "" when nobody wanted anything for a while.
func (p *Player) AppOpen(ctx context.Context, u store.User, a AppOnTV, from string) (string, error) {
	if _, err := p.meet(a, from); err != nil {
		return "", err
	}
	wait := &lgWait{u.ID, make(chan string, 1)}
	p.lg.change(a.ID, func(t *lgTV) { t.open = append(t.open, wait) })
	p.appIsBack(a.ID)
	end := time.NewTimer(pollFor)
	defer end.Stop()
	select {
	case key := <-wait.key:
		return key, nil
	case <-end.C:
	case <-ctx.Done():
	}
	p.lg.change(a.ID, func(t *lgTV) {
		t.open = slices.DeleteFunc(t.open, func(w *lgWait) bool { return w == wait })
		if ctx.Err() == nil {
			t.heard = time.Now()
		}
	})
	select {
	case key := <-wait.key: // just now
		return key, nil
	default:
		return "", ctx.Err()
	}
}

// AppPlays plays what somebody chose in the app on the TV itself. It goes the same way
// as what a phone sends there, so every phone and browser can steer it. The app gets the
// key for its orders.
func (p *Player) AppPlays(ctx context.Context, u store.User, a AppOnTV, from string, r Request) (string, error) {
	host, err := p.meet(a, from)
	if err != nil {
		return "", err
	}
	tv, _ := p.lg.at("", a.ID)
	d, ok := p.castAt(host)
	if !ok {
		d = cast.Device{ID: lgPrefix + a.ID, Name: lgName}.At(host, 0)
	}
	// The app has the screen now, so nothing else plays there.
	p.mu.Lock()
	var old []*casting
	for _, c := range p.casts {
		conn, _ := c.link()
		if s, ok := conn.(*lgScreen); ok && s.id == a.ID || c.tv.ID == d.ID || c.tv.Host() == host {
			old = append(old, c)
		}
	}
	p.mu.Unlock()
	for _, c := range old {
		c.finish()
	}
	c := p.newCasting(d, u, r)
	c.loading, c.byTV = true, true
	s := c.newLG(newRelay(newID(), u.ID, "", c), a.ID, nil)
	c.conn = s
	p.mu.Lock()
	p.casts[d.ID] = c
	p.mu.Unlock()
	if tv.Key != "" {
		go c.followLG(s, tv)
	}
	go c.follow()
	go c.load(context.WithoutCancel(ctx), true)
	return s.key, nil
}

// appIsBack ends what was on a TV whose app started again since.
func (p *Player) appIsBack(id string) {
	p.mu.Lock()
	var old []*casting
	for _, c := range p.casts {
		if conn, _ := c.link(); conn != nil {
			if s, ok := conn.(*lgScreen); ok && s.id == id && s.away() {
				old = append(old, c)
			}
		}
	}
	p.mu.Unlock()
	for _, c := range old {
		c.finish()
	}
}

// lgScreen is seer's app on an LG TV that plays something. The volume is that of the
// TV, which a page can't change.
type lgScreen struct {
	*relay
	id string
	c  *casting

	at    sync.Mutex
	tv    *webos.TV
	tries int       // to connect for the volume, since that last worked
	next  time.Time // when to try again
}

func (c *casting) newLG(r *relay, id string, tv *webos.TV) *lgScreen {
	r.own, r.patient = true, true
	return &lgScreen{relay: r, id: id, c: c, tv: tv, next: time.Now().Add(lgRedial)}
}

// lgRedial is how long seer waits before it connects again for the volume. It gets
// longer when that doesn't work.
const lgRedial = 20 * time.Second

// Refresh also connects with the TV again, when that broke.
func (s *lgScreen) Refresh(ctx context.Context) error {
	if tv, ok := s.c.p.lg.at("", s.id); ok && tv.Key != "" && !s.away() {
		s.at.Lock()
		again := (s.tv == nil || s.tv.Closed()) && time.Now().After(s.next)
		if again {
			s.tries++
			s.next = time.Now().Add(lgRedial << min(s.tries, 5))
		}
		s.at.Unlock()
		if again {
			go s.c.followLG(s, tv)
		}
	}
	return s.relay.Refresh(ctx)
}

func (s *lgScreen) remote() *webos.TV { s.at.Lock(); defer s.at.Unlock(); return s.tv }

func (s *lgScreen) use(tv *webos.TV) {
	s.at.Lock()
	s.tv, s.tries = tv, 0
	s.at.Unlock()
	select {
	case <-s.done: // it was over before the TV answered
		tv.Close()
	default:
	}
}

// away tells whether the app is closed, or behind another one.
func (s *lgScreen) away() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hidden || !s.here()
}

func (s *lgScreen) Status() cast.Status {
	st := s.relay.Status()
	st.Fixed = true
	if tv := s.remote(); tv != nil && !tv.Closed() {
		if v, ok := tv.Volume(); ok {
			st.Volume, st.Muted, st.Fixed = v.Level, v.Muted, v.Fixed
		}
	}
	return st
}

var errNoVolume = errors.New("seer can't change the volume of this TV")

func (s *lgScreen) Volume(ctx context.Context, level float64) error {
	if tv := s.remote(); tv != nil {
		return tv.SetVolume(ctx, level)
	}
	return errNoVolume
}

func (s *lgScreen) Mute(ctx context.Context, on bool) error {
	if tv := s.remote(); tv != nil {
		return tv.Mute(ctx, on)
	}
	return errNoVolume
}

func (s *lgScreen) Close() {
	s.relay.Close()
	if tv := s.remote(); tv != nil {
		tv.Close()
	}
}

// take gives an app that waits, and takes it out of the list.
func (l *lgTVs) take(id string) *lgWait {
	var w *lgWait
	l.change(id, func(t *lgTV) {
		if n := len(t.open); n > 0 {
			w, t.open = t.open[n-1], t.open[:n-1]
		}
	})
	return w
}

func (p *Player) waitForApp(ctx context.Context, id string, long time.Duration) *lgWait {
	for end := time.Now().Add(long); ; {
		if w := p.lg.take(id); w != nil {
			return w
		}
		if time.Now().After(end) {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// inApp has seer's app on the TV play for c. It opens the app when it isn't.
func (c *casting) inApp(ctx context.Context, tv lgTV) (screen, error) {
	p := c.p
	long := time.Duration(0)
	if time.Since(tv.heard) < betweens {
		long = betweens
	}
	w := p.waitForApp(ctx, tv.ID, long)
	var remote *webos.TV
	if w == nil {
		if time.Since(tv.failed) < tryAgain {
			return nil, errAppAway
		}
		var err error
		if remote, err = c.dialLG(ctx, tv, true); err == nil {
			if err := remote.Wake(ctx); err != nil {
				p.Log.Debug("turn the TV on", "tv", c.tv.Name, "err", err)
			}
			if err = remote.Launch(ctx, lgApp); err == nil {
				if w = p.waitForApp(ctx, tv.ID, lgOpens); w == nil {
					err = errAppAway
				}
			}
		}
		if err != nil {
			if remote != nil {
				remote.Close()
			}
			if ctx.Err() == nil && !errors.Is(err, webos.ErrRefused) {
				p.lg.change(tv.ID, func(t *lgTV) { t.failed = time.Now() })
			}
			return nil, err
		}
	}
	key := newID()
	s := c.newLG(newRelay(key, w.user, "", c), tv.ID, remote)
	c.mu.Lock()
	c.conn = s
	c.mu.Unlock()
	w.key <- key
	if remote == nil && tv.Key != "" {
		go c.followLG(s, tv)
	}
	return s, nil
}

// followLG connects with the TV for its volume. It doesn't ask anybody for permission.
func (c *casting) followLG(s *lgScreen, tv lgTV) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	remote, err := c.dialLG(ctx, tv, false)
	if err != nil {
		c.p.Log.Debug("no volume of the TV", "tv", c.tv.Name, "err", err)
		if errors.Is(err, context.Canceled) || errors.Is(err, webos.ErrRefused) {
			// It wants to ask somebody, and not every time.
			s.at.Lock()
			s.next = time.Now().Add(askAgain)
			s.at.Unlock()
		}
		return
	}
	s.use(remote)
	c.happened()
}

// dialLG connects with the TV. The first time it asks on its screen whether that is
// allowed, when ask is true.
func (c *casting) dialLG(ctx context.Context, tv lgTV, ask bool) (*webos.TV, error) {
	if ask && time.Since(tv.Refused) < askAgain {
		return nil, webos.ErrRefused
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	asks := func() {
		if !ask {
			cancel()
			return
		}
		c.mu.Lock()
		c.allow = true
		c.mu.Unlock()
	}
	remote, err := webos.Dial(ctx, net.JoinHostPort(tv.Host, c.p.lg.port), tv.Key, asks, c.happened)
	c.mu.Lock()
	c.allow = false
	c.mu.Unlock()
	if err != nil {
		if ask && errors.Is(err, webos.ErrRefused) {
			c.p.lg.change(tv.ID, func(t *lgTV) { t.Refused = time.Now() })
			c.p.keepLGs()
		}
		return nil, err
	}
	if remote.Key != tv.Key {
		c.p.lg.change(tv.ID, func(t *lgTV) { t.Key, t.Refused = remote.Key, time.Time{} })
		c.p.keepLGs()
	}
	if err := remote.FollowVolume(ctx); err != nil {
		c.p.Log.Debug("follow the volume of the TV", "tv", c.tv.Name, "err", err)
	}
	return remote, nil
}

// alive is a context that ends when c does.
func (c *casting) alive(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		select {
		case <-c.over:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

// playable is what the TV plays, for a way to send it.
func (c *casting) playable(way int) Device {
	conn, _ := c.link()
	if s, ok := conn.(*lgScreen); ok {
		if tv, ok := c.p.lg.at("", s.id); ok {
			if way < sendStereo {
				return tv.Device
			}
			return tv.Less
		}
	}
	return tvDevice(c.tv.Model, way)
}

// reopen brings the app to the front again and goes on there.
func (c *casting) reopen(ctx context.Context) error {
	c.mu.Lock()
	r, u := c.fromHere(), c.user
	c.mu.Unlock()
	r.Paused = false
	c.finish()
	return c.p.Cast(ctx, u, c.tv.ID, r)
}

// relayOf is the part of a screen that passes orders on, or nil for a TV that seer
// is connected with itself.
func relayOf(s screen) *relay {
	switch s := s.(type) {
	case *relay:
		return s
	case *lgScreen:
		return s.relay
	}
	return nil
}
