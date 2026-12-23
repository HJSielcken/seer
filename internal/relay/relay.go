// Package relay lets a page in the browser be a BitTorrent client. A browser
// can't open TCP or UDP connections, so seer asks the trackers for peers and
// passes bytes between the page and the peers. It keeps and understands
// nothing else: the pieces are chosen, checked and played in the page
// (web/src/torrent.js).
//
// Everything of one page goes over one streamed answer (down) and small
// requests (up), as frames: the number of a connection (4 bytes), a kind
// (1 byte), the length of the data (4 bytes) and the data.
package relay

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"syscall"
	"time"
)

// Kinds of frames. The page sends Connect, Data and Close.
const (
	Peers   = 'p' // addresses that have the torrent, as JSON
	Connect = 'c' // the address to connect to, as text
	Open    = 'o' // connected: the 8 bytes that say what the peer supports
	Data    = 'd'
	Close   = 'x'
	Alive   = 'a' // nothing, so that no proxy in between hangs up
)

const (
	maxSessions = 4
	maxConns    = 50
	maxFrame    = 1 << 20
	protocol    = "\x13BitTorrent protocol"
)

var (
	ErrBusy    = errors.New("too many streams at the same time")
	ErrGone    = errors.New("this stream has ended")
	errFrame   = errors.New("not a frame")
	errAddress = errors.New("not a public address")
)

// Relay holds the streams that are open.
type Relay struct {
	mu       sync.Mutex
	sessions map[string]*Session
}

// Session is one torrent that one page plays.
type Session struct {
	hash     [20]byte
	id       [20]byte // what seer calls itself to peers
	trackers []string
	owner    string
	out      chan []byte
	started  bool

	mu    sync.Mutex
	conns map[uint32]*conn
}

type conn struct {
	send   chan []byte
	cancel context.CancelFunc
}

// New prepares a stream of the torrent with this info hash. It begins with Run.
func (r *Relay) New(owner, infoHash string, trackers []string) (string, error) {
	s := &Session{owner: owner, trackers: trackers, out: make(chan []byte, 16), conns: map[uint32]*conn{}}
	h, err := hex.DecodeString(infoHash)
	if err != nil || len(h) != 20 {
		return "", errors.New("this torrent has no usable info hash")
	}
	copy(s.hash[:], h)
	copy(s.id[:], "-SE0001-")
	_, _ = rand.Read(s.id[8:])
	key := rand.Text()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.sessions) >= maxSessions {
		return "", ErrBusy
	}
	if r.sessions == nil {
		r.sessions = map[string]*Session{}
	}
	r.sessions[key] = s
	// A page that never comes for it.
	time.AfterFunc(time.Minute, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if !s.started {
			delete(r.sessions, key)
		}
	})
	return key, nil
}

func (r *Relay) session(key, owner string) (*Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s := r.sessions[key]; s != nil && s.owner == owner {
		return s, nil
	}
	return nil, ErrGone
}

// Run finds peers and hands over what they send, with write, until ctx ends or
// write fails. idle tells that nothing more is waiting.
func (r *Relay) Run(ctx context.Context, key, owner string, write func(frame []byte, idle bool) error) error {
	s, err := r.session(key, owner)
	if err != nil {
		return err
	}
	r.mu.Lock()
	again := s.started
	s.started = true
	r.mu.Unlock()
	if again {
		return ErrGone
	}
	ctx, cancel := context.WithCancel(ctx)
	defer func() {
		cancel()
		r.mu.Lock()
		delete(r.sessions, key)
		r.mu.Unlock()
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, c := range s.conns {
			c.cancel()
		}
		s.conns = nil
	}()
	for _, t := range s.trackers {
		go s.follow(ctx, t)
	}
	alive := time.NewTicker(15 * time.Second)
	defer alive.Stop()
	if err := write(frame(0, Alive, nil), true); err != nil {
		return err
	}
	for {
		var f []byte
		select {
		case <-ctx.Done():
			return nil
		case f = <-s.out:
		case <-alive.C:
			f = frame(0, Alive, nil)
		}
		if err := write(f, len(s.out) == 0); err != nil {
			return err
		}
	}
}

// follow asks one tracker for peers, again and again.
func (s *Session) follow(ctx context.Context, tracker string) {
	for {
		wait := 2 * time.Minute
		peers, err := announce(ctx, tracker, s.hash, s.id)
		if err == nil && len(peers) > 0 {
			b, _ := json.Marshal(peers)
			s.put(ctx, frame(0, Peers, b))
		} else if err != nil {
			wait = 30 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (s *Session) put(ctx context.Context, f []byte) {
	select {
	case s.out <- f:
	case <-ctx.Done():
	}
}

func frame(id uint32, kind byte, data []byte) []byte {
	b := make([]byte, 9, 9+len(data))
	binary.BigEndian.PutUint32(b, id)
	b[4] = kind
	binary.BigEndian.PutUint32(b[5:], uint32(len(data)))
	return append(b, data...)
}

// Send does what the frames of the page say.
func (r *Relay) Send(key, owner string, body io.Reader) error {
	s, err := r.session(key, owner)
	if err != nil {
		return err
	}
	in := bufio.NewReader(body)
	for {
		var head [9]byte
		if _, err := io.ReadFull(in, head[:]); err == io.EOF {
			return nil
		} else if err != nil {
			return errFrame
		}
		id, n := binary.BigEndian.Uint32(head[:]), binary.BigEndian.Uint32(head[5:])
		if n > maxFrame {
			return errFrame
		}
		data := make([]byte, n)
		if _, err := io.ReadFull(in, data); err != nil {
			return errFrame
		}
		switch head[4] {
		case Connect:
			s.connect(id, string(data))
		case Data:
			s.mu.Lock()
			if c := s.conns[id]; c != nil {
				select {
				case c.send <- data:
				default: // it takes nothing any more
					c.cancel()
				}
			}
			s.mu.Unlock()
		case Close:
			s.mu.Lock()
			if c := s.conns[id]; c != nil {
				c.cancel()
			}
			s.mu.Unlock()
		default:
			return errFrame
		}
	}
}

// connect opens a connection in the background. Close follows when it fails.
func (s *Session) connect(id uint32, addr string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conns == nil || s.conns[id] != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &conn{send: make(chan []byte, 256), cancel: cancel}
	full := len(s.conns) >= maxConns
	s.conns[id] = c
	go func() {
		if !full {
			_ = s.talk(ctx, id, addr, c)
		}
		cancel()
		s.mu.Lock()
		over := s.conns == nil
		delete(s.conns, id)
		s.mu.Unlock()
		if !over {
			// Nobody reads out any more when the page leaves just now.
			select {
			case s.out <- frame(id, Close, nil):
			case <-time.After(time.Minute):
			}
		}
	}()
}

// talk shakes hands with a peer and then passes on what both sides say. The
// handshake is seer's own, so that a page can only reach peers of its torrent
// and not just any server.
func (s *Session) talk(ctx context.Context, id uint32, addr string, c *conn) error {
	if _, err := netip.ParseAddrPort(addr); err != nil {
		return err
	}
	nc, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer nc.Close()
	stop := context.AfterFunc(ctx, func() { nc.Close() })
	defer stop()

	hello := []byte(protocol)
	hello = append(hello, 0, 0, 0, 0, 0, 0x10, 0, 0) // supports the extension protocol
	hello = append(append(hello, s.hash[:]...), s.id[:]...)
	_ = nc.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := nc.Write(hello); err != nil {
		return err
	}
	var got [68]byte
	if _, err := io.ReadFull(nc, got[:]); err != nil {
		return err
	}
	if string(got[:20]) != protocol || !bytes.Equal(got[28:48], s.hash[:]) {
		return errors.New("not a peer of this torrent")
	}
	_ = nc.SetDeadline(time.Time{})
	s.put(ctx, frame(id, Open, got[20:28]))

	go func() {
		defer nc.Close()
		for {
			select {
			case <-ctx.Done():
				return
			case b := <-c.send:
				_ = nc.SetWriteDeadline(time.Now().Add(20 * time.Second))
				if _, err := nc.Write(b); err != nil {
					return
				}
			}
		}
	}()
	buf := make([]byte, 64<<10)
	for {
		_ = nc.SetReadDeadline(time.Now().Add(3 * time.Minute))
		n, err := nc.Read(buf)
		if n > 0 {
			s.put(ctx, frame(id, Data, buf[:n]))
		}
		if err != nil {
			return err
		}
	}
}

// dialer only reaches addresses on the internet. The addresses come from
// strangers, and must not lead to anything in the network seer is in.
var dialer = &net.Dialer{Timeout: 8 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
	a, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	if !public(a.Addr()) {
		return errAddress
	}
	return nil
}}

var shared = netip.MustParsePrefix("100.64.0.0/10") // of providers, and of Tailscale

var public = func(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsGlobalUnicast() && !a.IsPrivate() && !shared.Contains(a)
}
