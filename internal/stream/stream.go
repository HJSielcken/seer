// Package stream plays a video from a torrent while it comes in. The parts around
// the place where somebody watches are kept in memory, and nothing goes to disk.
package stream

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/jellyfin"
)

// The states of a stream.
const (
	Finding = "finding" // looks for people who have it, and for what is in it
	Reading = "reading" // gets the start of the video and looks what it is made of
	Ready   = "ready"
	Failed  = "failed"
)

const (
	findTime  = 2 * time.Minute  // for the names of the files
	readTime  = 3 * time.Minute  // for the start of the video
	unused    = time.Minute      // after which a stream that nothing plays ends
	restAfter = 30 * time.Minute // without anybody reading: the memory is given back
	smallest  = 96 << 20         // a buffer that still works
	nearby    = 4 << 20          // what a player reads next
)

var (
	ErrOff     = errors.New("streaming is turned off in the settings")
	ErrGone    = errors.New("this stream has ended")
	ErrMemory  = errors.New("the server has too little free memory to stream")
	ErrNoVideo = errors.New("there is no video in this torrent")
	ErrNoPart  = errors.New("this episode is not in this torrent")
	errNobody  = errors.New("nobody who has this torrent can be reached")
	errSlow    = errors.New("the start of the video didn't come in")
)

// ErrSame is for another torrent that is the one that plays.
var ErrSame = errors.New("that is the torrent that plays now")

// FullError is for when enough others are streaming.
type FullError struct{ Max int }

func (e FullError) Error() string {
	if e.Max == 1 {
		return "somebody else is streaming, and the server does one stream at a time"
	}
	return fmt.Sprintf("the server does %d streams at a time, and all are in use", e.Max)
}

// File is a file in a torrent.
type File struct {
	Path string
	Size int64
}

// Source is what to stream.
type Source struct {
	Name   string // of the release
	Magnet string
	// Torrent is the torrent file, for one without a magnet.
	Torrent []byte
	// Pick chooses the video among the files, or gives why there is none.
	Pick  func([]File) (int, error)
	Title Title
	// ID is what the release is known by, and Kept what it takes to find it again later.
	ID   string
	Kept []byte
}

// Title is what the video is of, for the screens that play it.
type Title struct {
	MediaID  int64  `json:"mediaId"` // 0 when it isn't in the library
	Type     string `json:"type"`    // movie or tv
	TMDBID   int64  `json:"tmdbId"`
	Name     string `json:"title"`
	Season   int    `json:"season"`
	Episode  int    `json:"episode"`
	Line     string `json:"line"` // of an episode: "S01E02 Name"
	Poster   string `json:"poster"`
	Backdrop string `json:"backdrop"`
}

// Status is how a stream is doing.
type Status struct {
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	// Peers are those it is connected with, and Seeds those of them that have all.
	Peers int   `json:"peers"`
	Seeds int   `json:"seeds"`
	Speed int64 `json:"speed"` // bytes a second
	Size  int64 `json:"size"`  // of the video
	// Ahead is how much of the video is in memory from where they watch.
	Ahead int64 `json:"ahead"`
	// Late is true when it takes so long that another torrent is a better idea.
	Late bool `json:"late"`
}

// Engine does the streams. It connects with nobody while there are none.
type Engine struct {
	Settings func() config.Stream
	Log      *slog.Logger
	// Limits are those of qBittorrent now, in bytes a second; 0 is none. It may be nil.
	Limits func(context.Context) (down, up int64, err error)
	// Change is for the tests.
	Change func(*torrent.ClientConfig)

	mu      sync.Mutex
	client  *torrent.Client
	inside  *inside
	streams map[string]*Stream
	opening int
	speed   limits
}

// Stream is a video that comes from a torrent.
type Stream struct {
	ID     string
	Source Source
	By     string // who opened it

	e       *Engine
	ctx     context.Context
	end     context.CancelFunc
	t       *torrent.Torrent
	memory  *memory
	began   time.Time
	started chan struct{} // closed once it is ready or failed
	subs    subtitles
	index   index

	mu      sync.Mutex
	state   string
	err     error
	file    *torrent.File
	media   jellyfin.Source
	head    torrent.Reader // reads ahead of who watches, but gives nothing to anybody
	at      int64          // where they watch
	from    int            // the pieces it wants for later, up to but without to
	to      int
	touched time.Time
	read    time.Time
	resting bool
	users   int
	speed   float64
	before  int64 // what had come in a second ago
}

func newID() string { return strings.ToLower(rand.Text()) }

// Open starts a stream and returns at once: Status tells how it goes.
func (e *Engine) Open(by string, src Source) (*Stream, error) { return e.OpenInstead(by, src, "") }

// OpenInstead opens one that takes the place of another, which plays until this one can.
// So for a moment there can be one more than there may be.
func (e *Engine) OpenInstead(by string, src Source, instead string) (*Stream, error) {
	set := e.Settings()
	if !set.Enabled {
		return nil, ErrOff
	}
	var spec *torrent.TorrentSpec
	var err error
	if src.Magnet != "" {
		spec, err = torrent.TorrentSpecFromMagnetUri(src.Magnet)
	} else {
		var mi *metainfo.MetaInfo
		if mi, err = metainfo.Load(strings.NewReader(string(src.Torrent))); err == nil {
			spec, err = torrent.TorrentSpecFromMetaInfoErr(mi)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("this torrent can't be read: %w", err)
	}
	// Those would have seer ask any address for the video.
	spec.Webseeds, spec.Sources = nil, nil

	e.mu.Lock()
	defer e.mu.Unlock()
	// What this person opened before and doesn't watch makes place.
	most := max(set.Streams, 1)
	room := most
	if old := e.streams[instead]; old != nil && old.inUse() {
		if old.t.InfoHash() == spec.InfoHash {
			return nil, ErrSame
		}
		room++
	}
	for id, s := range e.streams {
		// The same torrent again is after a browser that crashed, or on another device.
		again := s.By == by && s.t.InfoHash() == spec.InfoHash
		if again || !s.inUse() && (s.By == by || len(e.streams) >= room) {
			delete(e.streams, id)
			s.stop()
		}
	}
	if len(e.streams) >= room {
		return nil, FullError{most}
	}
	limit := max(int64(set.BufferMB)<<20, smallest)
	if free, ok := freeMemory(); ok {
		limit = min(limit, free*6/10)
		if limit < smallest {
			return nil, ErrMemory
		}
	}
	if err := e.start(set); err != nil {
		return nil, err
	}
	m := newMemory(limit)
	spec.Storage = m
	t, fresh, err := e.client.AddTorrentSpec(spec)
	if err != nil {
		return nil, err
	}
	if !fresh {
		// Two readers in one buffer would push each other out of it.
		return nil, errors.New("somebody else is streaming this torrent right now")
	}
	m.gone = func(l []int) {
		for _, i := range l {
			if t.Info() != nil && i < t.NumPieces() {
				t.Piece(i).UpdateCompletion()
			}
		}
	}
	s := &Stream{ID: newID(), Source: src, By: by, e: e, t: t, memory: m, state: Finding, began: time.Now(), touched: time.Now(), read: time.Now(), started: make(chan struct{})}
	s.ctx, s.end = context.WithCancel(context.Background())
	if e.streams == nil {
		e.streams = map[string]*Stream{}
	}
	e.streams[s.ID] = s
	go s.run()
	go s.measure()
	return s, nil
}

// start connects with the network of torrents. e.mu is held.
func (e *Engine) start(set config.Stream) error {
	if e.client != nil {
		return nil
	}
	c := torrent.NewDefaultClientConfig()
	c.Slogger = slog.New(slog.DiscardHandler)
	c.NoDefaultPortForwarding = true // the router stays as it is
	c.ListenPort = set.Port
	c.DefaultStorage = newMemory(smallest) // each torrent has its own
	c.EstablishedConnsPerTorrent = 80
	c.Seed = false
	c.DownloadRateLimiter, c.UploadRateLimiter = e.speed.start()
	if e.Change != nil {
		e.Change(c)
	}
	client, err := torrent.NewClient(c)
	if err != nil && c.ListenPort != 0 {
		e.Log.Warn("streaming can't use the port in the settings, and takes another", "port", c.ListenPort, "err", err)
		c.ListenPort = 0
		client, err = torrent.NewClient(c)
	}
	if err != nil {
		return fmt.Errorf("can't connect with the network of torrents: %w", err)
	}
	in, err := newInside(e)
	if err != nil {
		client.Close()
		return err
	}
	e.client, e.inside = client, in
	go e.limit(e.speed.now())
	return nil
}

// Get gives a stream that is still there.
func (e *Engine) Get(id string) (*Stream, error) {
	if e == nil {
		return nil, ErrGone
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if s := e.streams[id]; s != nil && id != "" {
		return s, nil
	}
	return nil, ErrGone
}

// Close ends a stream, unless something plays it.
func (e *Engine) Close(id string) {
	if e == nil {
		return
	}
	e.mu.Lock()
	s := e.streams[id]
	if s != nil && !s.inUse() {
		delete(e.streams, id)
	} else {
		s = nil
	}
	e.mu.Unlock()
	if s != nil {
		s.stop()
		e.rest()
	}
}

// Run ends the streams that nobody watches any more, until ctx ends.
func (e *Engine) Run(ctx context.Context) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			e.Stop()
			return
		case <-t.C:
			e.sweep(time.Now())
			e.mu.Lock()
			busy := e.client != nil
			e.mu.Unlock()
			if busy {
				e.limit(e.speed.now())
			}
		}
	}
}

func (e *Engine) sweep(now time.Time) {
	e.mu.Lock()
	var old, idle []*Stream
	for id, s := range e.streams {
		s.mu.Lock()
		switch {
		case s.users == 0 && now.Sub(s.touched) > unused:
			old = append(old, s)
			delete(e.streams, id)
		case !s.resting && s.state == Ready && now.Sub(s.read) > restAfter:
			idle = append(idle, s)
		}
		s.mu.Unlock()
	}
	e.mu.Unlock()
	for _, s := range old {
		s.stop()
	}
	for _, s := range idle {
		s.doze()
	}
	if len(old) > 0 {
		e.rest()
	}
}

// rest lets go of the network when nothing streams.
func (e *Engine) rest() {
	e.mu.Lock()
	var client *torrent.Client
	var in *inside
	if len(e.streams) == 0 {
		client, in = e.client, e.inside
		e.client, e.inside = nil, nil
	}
	e.mu.Unlock()
	if client != nil {
		client.Close()
		in.close()
		e.Log.Info("no streams left, disconnected from the network of torrents")
	}
}

// Stop ends everything.
func (e *Engine) Stop() {
	e.mu.Lock()
	all := e.streams
	e.streams = nil
	e.mu.Unlock()
	for _, s := range all {
		s.stop()
	}
	e.rest()
}

func (s *Stream) stop() {
	s.end()
	s.mu.Lock()
	if s.state != Failed {
		s.state, s.err = Failed, ErrGone
	}
	head := s.head
	s.head = nil
	s.mu.Unlock()
	if head != nil {
		_ = head.Close()
	}
	stats := s.t.Stats()
	s.t.Drop()
	_ = s.memory.close()
	s.e.Log.Info("stream ended", "release", s.Source.Name, "after", time.Since(s.began).Round(time.Second).String(),
		"downloadedMB", stats.BytesReadData.Int64()>>20, "uploadedMB", stats.BytesWrittenData.Int64()>>20)
}

// Use tells that something plays the stream, which keeps it until Release.
func (s *Stream) Use() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.users++; s.users == 1 {
		s.t.AllowDataDownload()
		s.t.AllowDataUpload()
	}
}

// Release is for when that is over. What came in stays for a moment, for who goes on
// after all, but nothing more is fetched or shared: that would only keep the
// connection busy.
func (s *Stream) Release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users--
	s.touched = time.Now()
	if s.users == 0 {
		s.t.DisallowDataDownload()
		s.t.DisallowDataUpload()
	}
}

func (s *Stream) inUse() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.users > 0 }

// run gets the stream going.
func (s *Stream) run() {
	defer close(s.started)
	err := s.prepare()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return
	}
	took := time.Since(s.began).Round(100 * time.Millisecond)
	if err != nil {
		s.state, s.err = Failed, err
		s.e.Log.Warn("a torrent can't be streamed", "release", s.Source.Name, "after", took.String(), "peers", s.t.Stats().ActivePeers, "err", err)
		return
	}
	s.state = Ready
	s.e.Log.Info("stream ready", "release", s.Source.Name, "file", path.Base(s.file.Path()), "after", took.String(), "peers", s.t.Stats().ActivePeers, "buffer", s.memory.max>>20)
}

func (s *Stream) prepare() error {
	select {
	case <-s.ctx.Done():
		return s.ctx.Err()
	case <-time.After(findTime):
		return errNobody
	case <-s.t.GotInfo():
	}
	all := s.t.Files()
	list := make([]File, len(all))
	for i, f := range all {
		list[i] = File{f.DisplayPath(), f.Length()}
	}
	i, err := s.Source.Pick(list)
	if err != nil {
		return err
	}
	if i < 0 || i >= len(all) || all[i].Length() == 0 {
		return ErrNoVideo
	}
	s.mu.Lock()
	s.file, s.state = all[i], Reading
	s.mu.Unlock()
	s.pin()
	s.watchAt(0)

	ctx, cancel := context.WithTimeout(s.ctx, readTime)
	defer cancel()
	// Most kinds of file have a list of where everything is at their end.
	go s.fetch(max(all[i].Length()-nearby/2, 0))
	media, err := s.e.probe(ctx, s)
	if err != nil {
		if ctx.Err() != nil && s.ctx.Err() == nil {
			return errSlow
		}
		return err
	}
	s.findSubtitles(all, i, &media)
	s.mu.Lock()
	s.media = media
	s.mu.Unlock()
	return nil
}

// fetch gets the file from a place on until its end, for later.
func (s *Stream) fetch(from int64) {
	r := s.reader(s.ctx, false)
	defer r.Close()
	if _, err := r.Seek(from, io.SeekStart); err == nil {
		_, _ = io.Copy(io.Discard, r)
	}
}

// measure keeps how fast it comes in.
func (s *Stream) measure() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-t.C:
			stats := s.t.Stats()
			now := stats.BytesReadUsefulData.Int64()
			s.mu.Lock()
			s.speed += (float64(now-s.before) - s.speed) / 4
			s.before = now
			s.mu.Unlock()
		}
	}
}

// late is after how long another torrent is a better idea.
const late = 20 * time.Second

// Status tells how it goes, and keeps the stream for who asks.
func (s *Stream) Status() Status {
	stats := s.t.Stats()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.touched = time.Now()
	out := Status{State: s.state, Peers: stats.ActivePeers, Seeds: stats.ConnectedSeeders, Speed: int64(s.speed)}
	if s.err != nil {
		out.Error = s.err.Error()
	}
	out.Late = s.state != Ready && time.Since(s.began) > late
	if s.file == nil {
		return out
	}
	out.Size = s.file.Length()
	if s.state == Ready || s.state == Reading {
		first, last := s.pieceAt(s.at), s.pieceAt(out.Size-1)
		if n := s.memory.ready(first, last); n > 0 {
			end := int64(first+n)*s.t.Info().PieceLength - s.file.Offset()
			out.Ahead = max(min(end, out.Size)-s.at, 0)
		}
	}
	return out
}

// Started waits until it is ready, or gives why it won't be.
func (s *Stream) Started(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.ctx.Done():
		return ErrGone
	case <-s.started:
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// Media is what the video is made of, once it is ready.
func (s *Stream) Media() jellyfin.Source { s.mu.Lock(); defer s.mu.Unlock(); return s.media }

// Name is that of the file.
func (s *Stream) Name() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return ""
	}
	return path.Base(s.file.DisplayPath())
}

func (s *Stream) pieceAt(off int64) int {
	return int((s.file.Offset() + max(off, 0)) / s.t.Info().PieceLength)
}

// watchAt has the buffer follow who watches: most of it is for what comes, and a
// small part for what was, to go back a bit. What comes first is fetched first:
// a torrent would else begin with the parts that few people have.
func (s *Stream) watchAt(off int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return
	}
	s.read = time.Now()
	same := s.head != nil && s.pieceAt(off) == s.pieceAt(s.at)
	s.at = off
	if same {
		return
	}
	ahead := s.memory.max * 4 / 5
	last := s.pieceAt(min(off+ahead, s.file.Length()-1))
	s.memory.keep(s.pieceAt(off-s.memory.max/10), last)
	// A reader only wants pieces while it reads, so this one tries to and gives up.
	// The one before it goes afterwards, or its requests would be cancelled.
	head := s.file.NewReader()
	head.SetContext(givenUp)
	head.SetReadahead(min(ahead, soon))
	_, _ = head.Seek(off, io.SeekStart)
	_, _ = head.Read(make([]byte, 1))
	from, to := s.pieceAt(off), last+1
	s.t.DownloadPieces(from, to)
	if s.head != nil {
		_ = s.head.Close()
	}
	s.unwant(from, to)
	s.head, s.resting, s.from, s.to = head, false, from, to
}

// unwant has the torrent no longer fetch the pieces that the last call of watchAt
// asked for, but those between from and to. s.mu is held.
func (s *Stream) unwant(from, to int) {
	if a, b := s.from, min(s.to, from); a < b {
		s.t.CancelPieces(a, b)
	}
	if a, b := max(s.from, to), s.to; a < b {
		s.t.CancelPieces(a, b)
	}
}

// soon is how much of what comes goes before the rest.
const soon = 64 << 20

var givenUp = func() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}()

// doze gives the memory back of a video that is paused for long. It fetches again
// what it needs when they go on.
func (s *Stream) doze() {
	s.mu.Lock()
	if s.head != nil {
		_ = s.head.Close()
	}
	s.unwant(s.to, s.to)
	s.head, s.resting, s.from, s.to = nil, true, 0, 0
	s.mu.Unlock()
	s.memory.empty()
}

type reader struct {
	torrent.Reader
	s    *Stream
	pos  int64
	lead bool // the buffer follows it
	// later is how much it reads in a row before the buffer follows it.
	later int64
}

func (s *Stream) reader(ctx context.Context, lead bool) *reader {
	r := s.file.NewReader()
	r.SetContext(ctx)
	r.SetResponsive()
	r.SetReadahead(nearby)
	return &reader{Reader: r, s: s, lead: lead}
}

func (r *reader) Read(b []byte) (int, error) {
	if r.lead {
		r.s.watchAt(r.pos)
	}
	n, err := r.Reader.Read(b)
	r.pos += int64(n)
	if r.later > 0 && !r.lead {
		r.later -= int64(n)
		r.lead = r.later <= 0
	}
	return n, err
}

func (r *reader) Seek(off int64, whence int) (int64, error) {
	at, err := r.Reader.Seek(off, whence)
	if err == nil {
		r.pos = at
	}
	return at, err
}

// Serve sends the video, or the part of it that is asked for. It waits for what
// isn't there yet.
func (s *Stream) Serve(w http.ResponseWriter, r *http.Request, kind string) { s.serve(w, r, kind, 0) }

func (s *Stream) serve(w http.ResponseWriter, r *http.Request, kind string, later int64) {
	s.mu.Lock()
	ok := s.file != nil
	s.mu.Unlock()
	if !ok || s.ctx.Err() != nil {
		http.Error(w, ErrGone.Error(), http.StatusNotFound)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(s.ctx, cancel)()
	rd := s.reader(ctx, later == 0)
	rd.later = later
	defer rd.Close()
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Accel-Buffering", "no") // nginx would first save it
	http.ServeContent(w, r, "", time.Time{}, rd)
}

// inside serves the videos to programs on this computer only: ffmpeg looks what a
// video is made of, and jumps through it for that.
type inside struct {
	l   net.Listener
	srv *http.Server
}

func newInside(e *Engine) (*inside, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, err := e.Get(strings.TrimPrefix(r.URL.Path, "/"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		later := int64(0)
		if r.URL.RawQuery == converting {
			later = nearby / 4
		}
		s.serve(w, r, "application/octet-stream", later)
	})}
	go func() { _ = srv.Serve(l) }()
	return &inside{l, srv}, nil
}

func (i *inside) url(s *Stream) string { return "http://" + i.l.Addr().String() + "/" + s.ID }
func (i *inside) close()               { _ = i.srv.Close() }
