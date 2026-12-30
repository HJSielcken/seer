// Package play plays what is in the library, in the browser or on a TV.
// Jellyfin sends the video, converted where the screen needs that. seer passes
// it on, so nobody has to sign in to Jellyfin and its key stays here.
package play

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/cast"
	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/convert"
	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/stream"
	"github.com/HJSielcken/seer/internal/subs"
	"github.com/HJSielcken/seer/internal/webos"
)

var (
	ErrOff      = errors.New("playing is turned off in the settings")
	ErrNoFile   = errors.New("Jellyfin doesn't have this yet. It can take a minute after a download")
	ErrNoPlay   = errors.New("this is no longer playing")
	ErrStopped  = errors.New("this was stopped by somebody else")
	errNoPerson = errors.New("no Jellyfin account to play with")
)

const (
	forgetIdle = 30 * time.Minute // a browser that is gone
	showIdle   = 2 * time.Minute  // no longer in the overview
	saveEvery  = 10 * time.Second
)

// Player keeps what is playing.
type Player struct {
	Store    *store.Store
	Log      *slog.Logger
	Settings func() config.Settings
	Jellyfin func() *jellyfin.Client
	// Resolve finds the Jellyfin id of a title that has none yet.
	Resolve func(context.Context, *store.Media)
	// Files knows the files that play. It can be nil.
	Files Files
	// Streams has the torrents that play while they come in. It can be nil.
	Streams *stream.Engine
	// NextStream is core.Service.NextStream. It can be nil.
	NextStream func(ctx context.Context, t stream.Title, kept []byte) (next stream.Title, airs, id string, err error)
	// Convert makes them into what a screen can play. It can be nil.
	Convert *convert.Engine
	// Listen is the address seer listens on, for its port.
	Listen  string
	Finder  *cast.Finder
	lg      lgTVs
	answers time.Duration // see answersIn

	resumed sync.Once

	streamed sync.Mutex // what is kept of it, see streamed.go

	mu       sync.Mutex
	sessions map[string]*session
	stopped  map[string]time.Time // by somebody else
	moves    map[string]*move
	moved    map[string]time.Time   // playbacks that went on on another device
	open     map[string]*openScreen // by person and ID: phones and browsers that have seer open
	casts    map[string]*casting
	onward   map[string]onward // by person and ID: phones and browsers between two episodes
	viewer   string            // a Jellyfin administrator, see person
	bars     map[string]Bars
	noOwn    map[string]time.Time // TVs that could not open seer's own player
	castApp  string               // see CastApp
	stuck    sync.Map             // by TV: the volume that stayed when seer asked for another
}

// New makes a player. Run starts looking for TVs.
func New(st *store.Store, log *slog.Logger, settings func() config.Settings, jf func() *jellyfin.Client, resolve func(context.Context, *store.Media), listen string) *Player {
	p := &Player{castApp: CastApp, answers: answersIn, Store: st, Log: log, Settings: settings, Jellyfin: jf, Resolve: resolve, Listen: listen,
		sessions: map[string]*session{}, stopped: map[string]time.Time{}, moves: map[string]*move{}, moved: map[string]time.Time{}, open: map[string]*openScreen{}, casts: map[string]*casting{}, onward: map[string]onward{}, bars: map[string]Bars{}, noOwn: map[string]time.Time{}}
	p.Finder = &cast.Finder{Log: log,
		Enabled:   func() bool { s := settings().Play; return s.Enabled && s.Cast },
		Addresses: func() []string { return append(slices.Clone(settings().Play.Chromecasts), p.lg.hosts()...) }}
	p.lg.port = webos.Port
	return p
}

// Resume goes on with what was on the TVs before seer restarted. It comes before
// seer listens, or a TV that asks what to do hears that it is over.
func (p *Player) Resume(ctx context.Context) {
	p.resumed.Do(func() {
		p.readLGs(ctx)
		p.resume(ctx)
	})
}

// Run looks for TVs and forgets browsers that are gone.
func (p *Player) Run(ctx context.Context) {
	p.Resume(ctx)
	go p.watchLGs(ctx)
	go p.Finder.Run(ctx)
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			p.sweep()
		}
	}
}

func (p *Player) sweep() {
	p.sweepMoves()
	p.sweepScreens()
	p.mu.Lock()
	var old []*session
	for _, s := range p.sessions {
		if s.TV == "" && time.Since(s.lastSeen()) > forgetIdle {
			old = append(old, s)
			delete(p.sessions, s.ID)
		}
	}
	for id, t := range p.stopped {
		if time.Since(t) > time.Hour {
			delete(p.stopped, id)
		}
	}
	p.mu.Unlock()
	for _, s := range old {
		p.release(s)
	}
}

// Request is what to play and how.
type Request struct {
	MediaID int64 `json:"mediaId"`
	Season  int   `json:"season"`
	Episode int   `json:"episode"`
	// Stream is the ID of a torrent that plays while it comes in (internal/stream),
	// in place of the three above.
	Stream   string `json:"stream"`
	Device   Device `json:"device"`
	Audio    *int   `json:"audio"`
	Subtitle *int   `json:"subtitle"` // -1 for none
	// The languages somebody chose before, for when Audio and Subtitle say
	// nothing. "" is none for subtitles and the usual one for sound.
	AudioLang    *string  `json:"audioLang"`
	SubtitleLang *string  `json:"subtitleLang"`
	Quality      string   `json:"quality"`
	Position     *float64 `json:"position"` // seconds; without it where they left off
	Paused       bool     `json:"paused"`
	App          bool     `json:"app"` // the Android app asks, not a browser
	From         From     `json:"-"`
	// Move is the ID of the move that brings it here, see Player.Move.
	Move string `json:"move"`
	// Instead is the playback this one takes the place of, as with another quality.
	Instead string `json:"instead"`
	// Here is the ID of the phone or browser in the list of devices, for its remote (Steer).
	Here string `json:"here"`

	plain bool   // for Google's player, which reads a subtitle once
	like  *Track // the subtitle of the episode before
	usual bool   // nobody chose it: it was on by itself
}

// Track is a sound or subtitle track to choose.
type Track struct {
	Index  int    `json:"index"`
	Name   string `json:"name"`
	Lang   string `json:"lang"`
	Forced bool   `json:"forced,omitempty"`
	// Image is a subtitle of pictures. Jellyfin draws it in the video, so
	// it takes a new playback to turn it on or off.
	Image bool   `json:"image,omitempty"`
	URL   string `json:"url,omitempty"`
	// Delay is how many seconds later the text of a subtitle comes, or
	// earlier when it is below zero. A screen of seer's own does that itself.
	Delay float64 `json:"delay,omitempty"`
	// Key names a subtitle among those of the file (core.SubtitleItem), and
	// Tags (subs.Playing) tells whether what is for the hearing-impaired can be taken out of
	// it ("in") or put back ("out").
	Key  string `json:"key,omitempty"`
	Tags string `json:"tags,omitempty"`
	// Label is what to call a file next to the video, better than Jellyfin's
	// name, and Source is where a subtitle comes from (core.SubtitleItem).
	Label  string `json:"label,omitempty"`
	Source string `json:"source,omitempty"`
	// Live is for a track in a torrent that comes in: there is more of it later, so a
	// screen reads it again now and then.
	Live bool `json:"live,omitempty"`

	rank    int   // see subs.Playing
	version int64 // of the file, for its address
}

// Next is the episode after this one.
type Next struct {
	Season  int    `json:"season"`
	Episode int    `json:"episode"`
	Title   string `json:"title"`
}

// Playback is something that plays, for the screen that plays it.
type Playback struct {
	ID      string `json:"id"`
	MediaID int64  `json:"mediaId"`
	Season  int    `json:"season"`
	Episode int    `json:"episode"`
	Stream  string `json:"stream,omitempty"` // see Request.Stream
	// TitleType (movie or tv) and TMDBID are of what a stream is of, which may not be in the library.
	TitleType   string   `json:"titleType,omitempty"`
	TMDBID      int64    `json:"tmdbId,omitempty"`
	Title       string   `json:"title"`
	Line        string   `json:"line"` // of an episode: "S01E02 Name"
	Poster      string   `json:"poster"`
	On          string   `json:"on"` // the name of the TV, phone or browser, "" when not known
	URL         string   `json:"url"`
	Type        string   `json:"type"`
	Direct      bool     `json:"direct"`     // the file as it is
	Converts    string   `json:"converts"`   // what Jellyfin does: "", "container", "sound" or "picture"
	Width       int      `json:"width"`      // of the file
	Height      int      `json:"height"`     // of the file
	Resolution  string   `json:"resolution"` // of the file, as people say it
	HDR         bool     `json:"hdr"`        // of the file
	Duration    float64  `json:"duration"`
	Position    float64  `json:"position"`
	Audio       int      `json:"audio"`
	AudioTracks []Track  `json:"audioTracks"`
	Subtitle    int      `json:"subtitle"` // -1 for none
	Subtitles   []Track  `json:"subtitles"`
	File        int64    `json:"file,omitempty"` // seer's own number of the file, when it has it
	Quality     string   `json:"quality"`
	Qualities   []string `json:"qualities"`
	Next        *Next    `json:"next"`
	Skips       []Skip   `json:"skips,omitempty"`
	Details     Details  `json:"details"`
	Bars        Bars     `json:"bars"` // in the video itself, when known
	Style       Style    `json:"style"`
}

// session is a playback with what the browser doesn't see. A TV's is kept in
// the database, so the video goes on when seer restarts.
type session struct {
	Playback
	UserID   string `json:"userId"`
	UserName string `json:"userName"`
	Viewer   string `json:"viewer"` // the Jellyfin account it plays with
	Own      bool   `json:"own"`    // which is their own, so it remembers where they are
	Backdrop string `json:"backdrop"`
	Item     string `json:"item"`
	Source   string `json:"source"`
	Video    string `json:"video"`    // the name of its file, without what kind it is
	Encoding string `json:"encoding"` // Jellyfin's id of the conversion
	Upstream string `json:"upstream"` // address in Jellyfin, without the key
	TV       string `json:"tv"`       // its name, "" in a browser
	Screen   Device `json:"screen"`
	App      bool   `json:"app"`
	from     From
	host     string // the name of the computer, when the network knows it
	moved    string // the move that brought it here
	here     string // the ID of the phone or browser, when it can be steered
	since    time.Time
	steer    *relay         // its orders, nil when it takes none
	stream   *stream.Stream // the torrent it plays from, nil for a file of the library
	video    *convert.Video // what seer makes of it, nil for the file as it is
	sent     [2]int         // the size of its picture then
	colours  string         // see plan
	only     bool           // there is no other way to send this torrent
	gone     sync.Once

	mu     sync.Mutex
	paused bool
	seen   time.Time
	fetch  time.Time // the TV got a bit of the video
	asked  int       // how many things the TV asked for
	saved  time.Time
	put    float64           // the position that was saved last
	ended  bool              // it goes on on another device, which says where it is
	done   bool              // marked as watched
	pieces map[string]string // of an HLS video, by the name seer gives them
	cues   map[int][]cue
	edits  []edit // of its subtitles, which its screen doesn't know yet

	// What a TV got of an HLS video, see Times.
	planned map[string]float64 // where the playlist has each piece start
	scales  map[uint32]trackTime
	first   string       // the piece it jumped to last
	began   []trackStart // of that piece
	last    int          // the number of the last piece it got
}

func (s *session) lastSeen() time.Time { s.mu.Lock(); defer s.mu.Unlock(); return s.seen }

func (s *session) lastFetch() time.Time { s.mu.Lock(); defer s.mu.Unlock(); return s.fetch }

// subtitles are its subtitles now: a delay makes a new list.
func (s *session) subtitles() []Track { s.mu.Lock(); defer s.mu.Unlock(); return s.Subtitles }

// where is the position it was last seen at.
func (s *session) where() float64 { s.mu.Lock(); defer s.mu.Unlock(); return s.Position }

// kept is a copy for the database, which nothing changes while it is written.
func (s *session) kept() *session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return &session{Playback: s.Playback, UserID: s.UserID, UserName: s.UserName, Viewer: s.Viewer, Own: s.Own, Item: s.Item,
		Source: s.Source, Encoding: s.Encoding, Upstream: s.Upstream, TV: s.TV, Screen: s.Screen}
}

func (s *session) device() string { return "seer-" + s.ID[:16] }

func newID() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// person gives the Jellyfin account somebody plays with. The local account has
// none: it uses that of an administrator, where nothing is remembered.
func (p *Player) person(ctx context.Context, u store.User) (id string, own bool, err error) {
	if u.ID != "local" {
		return u.ID, true, nil
	}
	p.mu.Lock()
	id = p.viewer
	p.mu.Unlock()
	if id != "" {
		return id, false, nil
	}
	users, disabled, err := p.Jellyfin().Users(ctx)
	if err != nil {
		return "", false, err
	}
	for i, x := range users {
		if x.Admin && !disabled[i] {
			p.mu.Lock()
			p.viewer = x.ID
			p.mu.Unlock()
			return x.ID, false, nil
		}
	}
	return "", false, errNoPerson
}

// items are the files Jellyfin has of a title: one for a movie, or the
// episodes in order.
func (p *Player) items(ctx context.Context, m store.Media, viewer string) ([]jellyfin.Item, error) {
	j := p.Jellyfin()
	if !j.Configured() {
		return nil, errors.New("Jellyfin is not set up")
	}
	p.Resolve(ctx, &m)
	if m.JellyfinID == "" {
		return nil, nil
	}
	eps, err := p.itemsOf(ctx, m, viewer)
	if err != nil || len(eps) == 0 {
		// Jellyfin forgets a title without files, and gives it another id when
		// it comes back in another folder.
		if has, e := j.Has(ctx, m.JellyfinID); e != nil || has {
			return eps, err
		}
		if err := p.Store.SetJellyfinID(ctx, m.ID, ""); err != nil {
			return nil, err
		}
		m.JellyfinID = ""
		if p.Resolve(ctx, &m); m.JellyfinID == "" {
			return nil, nil
		}
		if eps, err = p.itemsOf(ctx, m, viewer); err != nil {
			return nil, err
		}
	}
	if m.Type == "movie" {
		return eps, nil
	}
	eps = slices.DeleteFunc(eps, func(e jellyfin.Item) bool { return e.LocationType == "Virtual" })
	slices.SortStableFunc(eps, func(a, b jellyfin.Item) int {
		return cmp.Or(cmp.Compare(a.ParentIndexNumber, b.ParentIndexNumber), cmp.Compare(a.IndexNumber, b.IndexNumber))
	})
	return eps, nil
}

// itemsOf asks Jellyfin, and leaves out what was deleted since it last looked.
func (p *Player) itemsOf(ctx context.Context, m store.Media, viewer string) ([]jellyfin.Item, error) {
	ask := func(fields string) ([]jellyfin.Item, error) {
		q := url.Values{"Ids": {m.JellyfinID}, "Fields": {fields}}
		if m.Type != "movie" {
			q = url.Values{"ParentId": {m.JellyfinID}, "IncludeItemTypes": {"Episode"}, "IsMissing": {"false"}, "Fields": {fields}}
		}
		return p.Jellyfin().PlayItems(ctx, viewer, q)
	}
	gone := func(it jellyfin.Item) bool { return p.gone(it.Paths()) }
	items, err := ask("Path")
	if err == nil && slices.ContainsFunc(items, gone) {
		// There may be another version, which takes longer to list.
		items, err = ask("Path,MediaSources")
	}
	return slices.DeleteFunc(items, gone), err
}

func (p *Player) gone(paths []string) bool { return p.Files != nil && p.Files.Gone(paths) }

func holds(it jellyfin.Item, season, episode int) bool {
	return it.ParentIndexNumber == season && episode >= it.IndexNumber && episode <= max(it.IndexNumber, it.IndexNumberEnd)
}

// Progress is how far somebody is in a movie or an episode.
type Progress struct {
	Season   int     `json:"season"`
	Episode  int     `json:"episode"`
	Position float64 `json:"position"`
	Duration float64 `json:"duration"`
	Played   bool    `json:"played"`
}

// Info is what can be played of a title.
type Info struct {
	Items []Progress `json:"items"`
	// Next is what the big button plays: where they stopped, else the first
	// episode they haven't seen.
	Next *Progress `json:"next"`
	// Own says that they have a Jellyfin account that remembers all this.
	Own bool `json:"own"`
}

func (p *Player) Info(ctx context.Context, u store.User, mediaID int64) (Info, error) {
	out := Info{Items: []Progress{}}
	if !p.Settings().Play.Enabled {
		return out, nil
	}
	m, err := p.Store.Media(ctx, mediaID)
	if err != nil {
		return out, err
	}
	viewer, own, err := p.person(ctx, u)
	if err != nil {
		return out, err
	}
	out.Own = own
	items, err := p.items(ctx, m, viewer)
	if err != nil {
		return out, err
	}
	var last time.Time
	latest := -1
	for _, it := range items {
		x := Progress{Duration: float64(it.RunTimeTicks) / jellyfin.Ticks}
		if own {
			x.Position, x.Played = float64(it.UserData.PositionTicks)/jellyfin.Ticks, it.UserData.Played
		}
		if m.Type == "movie" {
			out.Items = append(out.Items, x)
			break
		}
		first := len(out.Items)
		for n := it.IndexNumber; n <= max(it.IndexNumber, it.IndexNumberEnd); n++ {
			x.Season, x.Episode = it.ParentIndexNumber, n
			out.Items = append(out.Items, x)
		}
		if at := it.UserData.LastPlayedDate.Time; own && at.After(last) && (x.Played || x.Position > 0) {
			last, latest = at, first
			if x.Position == 0 {
				latest = len(out.Items) // the one after it
			}
		}
	}
	if len(out.Items) == 0 {
		return out, nil
	}
	next := 0
	if latest >= 0 {
		next = latest
	} else if i := slices.IndexFunc(out.Items, func(x Progress) bool { return x.Season > 0 }); i >= 0 {
		next = i // specials come first in the list, but not to watch
	}
	if next >= len(out.Items) {
		next = 0 // seen to the end: start over
		if i := slices.IndexFunc(out.Items, func(x Progress) bool { return x.Season > 0 }); i >= 0 {
			next = i
		}
	}
	n := out.Items[next]
	out.Next = &n
	return out, nil
}

// Start makes a playback for a browser or app.
func (p *Player) Start(ctx context.Context, u store.User, r Request) (Playback, error) {
	r.Device = r.Device.clean()
	if p.isMoved(r.Instead) {
		return Playback{}, ErrMoved // its stream broke off as it went on elsewhere
	}
	m := p.move(r.Move)
	if m.done() {
		m, r.Move = nil, "" // the page is loaded again
	}
	if m != nil {
		was := m.request(p)
		r.Position, r.Audio, r.Subtitle = cmp.Or(r.Position, was.Position), cmp.Or(r.Audio, was.Audio), cmp.Or(r.Subtitle, was.Subtitle)
	}
	s, err := p.start(ctx, u, r, "", "")
	if err != nil {
		m.fail(err)
		return Playback{}, err
	}
	p.takesOver(r.Instead, s.ID)
	return s.Playback, nil
}

// start makes a playback. base is the address a TV reaches seer at.
func (p *Player) start(ctx context.Context, u store.User, r Request, tv, base string) (*session, error) {
	if !p.Settings().Play.Enabled {
		return nil, ErrOff
	}
	if r.Stream != "" {
		return p.startStream(ctx, u, r, tv, base)
	}
	m, err := p.Store.Media(ctx, r.MediaID)
	if err != nil {
		return nil, err
	}
	viewer, own, err := p.person(ctx, u)
	if err != nil {
		return nil, err
	}
	items, err := p.items(ctx, m, viewer)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(items, func(it jellyfin.Item) bool { return m.Type == "movie" || holds(it, r.Season, r.Episode) })
	if i < 0 {
		return nil, ErrNoFile
	}
	it := items[i]
	s := &session{UserID: u.ID, UserName: u.Name, Viewer: viewer, Own: own, Item: it.ID, TV: tv, Screen: r.Device, App: r.App, from: r.From, moved: r.Move, seen: time.Now()}
	s.ID, s.MediaID, s.Title, s.Poster, s.Backdrop = newID(), m.ID, m.Title, m.PosterPath, m.BackdropPath
	s.On = cmp.Or(tv, r.Device.name())
	if m.Type == "tv" {
		names := p.episodeNames(ctx, m.ID)
		s.Season, s.Episode, s.Line = r.Season, r.Episode, episodeLine(it, names)
		s.Next = nextOf(items, i, names)
	}
	if r.Position != nil {
		s.Position = max(*r.Position, 0)
	} else if own {
		s.Position = float64(it.UserData.PositionTicks) / jellyfin.Ticks
	}
	if err := p.negotiate(ctx, s, r); err != nil {
		return nil, err
	}
	if s.Duration > 0 && s.Position > s.Duration-5 {
		s.Position = 0
	}
	if r.Position == nil {
		s.put = s.Position
	}
	s.Style = p.Style(ctx, u.ID)
	s.steerable(r.Here)
	p.mu.Lock()
	s.Bars = p.bars[s.Item]
	p.mu.Unlock()
	s.address(base)
	p.complete(ctx, s, s.Subtitles)
	s.Skips = p.skips(ctx, s, items, i) // which needs the delays of the subtitles
	p.add(s)
	return s, nil
}

// address makes the one where its screen gets the video.
func (s *session) address(base string) {
	path := "/api/play/" + s.ID
	if s.TV != "" || s.Screen.OpenLink {
		path = base + "/play/" + s.ID
	}
	if s.URL = path + "/video.mp4"; !s.Direct {
		s.URL = path + "/master.m3u8"
	}
}

// add is for a playback that is complete.
func (p *Player) add(s *session) {
	p.mu.Lock()
	p.sessions[s.ID] = s
	delete(p.onward, s.UserID+" "+s.here)
	p.mu.Unlock()
	if s.kind() == Browser {
		go p.nameHost(s)
	}
	p.Log.Info("playing", "title", s.Title, "episode", s.Line, "user", s.UserName, "on", cmp.Or(s.TV, s.kind()), "converts", s.Converts, "quality", s.Quality, "stream", s.Stream != "")
}

// episodeNames are the names seer has, which are better than those of the files
// that Jellyfin falls back on.
func (p *Player) episodeNames(ctx context.Context, mediaID int64) map[[2]int]string {
	out := map[[2]int]string{}
	eps, _ := p.Store.Episodes(ctx, mediaID)
	for _, e := range eps {
		out[[2]int{e.Season, e.Episode}] = e.Title
	}
	return out
}

func episodeLine(it jellyfin.Item, names map[[2]int]string) string {
	line := fmt.Sprintf("S%02dE%02d", it.ParentIndexNumber, it.IndexNumber)
	if it.IndexNumberEnd > it.IndexNumber {
		line += fmt.Sprintf("-%02d", it.IndexNumberEnd)
	}
	if name := cmp.Or(names[[2]int{it.ParentIndexNumber, it.IndexNumber}], it.Name); name != "" {
		line += " " + name
	}
	return line
}

// nextOf is the episode after items[i]. Specials aren't after anything but
// other specials.
func nextOf(items []jellyfin.Item, i int, names map[[2]int]string) *Next {
	if i+1 >= len(items) {
		return nil
	}
	n := items[i+1]
	if items[i].ParentIndexNumber == 0 && n.ParentIndexNumber != 0 {
		return nil
	}
	return &Next{n.ParentIndexNumber, n.IndexNumber, episodeLine(n, names)}
}

// negotiate asks Jellyfin how to send the file to this screen.
func (p *Player) negotiate(ctx context.Context, s *session, r Request) error {
	q := quality(r.Quality)
	err := p.ask(ctx, s, r, q)
	if err != nil || s.Converts != "picture" || q.height > 0 || lines(s.Width, s.Height) <= 1080 {
		return err
	}
	// Converting to 4K is too much work for most servers, and as it can no
	// longer be HDR there is little to win.
	r.Device.MaxHeight, q.bits = 1080, 20_000_000
	return p.ask(ctx, s, r, q)
}

func (p *Player) ask(ctx context.Context, s *session, r Request, q Quality) error {
	ask := jellyfin.PlayRequest{UserID: s.Viewer, MaxBits: q.bits, Profile: r.Device.profile(q)}
	none := -1
	ask.Subtitle = &none
	j := p.Jellyfin()
	// The first answer tells which tracks there are. When another one is
	// wanted, or a subtitle has to go into the picture, there is a second.
	info, err := j.PlaybackInfo(ctx, s.device(), s.Item, ask)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(info.Sources, func(x jellyfin.Source) bool { return !p.gone([]string{x.Path}) })
	if i < 0 {
		return ErrNoFile
	}
	src := info.Sources[i]
	again := i > 0
	audio := tracks(src, "Audio")
	if r.Audio != nil {
		// Jellyfin only listens to the number of a track together with the ID of the
		// file, which the first answer gives. Without it, it goes by its own choice
		// and may send the whole file, where a screen plays the first track.
		if _, ok := byIndex(audio, *r.Audio); ok {
			ask.Audio, again = r.Audio, true
		}
	} else if r.AudioLang != nil && *r.AudioLang != "" {
		if t, ok := byLang(audio, *r.AudioLang); ok && (src.DefaultAudio == nil || *src.DefaultAudio != t.Index) {
			ask.Audio, again = &t.Index, true
		}
	}
	subtitles := p.withFiles(ctx, s, src, tracks(src, "Subtitle"))
	s.Source = src.ID // which what they chose is kept by
	s.Subtitle = p.subtitleFor(ctx, s, r, subtitles)
	if t, ok := byIndex(subtitles, s.Subtitle); ok && t.Image {
		ask.Subtitle, again = &t.Index, true
	}
	if again {
		ask.SourceID = src.ID
		if ask.Audio == nil {
			ask.Audio = src.DefaultAudio
		}
		if info, err = j.PlaybackInfo(ctx, s.device(), s.Item, ask); err != nil {
			return err
		}
		src = info.Sources[0]
	}
	s.Source, s.Encoding, s.AudioTracks, s.Subtitles = src.ID, info.SessionID, audio, subtitles
	s.Duration, s.Quality = float64(src.RunTimeTicks)/jellyfin.Ticks, q.Name
	s.Audio = none
	switch {
	case ask.Audio != nil:
		s.Audio = *ask.Audio
	case src.DefaultAudio != nil:
		s.Audio = *src.DefaultAudio
	case len(audio) > 0:
		s.Audio = audio[0].Index
	}
	for _, v := range src.Streams {
		if v.Type == "Video" {
			s.Width, s.Height, s.HDR = v.Width, v.Height, v.VideoRangeType != "" && v.VideoRangeType != "SDR"
			break
		}
	}
	s.Resolution = resolution(s.Width, s.Height)
	s.Qualities = nil
	for _, q := range qualities {
		if q.height == 0 || q.height <= lines(s.Width, s.Height) {
			s.Qualities = append(s.Qualities, q.Name)
		}
	}
	if src.DirectPlay || src.TranscodingURL == "" {
		if !src.DirectPlay {
			return errors.New(named("Jellyfin can't convert this file for %s", s.On))
		}
		container, _, _ := strings.Cut(src.Container, ",")
		s.Direct, s.Type = true, contentType(src.Container)
		s.Converts, s.Details = "", details(src, s.Audio, "", "", s.On)
		s.Upstream = "/Videos/" + url.PathEscape(s.Item) + "/stream." + url.PathEscape(container) + "?static=true&mediaSourceId=" + url.QueryEscape(src.ID)
		return nil
	}
	s.Type = cast.HLS
	if s.Upstream = jellyfin.WithoutKey(src.TranscodingURL); s.Upstream == "" {
		return errors.New("Jellyfin gave an address that seer can't use")
	}
	codec := ""
	for _, x := range src.Streams {
		if x.Type == "Audio" && x.Index == s.Audio {
			codec = x.Codec
		}
	}
	s.Converts = converts(src.TranscodingURL, codec)
	s.Details = details(src, s.Audio, src.TranscodingURL, s.Converts, s.On)
	if r.Device.pieces && s.Converts == "container" && s.Details.File.Container == "MP4" {
		s.Details.Reasons = inPieces(s.Details.Reasons, s.On)
	}
	p.Log.Debug("converting", "title", s.Title, "address", s.Upstream)
	return nil
}

// converts tells what Jellyfin has to do, the heaviest first. codec is that of
// the sound.
func converts(address, codec string) string {
	u, err := url.Parse(address)
	if err != nil {
		return "container"
	}
	why, audio := u.Query().Get("TranscodeReasons"), u.Query().Get("AudioCodec")
	switch {
	case strings.Contains(why, "Video") || strings.Contains(why, "Bitrate") || strings.Contains(why, "Subtitle") || strings.Contains(why, "RefFrames"):
		return "picture"
	case strings.Contains(why, "Audio") && !slices.Contains(strings.Split(audio, ","), codec):
		return "sound"
	}
	return "container"
}

func contentType(container string) string {
	switch {
	case strings.Contains(container, "webm") && !strings.Contains(container, "matroska"):
		return "video/webm"
	case strings.Contains(container, "mkv"), strings.Contains(container, "matroska"):
		return "video/x-matroska"
	}
	return "video/mp4"
}

// lines is the height a 16:9 picture of this width has: a wide movie of 1920
// by 800 is 1080p.
func lines(width, height int) int {
	for _, h := range []int{480, 576, 720, 1080, 1440, 2160} {
		if height <= h+h/20 && width <= (h*16/9)+(h*16/9)/20 {
			return h
		}
	}
	return max(height, 2160)
}

func resolution(width, height int) string {
	if width == 0 || height == 0 {
		return ""
	}
	if n := lines(width, height); n < 2160 {
		return fmt.Sprintf("%dp", n)
	}
	return "4K"
}

func tracks(src jellyfin.Source, kind string) []Track {
	out := []Track{}
	for _, x := range src.Streams {
		if x.Type != kind {
			continue
		}
		t := Track{Index: x.Index, Lang: x.Language, Name: cmp.Or(plainName(x.DisplayTitle), x.Title, x.Language, fmt.Sprintf("Track %d", x.Index))}
		if t.Lang == "und" {
			t.Lang = ""
		}
		if kind == "Subtitle" {
			t.Image, t.Forced = !x.Text, x.Forced
		}
		out = append(out, t)
	}
	return out
}

// plainName leaves out of Jellyfin's name of a track what says nothing to who
// watches: how a subtitle is stored, and that it is the default.
func plainName(s string) string {
	var out []string
	for _, part := range strings.Split(s, " - ") {
		switch strings.ToUpper(strings.TrimSpace(part)) {
		case "SUBRIP", "SRT", "ASS", "SSA", "WEBVTT", "VTT", "MOV_TEXT", "TX3G", "PGSSUB", "DVDSUB", "DVBSUB", "DEFAULT", "EXTERNAL":
		default:
			out = append(out, part)
		}
	}
	return strings.Join(out, " - ")
}

func byIndex(l []Track, index int) (Track, bool) {
	i := slices.IndexFunc(l, func(t Track) bool { return t.Index == index })
	if i < 0 {
		return Track{}, false
	}
	return l[i], true
}

// subtitleFor is the subtitle to start with: the one asked for, or else what they
// chose last for the season or the file, or else one in their language. -1 is none.
func (p *Player) subtitleFor(ctx context.Context, s *session, r Request, list []Track) int {
	const none = -1
	if r.Subtitle != nil {
		if t, ok := byRequest(list, *r.Subtitle); ok {
			return t.Index
		}
		return none
	}
	index, chosen := p.chosen(ctx, s, list)
	inLanguage := func(lang string) bool {
		t, ok := byIndex(list, index)
		return chosen && ok && subs.SameLanguage(t.Lang, lang)
	}
	if v := p.picked(ctx, s); v != nil && !slices.Contains(v.Except, fileOf(s)) {
		if v.Off {
			return none
		}
		if t, ok := v.find(s, list); ok {
			return t.Index
		}
		if inLanguage(v.Track.Lang) {
			return index
		}
		if t, ok := byLang(list, v.Track.Lang); ok && v.Track.Lang != "" {
			return t.Index
		}
	}
	switch {
	case r.like != nil && !r.usual:
		if t, ok := alike(list, *r.like); ok {
			return t.Index
		}
	case r.like != nil:
		// Which one they chose in this language counts, but not another
		// language or none, as they are watching with this one.
		if inLanguage(r.like.Lang) {
			return index
		}
	case chosen:
		return index
	}
	if r.SubtitleLang != nil && *r.SubtitleLang != "" {
		if t, ok := byLang(list, *r.SubtitleLang); ok {
			return t.Index
		}
	}
	return none
}

// alike finds the same subtitle in the file of another episode.
func alike(l []Track, was Track) (Track, bool) {
	i := slices.IndexFunc(l, func(t Track) bool {
		return t.Lang == was.Lang && t.Name == was.Name && t.Forced == was.Forced && t.Image == was.Image
	})
	if i < 0 {
		return Track{}, false
	}
	return l[i], true
}

// byLang finds a track in a language, rather a whole one than one for only the
// foreign parts, and rather text than pictures. Among those the one seer edits
// and cleans goes first (subs.Playing.Rank), as the order of Jellyfin says nothing.
func byLang(l []Track, lang string) (Track, bool) {
	best, found := Track{}, false
	cost := func(t Track) int {
		n := -t.rank
		if t.Forced {
			n += 200
		}
		if t.Image {
			n += 100
		}
		return n
	}
	for _, t := range l {
		if (subs.SameLanguage(t.Lang, lang) || subs.SameLanguage(lang, t.Lang)) && (!found || cost(t) < cost(best)) {
			best, found = t, true
		}
	}
	return best, found
}

// find gives somebody's own playback in a browser.
func (p *Player) find(u store.User, id string) (*session, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.stopped[id]; ok {
		return nil, ErrStopped
	}
	if _, ok := p.moved[id]; ok {
		return nil, ErrMoved
	}
	s := p.sessions[id]
	if s == nil || s.TV != "" || s.UserID != u.ID {
		return nil, ErrNoPlay
	}
	return s, nil
}

// Report is where a browser is in the video.
type Report struct {
	Position float64 `json:"position"`
	Paused   bool    `json:"paused"`
	// Bars are those in the video, once the browser has seen them.
	Bars *Bars `json:"bars"`
	// Happened is why the video on a TV paused or stood still, or why a browser
	// could not show it, for the log.
	Happened string `json:"happened"`
	// Subtitle is the one somebody just chose, -1 for none.
	Subtitle *int `json:"subtitle"`
	// Plays is true when there is picture and sound, and Tap when the browser first
	// wants somebody to press Play. Both are for what moved here.
	Plays bool `json:"plays"`
	Tap   bool `json:"tap"`
	// Steered is for the remote on another device.
	Steered *Steered `json:"steered"`
}

// Said is what a browser hears when it tells where it is.
type Said struct {
	// Subtitles is true when the text of a subtitle changed meanwhile, so it has to ask
	// for them again (SubtitlesChanged).
	Subtitles bool `json:"subtitles,omitempty"`
	// Position is where to go on, for what moved here from a device that played on
	// while this one started.
	Position float64 `json:"position,omitempty"`
}

// Seen takes in where a browser is.
func (p *Player) Seen(ctx context.Context, u store.User, id string, r Report) (Said, error) {
	s, err := p.find(u, id)
	if err != nil {
		return Said{}, err
	}
	if r.Happened != "" {
		if s.kind() == WebOS {
			p.happened(s.On, s.Title, r.Happened)
		} else {
			p.Log.Warn("a browser could not show the video", "on", s.On, "title", s.Title, "episode", s.Line, "video", s.Details.Sent.Video, "converts", s.Converts, "what", fmt.Sprintf("%.200q", r.Happened))
		}
	}
	s.told(r.Steered)
	to, err := p.started(ctx, s, r)
	if err != nil {
		return Said{}, err
	}
	if m := p.move(s.moved); m != nil {
		if x, _ := m.news(); x.State != moveDone {
			return Said{}, nil // until it plays here, the other device says where it is
		}
	}
	if r.Bars != nil && r.Bars.ok() {
		p.mu.Lock()
		p.bars[s.Item] = *r.Bars
		p.mu.Unlock()
	}
	if r.Subtitle != nil {
		p.pick(ctx, s, *r.Subtitle)
	}
	if to >= 0 {
		r.Position = to
	}
	p.at(ctx, s, r.Position, r.Paused, r.Plays)
	return Said{Subtitles: s.edited(), Position: max(to, 0)}, nil
}

// at remembers where the video is, in Jellyfin too, or for a stream in seer. now saves it at once.
func (p *Player) at(ctx context.Context, s *session, position float64, paused, now bool) {
	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		return
	}
	moved := position != s.Position
	turned := paused != s.paused
	s.Position, s.paused, s.seen = position, paused, time.Now()
	save := (s.Own || s.stream != nil) && (now || turned || time.Since(s.saved) >= saveEvery-time.Second) && (moved || turned || now) && s.Duration > 0
	// A player that stood still says nothing new. Meanwhile somebody may have gone on
	// with it on another device, and Jellyfin has that.
	if position == s.put {
		save = false
	}
	if save {
		s.saved, s.put = time.Now(), position
	}
	// The same limits as Jellyfin's own: the first bit doesn't count, and with
	// only the credits left it is done.
	part := position / max(s.Duration, 1)
	seen := s.seenAt(position)
	finish := save && seen
	again := s.done && !seen
	if finish && s.done {
		save = false
	}
	if save {
		s.done = finish
	}
	s.mu.Unlock()
	if !save || part < .01 && !again {
		return
	}
	if s.stream != nil {
		p.keepStreamed(ctx, s, position, finish)
		return
	}
	if m, err := p.Store.Media(ctx, s.MediaID); err == nil { // from now on that is where they are
		p.forgetStreamed(ctx, s.UserID, func(x streamed) bool { return x.Title.Type == m.Type && x.Title.TMDBID == m.TMDBID })
	}
	var err error
	if finish {
		err = p.Jellyfin().SetPlayed(ctx, s.Viewer, s.Item)
	} else {
		err = p.Jellyfin().SetPosition(ctx, s.Viewer, s.Item, position)
	}
	if err != nil && ctx.Err() == nil {
		p.Log.Warn("can't save where somebody is in Jellyfin", "title", s.Title, "user", s.UserName, "err", err)
	}
}

// Stop ends a playback in a browser. position is where it was, when known.
// next tells that the next episode starts there.
func (p *Player) Stop(ctx context.Context, u store.User, id string, position *float64, next bool) error {
	s, err := p.find(u, id)
	if err != nil {
		return err
	}
	if next {
		p.goesOn(s)
	}
	if position != nil {
		p.at(ctx, s, *position, true, true)
	}
	p.closed(s)
	p.drop(s)
	return nil
}

func (p *Player) drop(s *session) {
	p.mu.Lock()
	delete(p.sessions, s.ID)
	p.mu.Unlock()
	p.release(s)
}

// release lets Jellyfin stop converting, and the player there stop asking for orders.
func (p *Player) release(s *session) {
	if s.steer != nil {
		s.steer.Close()
	}
	if s.stream != nil {
		s.gone.Do(func() {
			if s.video != nil {
				s.video.Close()
			}
			s.stream.Release()
		})
	}
	if s.Direct || s.stream != nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := p.Jellyfin().StopEncoding(ctx, s.device(), s.Encoding); err != nil {
			p.Log.Debug("stop converting", "err", err)
		}
	}()
}

// Style is how somebody wants subtitles.
func (p *Player) Style(ctx context.Context, userID string) Style {
	s := usualStyle
	if err := p.Store.PlayState(ctx, "style:"+userID, &s); err != nil {
		p.Log.Warn("read the subtitle style", "err", err)
	}
	return s.clean()
}

// SetStyle remembers it, for every screen they use.
func (p *Player) SetStyle(ctx context.Context, u store.User, s Style) (Style, error) {
	s = s.clean()
	if err := p.Store.KeepPlayState(ctx, "style:"+u.ID, s); err != nil {
		return s, err
	}
	p.mu.Lock()
	for _, x := range p.sessions {
		if x.UserID == u.ID && x.TV == "" {
			x.mu.Lock()
			x.Style = s
			x.mu.Unlock()
		}
	}
	p.mu.Unlock()
	return s, nil
}

// A delay belongs to one subtitle of one file, for one person.
func delaysOf(s *session) string { return "delays:" + s.UserID + ":" + s.Item + ":" + s.Source }

// delayKey tells the subtitles of a file apart. The number alone can be that of
// another one after a subtitle was added.
func delayKey(t Track) string {
	if t.isFile() {
		return "file " + t.Key // Jellyfin numbers it later on
	}
	return trackDelayKey(t)
}

func trackDelayKey(t Track) string { return fmt.Sprintf("%d %s %s", t.Index, t.Lang, t.Name) }

func (p *Player) delays(ctx context.Context, s *session) map[string]float64 {
	out := map[string]float64{}
	if err := p.Store.PlayState(ctx, delaysOf(s), &out); err != nil {
		p.Log.Warn("read the delays of subtitles", "err", err)
	}
	return out
}

// What somebody chose is of one file, like the delays. The language alone, which
// a screen remembers, doesn't tell apart two subtitles in the same one.
func chosenOf(s *session) string { return "subtitle:" + s.UserID + ":" + fileOf(s) }

func fileOf(s *session) string { return s.Item + ":" + s.Source }

// seasonPick is the subtitle somebody chose last in a season, for its other
// episodes too.
type seasonPick struct {
	Off   bool  `json:"off,omitempty"` // they wanted none
	Track Track `json:"track"`
	// Ending is what comes after the name of the video, like ".2.en.srt". It is
	// the same for every episode, which a number or a name need not be.
	Ending string `json:"ending,omitempty"`
	// Except are the files that got another subtitle since, such as one that
	// was downloaded for that episode alone.
	Except []string `json:"except,omitempty"`
}

func ending(s *session, t Track) string {
	if s.Video == "" || !t.isFile() {
		return ""
	}
	return strings.TrimPrefix(t.Key, s.Video)
}

// find is the same subtitle in the file of any episode.
func (v seasonPick) find(s *session, list []Track) (Track, bool) {
	if v.Ending == "" {
		return alike(list, v.Track)
	}
	i := slices.IndexFunc(list, func(t Track) bool { return ending(s, t) == v.Ending })
	if i < 0 {
		return Track{}, false
	}
	return list[i], true
}

func seasonOf(s *session) string {
	if s.stream != nil && s.MediaID == 0 { // it isn't in the library
		return fmt.Sprintf("season:%s:tmdb%d:%d", s.UserID, s.stream.Source.Title.TMDBID, s.Season)
	}
	return fmt.Sprintf("season:%s:%d:%d", s.UserID, s.MediaID, s.Season)
}

// picked is what they chose in this season, nil when they didn't. A movie has none.
func (p *Player) picked(ctx context.Context, s *session) *seasonPick {
	if s.Episode == 0 {
		return nil
	}
	var v *seasonPick
	if err := p.Store.PlayState(ctx, seasonOf(s), &v); err != nil {
		p.Log.Warn("read which subtitle was chosen for the season", "err", err)
		return nil
	}
	return v
}

func (p *Player) keepPick(ctx context.Context, s *session, v *seasonPick) {
	if err := p.Store.KeepPlayState(ctx, seasonOf(s), v); err != nil {
		p.Log.Warn("remember the subtitle for the season", "err", err)
	}
}

// pick remembers the subtitle somebody chose, for this file and for the rest of
// the season.
func (p *Player) pick(ctx context.Context, s *session, index int) {
	t, ok := byIndex(s.subtitles(), index)
	if !ok && index >= 0 {
		return
	}
	p.choose(ctx, s, index)
	if s.Episode > 0 {
		p.keepPick(ctx, s, &seasonPick{Off: index < 0, Track: t, Ending: ending(s, t)})
	}
}

// swap remembers a subtitle that came in the place of another, for this file
// alone: the other episodes don't have it.
func (p *Player) swap(ctx context.Context, s *session, index int) {
	p.choose(ctx, s, index)
	if v := p.picked(ctx, s); v != nil && !slices.Contains(v.Except, fileOf(s)) {
		v.Except = append(v.Except, fileOf(s))
		p.keepPick(ctx, s, v)
	}
}

// choose remembers the subtitle somebody chose, for the next time they play this
// file on any screen. -1 is none.
func (p *Player) choose(ctx context.Context, s *session, index int) {
	key := ""
	if index >= 0 {
		t, ok := byIndex(s.subtitles(), index)
		if !ok {
			return
		}
		key = delayKey(t)
	}
	if err := p.Store.KeepPlayState(ctx, chosenOf(s), key); err != nil {
		p.Log.Warn("remember the subtitle", "err", err)
	}
}

// chosen is the subtitle they chose before. One that is gone doesn't count.
func (p *Player) chosen(ctx context.Context, s *session, list []Track) (int, bool) {
	var key *string
	if err := p.Store.PlayState(ctx, chosenOf(s), &key); err != nil {
		p.Log.Warn("read which subtitle was chosen", "err", err)
	}
	if key == nil {
		return 0, false
	}
	if *key == "" {
		return -1, true
	}
	i := slices.IndexFunc(list, func(t Track) bool { return delayKey(t) == *key || trackDelayKey(t) == *key })
	if i < 0 {
		return 0, false
	}
	return list[i].Index, true
}

// Delay is how much later a subtitle has to come.
type Delay struct {
	Subtitle int     `json:"subtitle"`
	Delay    float64 `json:"delay"`
}

// SetDelay remembers the delay of a subtitle, for the next time they play this
// file on any screen.
func (p *Player) SetDelay(ctx context.Context, u store.User, id string, d Delay) error {
	s, err := p.find(u, id)
	if err != nil {
		return err
	}
	return p.setDelay(ctx, s, d)
}

func (p *Player) setDelay(ctx context.Context, s *session, d Delay) error {
	s.mu.Lock()
	list := slices.Clone(s.Subtitles)
	i := slices.IndexFunc(list, func(t Track) bool { return t.Index == d.Subtitle && !t.Image })
	if i < 0 {
		s.mu.Unlock()
		return errors.New("this subtitle can't be moved in time")
	}
	list[i].Delay = cleanDelay(d.Delay)
	s.Subtitles = list
	s.mu.Unlock()
	kept := map[string]float64{}
	for _, t := range list {
		if t.Delay != 0 {
			kept[delayKey(t)] = t.Delay
		}
	}
	if len(kept) == 0 {
		return p.Store.KeepPlayState(ctx, delaysOf(s), nil)
	}
	return p.Store.KeepPlayState(ctx, delaysOf(s), kept)
}

// Watching is a line in the overview of what plays.
type Watching struct {
	ID       string  `json:"id"`
	User     string  `json:"user"`
	TV       string  `json:"tv"`   // "" for a browser or the app
	App      bool    `json:"app"`  // the Android app
	Kind     string  `json:"kind"` // android, browser, desktop, webos or chromecast
	On       string  `json:"on"`   // the name of the device, "" when nobody knows
	Here     bool    `json:"here"` // it is the device that asks
	MediaID  int64   `json:"mediaId"`
	Title    string  `json:"title"`
	Line     string  `json:"line"`
	Poster   string  `json:"poster"`
	Position float64 `json:"position"`
	Duration float64 `json:"duration"`
	Paused   bool    `json:"paused"`
	Converts string  `json:"converts"`
	Quality  string  `json:"quality"`
}

// Watching lists what everybody plays now.
// asks is who wants to know, which can be one of them.
func (p *Player) Watching(asks From) []Watching {
	p.mu.Lock()
	defer p.mu.Unlock()
	onTV := map[*session]string{}
	for _, c := range p.casts {
		c.mu.Lock()
		if c.s != nil {
			onTV[c.s] = c.kind()
		}
		c.mu.Unlock()
	}
	out := []Watching{}
	for _, s := range p.sessions {
		s.mu.Lock()
		if s.TV != "" || time.Since(s.seen) < showIdle {
			kind, on := cmp.Or(onTV[s], s.kind()), cmp.Or(s.TV, p.screenName(s))
			here := s.TV == "" && s.from.Session != "" && s.from.Session == asks.Session
			out = append(out, Watching{s.ID[:16], s.UserName, s.TV, s.App, kind, on, here, s.MediaID, s.Title, s.Line, s.Poster, s.Position, s.Duration, s.paused, s.Converts, cmp.Or(s.Resolution, s.Quality)})
			if s.Quality != qualities[0].Name {
				out[len(out)-1].Quality = s.Quality
			}
		}
		s.mu.Unlock()
	}
	slices.SortFunc(out, func(a, b Watching) int { return cmp.Or(cmp.Compare(a.User, b.User), cmp.Compare(a.ID, b.ID)) })
	return out
}

// End stops what somebody else plays. id is that of the overview.
func (p *Player) End(ctx context.Context, id string) error {
	p.mu.Lock()
	var s *session
	for _, x := range p.sessions {
		if len(id) == 16 && strings.HasPrefix(x.ID, id) {
			s = x
		}
	}
	var c *casting
	for _, x := range p.casts {
		if s != nil && x.current() == s {
			c = x
		}
	}
	if s != nil && c == nil {
		p.stopped[s.ID] = time.Now()
	}
	p.mu.Unlock()
	switch {
	case s == nil:
		return ErrNoPlay
	case c != nil:
		return c.stop(ctx)
	}
	p.drop(s)
	return nil
}
