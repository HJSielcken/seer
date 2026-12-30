package stream

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/anacrolix/torrent"

	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/subs"
)

// The subtitles of a stream are the tracks in the video, the files that come with it in
// the torrent, and what somebody adds while they watch. Like the video they are only in
// memory, and gone with the stream.

// Subtitle is one of them that isn't in the video.
type Subtitle struct {
	Key    string
	Name   string // of its file or release
	Lang   string // a code, "" when nobody knows
	Forced bool
	HI     bool
	// Torrent is for a file of the torrent, else it was added.
	Torrent bool
	// Tags and Version are those of subs.Playing.
	Tags    string
	Version int64

	file   *torrent.File
	cues   []subs.Cue // as they came, also when they are cleaned
	tagged bool       // cues has what is for the hearing-impaired
}

// subtitles are those of one stream.
type subtitles struct {
	coming *subs.Coming // nil when the video has none of text
	tracks map[int]int  // of coming.Tracks, by the number that ffmpeg gives them

	mu   sync.Mutex
	list []*Subtitle
	next int
	// changed is what somebody cleaned or restored, and seen the lines they last looked at
	// of a track in the video, which gets more of them. Both by key.
	changed map[string]cleaned
	seen    map[string][]subs.Cue
}

// cleaned tells whether a subtitle shows without what is for the hearing-impaired. It is
// done each time it is read, so what comes in later loses it too.
type cleaned struct {
	on      bool
	version int64
	keep    map[subs.Cue]bool // lines that stay as they are
}

const (
	fromVideo   = 20 * time.Second // to see which tracks there are
	fromTorrent = time.Minute      // for a file beside the video
	largestText = 5 << 20
)

// findSubtitles looks what there is, once the start of the video has come in.
func (s *Stream) findSubtitles(files []*torrent.File, video int, media *jellyfin.Source) {
	s.subs.list = beside(files, video)
	inside := slices.DeleteFunc(slices.Clone(media.Streams), func(x jellyfin.Stream) bool { return x.Type != "Subtitle" })
	readable := map[int]int{}
	if slices.ContainsFunc(inside, func(x jellyfin.Stream) bool { return x.Text }) {
		ctx, cancel := context.WithTimeout(s.ctx, fromVideo)
		defer cancel()
		r := s.reader(ctx, false)
		defer r.Close()
		c, err := subs.NewComing(ctx, &inTurn{r: r}, media.Size, media.Container)
		// Both list the tracks in the order of the file.
		if err == nil && len(c.Tracks) == len(inside) {
			for i, t := range c.Tracks {
				if t.Readable() && inside[i].Text {
					readable[inside[i].Index] = i
				}
			}
		} else {
			s.e.Log.Info("the subtitles in a stream can't be read", "release", s.Source.Name, "container", media.Container, "tracks", len(inside), "err", err)
		}
		if len(readable) > 0 {
			s.subs.coming, s.subs.tracks = c, readable
			go s.collect(c, media.Size)
		}
	}
	// Nothing draws pictures in this video, so those can't be shown.
	media.Streams = slices.DeleteFunc(media.Streams, func(x jellyfin.Stream) bool {
		_, ok := readable[x.Index]
		return x.Type == "Subtitle" && !ok
	})
}

// beside lists the subtitles that come with a video: those that have its name, or are in
// a folder with its name. When it is the only video, all are.
func beside(files []*torrent.File, video int) []*Subtitle {
	names := make([]File, len(files))
	for i, f := range files {
		names[i] = File{f.DisplayPath(), f.Length()}
	}
	var out []*Subtitle
	for _, i := range besideOf(names, video) {
		name := path.Base(names[i].Path)
		x := &Subtitle{Key: "torrent:" + names[i].Path, Name: name, Torrent: true, file: files[i]}
		stem, own := strings.TrimSuffix(name, path.Ext(name)), trimExt(path.Base(names[video].Path))
		in := subs.ParseName(stem)
		if rest, ok := strings.CutPrefix(strings.ToLower(stem), strings.ToLower(own)); ok {
			in = subs.ParseSuffix(rest)
		}
		x.Lang, x.Forced, x.HI = in.Lang, in.Forced, in.HI
		out = append(out, x)
	}
	return out
}

func trimExt(name string) string { return strings.TrimSuffix(name, path.Ext(name)) }

func besideOf(files []File, video int) []int {
	is := func(name string, kinds ...string) bool {
		return slices.Contains(kinds, strings.ToLower(path.Ext(name)))
	}
	videos := 0
	for _, f := range files {
		// A sample or a trailer is much smaller.
		if is(f.Path, ".mkv", ".mp4", ".avi", ".m4v", ".mov", ".ts", ".webm", ".wmv", ".mpg") && f.Size > files[video].Size/5 {
			videos++
		}
	}
	own := strings.ToLower(trimExt(path.Base(files[video].Path)))
	var out []int
	for i, f := range files {
		if !is(f.Path, ".srt") || f.Size == 0 || f.Size > largestText {
			continue
		}
		at := strings.Split(strings.ToLower(f.Path), "/")
		named := strings.HasPrefix(at[len(at)-1], own+".") || slices.Contains(at[:len(at)-1], own)
		if videos <= 1 || named {
			out = append(out, i)
		}
	}
	return out
}

// Readable tells whether seer collects the text of a track in the video, by its number.
func (s *Stream) Readable(index int) bool { _, ok := s.subs.tracks[index]; return ok }

// TrackKey is the key of a track in the video.
func TrackKey(index int) string { return fmt.Sprintf("track:%d", index) }

// Inside is the text of a track in the video, as far as it came in.
func (s *Stream) Inside(index int) ([]subs.Cue, error) {
	i, ok := s.subs.tracks[index]
	if !ok {
		return nil, subs.ErrNotText
	}
	return s.subs.coming.Cues(s.subs.coming.Tracks[i])
}

// Subtitles are those that aren't in the video.
func (s *Stream) Subtitles() []Subtitle {
	s.subs.mu.Lock()
	defer s.subs.mu.Unlock()
	out := make([]Subtitle, 0, len(s.subs.list))
	for _, x := range s.subs.list {
		y := *x
		c := s.subs.changed[x.Key]
		y.Version = c.version
		switch {
		case c.on:
			y.Tags = subs.TagsOut
		case x.tagged || x.cues == nil && x.HI:
			y.Tags = subs.TagsIn
		case x.cues == nil:
			y.Tags = subs.TagsMaybe
		}
		out = append(out, y)
	}
	return out
}

// Cleaned tells whether a subtitle shows without its tags, and which version of it that is.
func (s *Stream) Cleaned(key string) (bool, int64) {
	s.subs.mu.Lock()
	defer s.subs.mu.Unlock()
	c := s.subs.changed[key]
	return c.on, c.version
}

// Clean has a subtitle show without what is for the hearing-impaired, except in the lines
// of keep: their places in what Look gave last.
func (s *Stream) Clean(ctx context.Context, key string, keep []int) error {
	cues, err := s.original(ctx, key)
	if err != nil {
		return err
	}
	s.subs.mu.Lock()
	defer s.subs.mu.Unlock()
	if seen, ok := s.subs.seen[key]; ok {
		cues = seen
	}
	kept := map[subs.Cue]bool{}
	for _, i := range keep {
		if i < 0 || i >= len(cues) {
			return ErrChanged
		}
		kept[lineOf(cues[i])] = true
	}
	s.change(key, cleaned{on: true, keep: kept})
	return nil
}

// Restore has it show as it came again. It tells whether it was cleaned.
func (s *Stream) Restore(key string) bool {
	s.subs.mu.Lock()
	defer s.subs.mu.Unlock()
	if !s.subs.changed[key].on {
		return false
	}
	s.change(key, cleaned{})
	return true
}

func (s *Stream) change(key string, to cleaned) {
	if s.subs.changed == nil {
		s.subs.changed = map[string]cleaned{}
	}
	to.version = s.subs.changed[key].version + 1
	s.subs.changed[key] = to
}

// lineOf leaves out the number, which can change while more comes in.
func lineOf(c subs.Cue) subs.Cue { c.Number = ""; return c }

// Look gives the lines of a subtitle as they came, and what each shows as now.
func (s *Stream) Look(ctx context.Context, key string) (came, now []subs.Cue, err error) {
	if came, err = s.original(ctx, key); err != nil {
		return nil, nil, err
	}
	s.subs.mu.Lock()
	defer s.subs.mu.Unlock()
	if s.subs.seen == nil {
		s.subs.seen = map[string][]subs.Cue{}
	}
	s.subs.seen[key] = came
	return came, s.subs.changed[key].apply(came), nil
}

func (c cleaned) apply(cues []subs.Cue) []subs.Cue {
	if !c.on {
		return cues
	}
	out := slices.Clone(cues)
	for i, x := range out {
		if !c.keep[lineOf(x)] {
			out[i].Text, _ = subs.StripHI(x.Text)
		}
	}
	return out
}

// Text is what a subtitle shows. A line of which nothing is left has no text.
func (s *Stream) Text(ctx context.Context, key string) ([]subs.Cue, error) {
	cues, err := s.original(ctx, key)
	if err != nil {
		return nil, err
	}
	s.subs.mu.Lock()
	c := s.subs.changed[key]
	s.subs.mu.Unlock()
	return c.apply(cues), nil
}

// AddSubtitle has the stream keep one until it ends, and gives its key.
func (s *Stream) AddSubtitle(x Subtitle, cues []subs.Cue) string {
	s.subs.mu.Lock()
	defer s.subs.mu.Unlock()
	s.subs.next++
	x.Key, x.Torrent, x.file = fmt.Sprintf("added:%d", s.subs.next), false, nil
	x.cues, x.tagged = cues, subs.CountHI(cues) > 0
	s.subs.list = append([]*Subtitle{&x}, s.subs.list...) // the newest first
	return x.Key
}

var errNoText = errors.New("this file of the torrent has no subtitles in it")

// ErrChanged is for lines that aren't there.
var ErrChanged = errors.New("this subtitle has changed, open it again")

// ErrNoSubtitle is for a key that nothing has.
var ErrNoSubtitle = errors.New("this subtitle is not there any more")

// original reads one as it came. A file of the torrent is fetched for that, and of a track
// in the video it is what came in so far.
func (s *Stream) original(ctx context.Context, key string) ([]subs.Cue, error) {
	if number, ok := strings.CutPrefix(key, "track:"); ok {
		index, err := strconv.Atoi(number)
		if err != nil {
			return nil, ErrNoSubtitle
		}
		return s.Inside(index)
	}
	s.subs.mu.Lock()
	i := slices.IndexFunc(s.subs.list, func(x *Subtitle) bool { return x.Key == key })
	if i < 0 {
		s.subs.mu.Unlock()
		return nil, ErrNoSubtitle
	}
	x := s.subs.list[i]
	cues := x.cues
	s.subs.mu.Unlock()
	if cues != nil {
		return cues, nil
	}
	ctx, cancel := context.WithTimeout(ctx, fromTorrent)
	defer cancel()
	defer context.AfterFunc(s.ctx, cancel)()
	r := x.file.NewReader()
	defer r.Close()
	r.SetContext(ctx)
	b, err := io.ReadAll(io.LimitReader(r, largestText))
	if err != nil {
		return nil, err
	}
	if cues = subs.ParseSRT(b); len(cues) == 0 {
		return nil, errNoText
	}
	tagged := subs.CountHI(cues) > 0
	s.subs.mu.Lock()
	x.cues, x.tagged = cues, tagged
	s.subs.mu.Unlock()
	return cues, nil
}

// Hash is what the subtitle sites know the video by (subs.Hash), "" when the parts for
// it don't come in.
func (s *Stream) Hash(ctx context.Context) string {
	s.mu.Lock()
	f := s.file
	s.mu.Unlock()
	const chunk = 64 << 10
	if f == nil || f.Length() < chunk {
		return ""
	}
	r := s.reader(ctx, false)
	defer r.Close()
	h := uint64(f.Length())
	buf := make([]byte, chunk)
	for _, off := range []int64{0, f.Length() - chunk} {
		if _, err := (&inTurn{r: r}).ReadAt(buf, off); err != nil {
			return ""
		}
		for i := 0; i < chunk; i += 8 {
			h += binary.LittleEndian.Uint64(buf[i:])
		}
	}
	return fmt.Sprintf("%016x", h)
}

// inTurn reads at places with a reader that jumps.
type inTurn struct {
	r  *reader
	mu sync.Mutex
}

func (t *inTurn) ReadAt(b []byte, off int64) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, err := t.r.Seek(off, io.SeekStart); err != nil {
		return 0, err
	}
	n, err := io.ReadFull(t.r, b)
	if errors.Is(err, io.ErrUnexpectedEOF) {
		err = io.EOF
	}
	return n, err
}

// collect reads the subtitles in the video as its parts come in, from where somebody
// watches. It asks for no parts itself, so the video doesn't wait for it.
func (s *Stream) collect(c *subs.Coming, size int64) {
	r := &arrived{s: s, size: size}
	for s.ctx.Err() == nil {
		from := r.missing()
		if from >= size { // there is nothing more to read from here on
			if !s.pause() {
				return
			}
			continue
		}
		r.begin = from
		err := c.Read(s.ctx, r, from, func(at int64) { r.have(from, at) })
		switch {
		case err == nil:
			r.have(from, size)
		case errors.Is(err, errElsewhere):
		case s.ctx.Err() == nil:
			s.e.Log.Info("the subtitles in a stream can't be read further", "release", s.Source.Name, "at", from, "err", err)
			r.have(from, from+1<<20) // what is after it may be fine
		}
	}
}

// lookAgain is how often it looks whether the next part has come in.
var lookAgain = 300 * time.Millisecond

func (s *Stream) pause() bool {
	select {
	case <-s.ctx.Done():
		return false
	case <-time.After(lookAgain):
		return true
	}
}

var errElsewhere = errors.New("they watch elsewhere now")

// arrived reads from the memory of a stream. It waits for a part that isn't there yet,
// until somebody goes on watching elsewhere.
type arrived struct {
	s     *Stream
	size  int64
	begin int64      // where it reads from this time
	done  [][2]int64 // what has been read, in order and apart from each other
}

// have adds to what has been read.
func (r *arrived) have(from, to int64) {
	if to <= from {
		return
	}
	var out [][2]int64
	for _, x := range r.done {
		if x[1] < from || x[0] > to {
			out = append(out, x)
		} else {
			from, to = min(from, x[0]), max(to, x[1])
		}
	}
	out = append(out, [2]int64{from, to})
	slices.SortFunc(out, func(a, b [2]int64) int { return int(min(max(a[0]-b[0], -1), 1)) })
	r.done = out
}

// missing is the first place from where they watch on that hasn't been read.
func (r *arrived) missing() int64 {
	r.s.mu.Lock()
	at := r.s.at
	r.s.mu.Unlock()
	for _, x := range r.done {
		if at >= x[0] && at < x[1] {
			return x[1]
		}
	}
	return at
}

func (r *arrived) ReadAt(b []byte, off int64) (int, error) {
	short := off+int64(len(b)) > r.size
	if short {
		b = b[:max(r.size-off, 0)]
	}
	n := 0
	length := r.s.t.Info().PieceLength
	for n < len(b) {
		at := r.s.file.Offset() + off + int64(n)
		index := int(at / length)
		k := r.s.memory.read(index, b[n:], at%length)
		if n += k; k > 0 {
			continue
		}
		if !r.s.pause() {
			return n, r.s.ctx.Err()
		}
		want := r.missing()
		if want < r.begin || r.s.pieceAt(want) > index {
			return n, errElsewhere
		}
	}
	if short {
		return n, io.EOF
	}
	return n, nil
}
