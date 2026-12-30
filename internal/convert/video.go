package convert

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
)

var (
	// ErrNoPiece is for one that the video doesn't have.
	ErrNoPiece = errors.New("the video has no such piece")
	errClosed  = errors.New("this video is no longer converted")
	errJumped  = errors.New("somebody jumped to elsewhere in the video")
)

const (
	aheadBytes  = 48 << 20 // how much is made before who watches needs it
	aheadTime   = 90.0
	behindBytes = 32 << 20
	nearPieces  = 3 // which ffmpeg gets to sooner than when it starts anew
	idleAfter   = 5 * time.Minute
)

// Video is one that is converted for one device. Which part ffmpeg makes follows which
// pieces are asked for.
type Video struct {
	e      *Engine
	want   Want
	bin    string
	starts []float64 // of the pieces
	ctx    context.Context
	end    context.CancelFunc

	mu     sync.Mutex
	news   chan struct{} // closed at every change, and then there is another
	init   []byte
	made   made
	pieces map[int][]byte
	wanted int
	asked  time.Time
	run    *run
	way    int // the recipe that worked
}

// run is one ffmpeg, from a piece on.
type run struct {
	next int // the piece it works on
	over bool
	err  error
	end  context.CancelFunc
}

// Open prepares a video. Nothing is done until a piece is asked for.
func (e *Engine) Open(w Want) (*Video, error) {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, ErrNoFFmpeg
	}
	v := &Video{e: e, want: w, bin: bin, news: make(chan struct{}), pieces: map[int][]byte{}}
	if v.starts = w.Cuts; !w.CopyPicture {
		v.starts = evenly(w.Duration)
	}
	if len(v.starts) == 0 {
		return nil, ErrNoPiece
	}
	v.ctx, v.end = context.WithCancel(context.Background())
	return v, nil
}

// Close ends it and gives the memory back.
func (v *Video) Close() {
	v.end()
	v.mu.Lock()
	defer v.mu.Unlock()
	v.pieces, v.init = map[int][]byte{}, nil
	v.tell()
}

func (v *Video) tell() { close(v.news); v.news = make(chan struct{}) }

// at is the piece that has a moment.
func (v *Video) at(t float64) int {
	n, found := slices.BinarySearch(v.starts, t)
	if !found {
		n--
	}
	return max(n, 0)
}

// Pieces are the times at which they start.
func (v *Video) Pieces() []float64 { return v.starts }

// List is the playlist with all pieces. name gives what to call them, and -1 is the init.
func (v *Video) List(name func(int) string) string {
	var b strings.Builder
	longest := 0.0
	lasts := func(i int) float64 {
		if i+1 < len(v.starts) {
			return v.starts[i+1] - v.starts[i]
		}
		return max(v.want.Duration-v.starts[i], .1)
	}
	for i := range v.starts {
		longest = max(longest, lasts(i))
	}
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-INDEPENDENT-SEGMENTS\n#EXT-X-MAP:URI=\"%s\"\n", int(math.Ceil(longest)), name(-1))
	for i := range v.starts {
		fmt.Fprintf(&b, "#EXTINF:%.3f,\n%s\n", lasts(i), name(i))
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	return b.String()
}

// Init is the start of every piece: what the video is made of. The first time ffmpeg has to
// start for it, and it does so at the time where they are going to watch.
func (v *Video) Init(ctx context.Context, from float64) ([]byte, error) {
	return v.wait(ctx, v.at(from), func() ([]byte, bool) { return v.init, v.init != nil })
}

// Codecs names what is in it, for a playlist. It is empty before Init, or when one of them
// isn't known.
func (v *Video) Codecs() string {
	v.mu.Lock()
	defer v.mu.Unlock()
	tracks := 1
	if v.want.Audio >= 0 {
		tracks = 2
	}
	if len(v.made.codecs) != tracks {
		return ""
	}
	return strings.Join(v.made.codecs, ",")
}

// Piece gives one of them, and has it made when it isn't there. An empty one is after the
// end of a video that is shorter than its file says.
func (v *Video) Piece(ctx context.Context, n int) ([]byte, error) {
	if n < 0 || n >= len(v.starts) {
		return nil, ErrNoPiece
	}
	return v.wait(ctx, n, func() ([]byte, bool) { b, ok := v.pieces[n]; return b, ok })
}

func (v *Video) wait(ctx context.Context, n int, has func() ([]byte, bool)) ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.wanted, v.asked = n, time.Now()
	v.tell()
	var mine *run
	for {
		if v.ctx.Err() != nil {
			return nil, errClosed
		}
		if b, ok := has(); ok {
			return b, nil
		}
		r := v.run
		switch {
		case r != nil && r == mine && r.over && r.err != nil:
			return nil, r.err
		case r != nil && !r.over && n >= r.next && n <= r.next+nearPieces:
			// It comes.
		case mine != nil:
			return nil, errJumped
		default:
			mine = v.start(n)
		}
		news := v.news
		v.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-news:
		}
		v.mu.Lock()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
}

// start has ffmpeg begin at a piece. v.mu is held.
func (v *Video) start(n int) *run {
	if v.run != nil {
		v.run.end()
	}
	ctx, cancel := context.WithCancel(v.ctx)
	r := &run{next: n, end: cancel}
	v.run = r
	go v.work(ctx, r, n)
	return r
}

func (v *Video) work(ctx context.Context, r *run, from int) {
	defer r.end()
	if v.want.Starts != nil {
		v.want.Starts(v.starts[from])
	}
	v.mu.Lock()
	way := v.way
	v.mu.Unlock()
	all := v.e.recipes(v.want)
	var failed []recipe
	var err error
	for ; way < len(all); way++ {
		var came bool
		if came, err = v.cook(ctx, r, all[way], from); came || ctx.Err() != nil {
			break
		}
		v.e.Log.Warn("ffmpeg can't make this video", "title", v.want.Name, "on", all[way].name, "err", err)
		failed = append(failed, all[way])
	}
	if way < len(all) && ctx.Err() == nil {
		for _, x := range failed {
			v.e.failed(v.want, x)
		}
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if way < len(all) {
		v.way = way
	}
	r.over = true
	if r.err = err; err == nil && ctx.Err() != nil {
		r.err = errJumped
	}
	if v.run == r && r.err == nil {
		for i := r.next; i < len(v.starts); i++ {
			v.pieces[i] = []byte{} // the video ended
		}
	}
	v.tell()
}

// cook runs ffmpeg and cuts what it gives into pieces. came tells whether there was any
// video.
func (v *Video) cook(ctx context.Context, r *run, x recipe, from int) (came bool, err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := command(ctx, v.bin, x.args(v.want, v.starts[from])...)
	said := &tail{}
	cmd.Stderr = said
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return false, err
	}
	began := time.Now()
	if err := cmd.Start(); err != nil {
		return false, err
	}
	var rested time.Duration
	var first time.Duration
	at, finish, err := v.cut(ctx, r, out, from, func() bool {
		if !came {
			came, first = true, time.Since(began)
		}
		since := time.Now()
		ok := v.rest(ctx)
		rested += time.Since(since)
		return ok
	})
	stopped := ctx.Err() != nil
	idle := errors.Is(err, errIdle)
	cancel()
	if e := cmd.Wait(); !stopped && !idle && e != nil {
		err = errors.New(firstLine(said.String(), e))
	}
	if !stopped && err == nil && came {
		if v.want.Duration-at > endTime {
			err = errBroke
		} else {
			finish()
		}
	}
	if worked := time.Since(began) - rested; came {
		done := at - v.starts[from]
		v.e.Log.Info("converted a part of a stream", "title", v.want.Name, "on", x.name, "from", int(v.starts[from]), "seconds", int(done),
			"first", first.Round(10*time.Millisecond).String(), "timesAsFast", math.Round(done/worked.Seconds()*10)/10)
	}
	if stopped {
		return came, nil
	}
	return came, err
}

// endTime is how much shorter a video can be than its file says. A file that stops coming
// looks the same to ffmpeg as one that ends.
const endTime = 90.0

var errBroke = errors.New("the video stopped coming")

var errIdle = errors.New("nobody asked for more of the video")

// cut reads the fragments. next is called after every one, and stops it when it is false.
// finish is for the last piece, once it is sure that the video ended.
func (v *Video) cut(ctx context.Context, r *run, out io.Reader, from int, next func() bool) (at float64, finish func(), err error) {
	var start, moof []byte
	var m made
	piece, empty := bytes.Buffer{}, true
	n := from
	store := func() {
		v.mu.Lock()
		if v.run == r && v.ctx.Err() == nil {
			v.pieces[n] = bytes.Clone(piece.Bytes())
			r.next = n + 1
			v.forget()
			v.tell()
		}
		v.mu.Unlock()
		piece.Reset()
		n++
	}
	finish = func() {
		if !empty {
			store()
		}
	}
	at = v.starts[from]
	for {
		kind, b, err := readBox(out)
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				err = nil
			}
			return at, finish, err
		}
		switch kind {
		case "ftyp":
			start = b
		case "moov":
			start = append(start, b...)
			m = readInit(b[8:])
			v.mu.Lock()
			if v.init == nil && v.ctx.Err() == nil {
				v.init, v.made = start, m
				v.tell()
			}
			v.mu.Unlock()
		case "moof":
			moof = b
		case "mdat":
			begins, ok := m.begins(moof)
			if ok {
				at = begins
				// ffmpeg can start a bit early.
				if empty && begins < v.starts[from]-.05 {
					continue
				}
				for !empty && n+1 < len(v.starts) && begins >= v.starts[n+1]-.05 {
					store()
				}
			}
			empty = false
			piece.Write(moof)
			piece.Write(b)
			if !next() {
				if ctx.Err() == nil {
					return at, finish, errIdle
				}
				return at, finish, nil
			}
		}
	}
}

// rest waits while there is enough for who watches. It is false when that takes long.
func (v *Video) rest(ctx context.Context) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	for {
		if ctx.Err() != nil {
			return false
		}
		size, last := 0, v.wanted
		for i := v.wanted + 1; v.pieces[i] != nil; i++ {
			size, last = size+len(v.pieces[i]), i
		}
		if last < v.wanted+2 || size < aheadBytes && v.starts[last]-v.starts[v.wanted] < aheadTime {
			return true
		}
		left := time.Until(v.asked.Add(idleAfter))
		if left <= 0 {
			return false
		}
		news := v.news
		v.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-news:
		case <-time.After(left):
		}
		v.mu.Lock()
	}
}

// forget lets pieces go that are behind who watches, or of where they were before. v.mu is
// held.
func (v *Video) forget() {
	size := 0
	for i := v.wanted - 1; i >= 0 && v.pieces[i] != nil && size < behindBytes; i-- {
		size += len(v.pieces[i])
	}
	first := v.wanted
	for left := size; first > 0 && v.pieces[first-1] != nil && left > 0; first-- {
		left -= len(v.pieces[first-1])
	}
	last := v.wanted
	for v.pieces[last+1] != nil {
		last++
	}
	if v.run != nil { // what it makes now need not join up yet
		last = max(last, v.run.next)
	}
	for i := range v.pieces {
		if i < first || i > last {
			delete(v.pieces, i)
		}
	}
}

// tail keeps the first of what ffmpeg says.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, b[:min(len(b), 4<<10-len(t.b))]...)
	return len(b), nil
}

func (t *tail) String() string { t.mu.Lock(); defer t.mu.Unlock(); return string(t.b) }
