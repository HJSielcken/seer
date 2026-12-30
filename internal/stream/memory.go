package stream

import (
	"context"
	"errors"
	"io"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
)

// memory keeps the pieces of one torrent, and never more than max bytes of
// them. Nothing of it goes to disk.
//
// What is around the place where somebody watches stays: window says which
// pieces those are. The others go first, the one used longest ago before the rest.
//
// The pieces are outside of Go's heap. A buffer of a gigabyte in it would let the
// rest of seer collect a gigabyte of garbage too, before Go cleans up.
type memory struct {
	max int64

	mu     sync.Mutex
	used   int64
	pieces map[int]*piece
	from   int // the window: these pieces and those up to to are wanted
	to     int
	pinned map[int]bool // those that stay as well
	free   [][]byte     // of pieces that went, all of size
	size   int64        // of a piece
	closed bool
	gone   func([]int) // told which complete pieces went
}

type piece struct {
	m      *memory
	index  int
	length int64
	b      []byte
	done   bool // complete and right
	// broken is a piece that went while it was only partly there. What still
	// comes of it is of no use, until the torrent starts over with it.
	broken bool
	used   time.Time
}

var errGone = errors.New("this piece is no longer in memory")

func newMemory(limit int64) *memory { return &memory{max: limit, pieces: map[int]*piece{}} }

func (m *memory) OpenTorrent(_ context.Context, info *metainfo.Info, _ metainfo.Hash) (storage.TorrentImpl, error) {
	m.mu.Lock()
	m.size = info.PieceLength
	m.mu.Unlock()
	capacity := func() (int64, bool) { return m.max, true }
	return storage.TorrentImpl{Capacity: &capacity, Close: m.close, Piece: func(p metainfo.Piece) storage.PieceImpl {
		m.mu.Lock()
		defer m.mu.Unlock()
		x := m.pieces[p.Index()]
		if x == nil {
			x = &piece{m: m, index: p.Index(), length: p.Length()}
			m.pieces[p.Index()] = x
		}
		return x
	}}, nil
}

func (m *memory) close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	for _, p := range m.pieces {
		if p.b != nil {
			m.unmap(p.b)
			p.b, p.done = nil, false
		}
	}
	for _, b := range m.free {
		m.unmap(b)
	}
	m.free, m.used = nil, 0
	return nil
}

// keep moves the window.
func (m *memory) keep(from, to int) {
	m.mu.Lock()
	m.from, m.to = from, to
	m.mu.Unlock()
}

// pin has pieces stay wherever somebody watches.
func (m *memory) pin(l ...int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pinned = map[int]bool{}
	for _, i := range l {
		m.pinned[i] = true
	}
}

// holds is how many bytes it has now.
func (m *memory) holds() int64 { m.mu.Lock(); defer m.mu.Unlock(); return m.used }

// allocate gives room for a piece. Each has the size of a whole one, so that the
// room of any piece fits any other.
func (m *memory) allocate() ([]byte, error) {
	if n := len(m.free); n > 0 {
		b := m.free[n-1]
		m.free = m.free[:n-1]
		return b, nil
	}
	return syscall.Mmap(-1, 0, int(m.size), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
}

func (m *memory) unmap(b []byte) { _ = syscall.Munmap(b) }

// makeRoom lets pieces go until there is room for one more. Those in the window
// stay, also when that takes a bit more than max for a while: the window is
// smaller than max, and only what still comes in adds to it.
func (m *memory) makeRoom() (gone []int) {
	for m.used+m.size > m.max {
		var old *piece
		for _, p := range m.pieces {
			if p.b != nil && (p.index < m.from || p.index > m.to) && !m.pinned[p.index] && (old == nil || p.used.Before(old.used)) {
				old = p
			}
		}
		if old == nil {
			return gone
		}
		if old.done {
			gone = append(gone, old.index)
		} else {
			old.broken = true
		}
		m.free = append(m.free, old.b)
		old.b, old.done = nil, false
		m.used -= m.size
	}
	return gone
}

func (p *piece) ReadAt(b []byte, off int64) (int, error) {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	if p.b == nil || p.broken {
		return 0, errGone
	}
	if off >= p.length {
		return 0, io.EOF
	}
	p.used = time.Now()
	n := copy(b, p.b[off:p.length])
	if n < len(b) {
		return n, io.EOF
	}
	return n, nil
}

func (p *piece) WriteAt(b []byte, off int64) (int, error) {
	m := p.m
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case m.closed:
		return 0, errGone
	case p.broken:
		return len(b), nil
	case off+int64(len(b)) > p.length:
		return 0, io.ErrShortWrite
	}
	if p.b == nil {
		gone := m.makeRoom()
		if len(gone) > 0 && m.gone != nil {
			// The torrent may hold its lock here, and needs it to hear this.
			go m.gone(slices.Clone(gone))
		}
		room, err := m.allocate()
		if err != nil {
			return 0, err
		}
		p.b = room
		m.used += m.size
	}
	p.used = time.Now()
	return copy(p.b[off:], b), nil
}

func (p *piece) MarkComplete() error {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	if p.b == nil || p.broken {
		return errGone
	}
	p.done = true
	return nil
}

func (p *piece) MarkNotComplete() error {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	p.done, p.broken = false, false
	return nil
}

func (p *piece) Completion() storage.Completion {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	return storage.Completion{Ok: true, Complete: p.done}
}

// ready is how many pieces from index on are complete, up to and including last.
func (m *memory) ready(index, last int) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for i := index; i <= last; i++ {
		if p := m.pieces[i]; p == nil || !p.done {
			break
		}
		n++
	}
	return n
}

// read copies from a complete piece, and gives 0 when it isn't there. It doesn't count as
// use, so it keeps no piece in memory.
func (m *memory) read(index int, b []byte, off int64) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.pieces[index]
	if p == nil || !p.done || p.b == nil || off >= p.length {
		return 0
	}
	return copy(b, p.b[off:p.length])
}

// empty gives all of it back. Who needs a piece gets it anew.
func (m *memory) empty() {
	m.mu.Lock()
	var gone []int
	for _, p := range m.pieces {
		if p.b == nil {
			continue
		}
		if p.done {
			gone = append(gone, p.index)
		} else {
			p.broken = true
		}
		m.unmap(p.b)
		p.b, p.done = nil, false
	}
	for _, b := range m.free {
		m.unmap(b)
	}
	m.free, m.used = nil, 0
	m.mu.Unlock()
	if m.gone != nil {
		m.gone(gone)
	}
}
