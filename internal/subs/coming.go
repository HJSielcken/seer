package subs

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Coming collects the text of the subtitle tracks in a video of which the parts come
// in one by one, in the order in which somebody watches it.
type Coming struct {
	Tracks []Track // those of text, in the order of the file

	size    int64
	samples []comingSample // of an MP4, which says where each is, in the order of the file
	scale   int64          // of a Matroska file: ns per unit of its times
	first   int64          // and where its first cluster is

	mu     sync.Mutex
	blocks map[int64]map[int64]block // by track and start
	cues   map[int64]map[int64]Cue   // of an MP4, by track and place
}

type comingSample struct {
	mp4Sample
	track int64
}

// NewComing reads what tracks there are. container is mkv, webm or mp4. Of others it
// knows no subtitles.
func NewComing(ctx context.Context, r io.ReaderAt, size int64, container string) (*Coming, error) {
	c := &Coming{size: size, blocks: map[int64]map[int64]block{}, cues: map[int64]map[int64]Cue{}}
	file := func() *io.SectionReader { return io.NewSectionReader(r, 0, size) }
	switch container {
	case "mkv", "webm":
		tracks, err := parseMKV(bufio.NewReaderSize(file(), 64<<10))
		if err != nil {
			return nil, err
		}
		x := c.reader(ctx, r)
		if err := x.open(); err != nil {
			return nil, err
		}
		c.Tracks, c.scale, c.first = tracks, x.scale, x.pos
	case "mp4":
		moov, err := readMoov(file())
		if err != nil {
			return nil, err
		}
		// ffmpeg counts the names of the chapters as something else.
		c.Tracks = slices.DeleteFunc(moovTracks(moov), func(t Track) bool { return t.Codec == "text" })
		for _, t := range c.Tracks {
			if !t.Text() {
				continue
			}
			list, err := mp4Samples(moov, t.number)
			if err != nil {
				continue // it stays empty
			}
			for _, x := range list {
				c.samples = append(c.samples, comingSample{x, t.number})
			}
		}
		slices.SortFunc(c.samples, func(a, b comingSample) int { return cmp.Compare(a.offset, b.offset) })
	}
	return c, nil
}

// Readable tells whether the text of a track can be collected. Unlike Track.Text it
// also is for styled text, of which only what it says is left.
func (t Track) Readable() bool {
	return t.encoding.kind != encodingUnknown && (t.Text() || t.styled() || t.Codec == "S_TEXT/WEBVTT")
}

func (t Track) styled() bool { return t.Codec == "S_TEXT/ASS" || t.Codec == "S_TEXT/SSA" }

func (c *Coming) reader(ctx context.Context, r io.ReaderAt) *mkvReader {
	f := io.NewSectionReader(r, 0, c.size)
	return &mkvReader{ebmlReader: ebmlReader{r: bufio.NewReaderSize(f, 4<<10), s: f}, ctx: ctx, size: c.size, scale: 1_000_000}
}

// Read collects from a place in the file on, until its end. at hears how far it is.
// An error of r ends it, such as when somebody jumped to elsewhere.
func (c *Coming) Read(ctx context.Context, r io.ReaderAt, from int64, at func(int64)) error {
	if c.scale == 0 {
		return c.readMP4(ctx, r, from, at)
	}
	x := c.reader(ctx, r)
	pos := max(from, c.first)
	for {
		if err := x.nextCluster(r, pos); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		err := c.clusters(x, at)
		if !errors.Is(err, errNotMKV) {
			return err
		}
		// Those bytes only looked like a cluster, or the file is damaged there.
		pos = max(x.pos, pos+1)
	}
}

func (c *Coming) readMP4(ctx context.Context, r io.ReaderAt, from int64, at func(int64)) error {
	i, _ := slices.BinarySearchFunc(c.samples, from, func(x comingSample, from int64) int { return cmp.Compare(x.offset, from) })
	for _, x := range c.samples[i:] {
		if err := ctx.Err(); err != nil {
			return err
		}
		cue, err := x.read(r)
		if err != nil {
			return err
		}
		c.mu.Lock()
		if c.cues[x.track] == nil {
			c.cues[x.track] = map[int64]Cue{}
		}
		c.cues[x.track][x.offset] = cue
		c.mu.Unlock()
		at(x.offset + x.size)
	}
	return nil
}

var clusterID = binary.BigEndian.AppendUint32(nil, idCluster)

// nextCluster goes to the first cluster from a place on.
func (x *mkvReader) nextCluster(r io.ReaderAt, pos int64) error {
	buf := make([]byte, 64<<10)
	for {
		if err := x.ctx.Err(); err != nil {
			return err
		}
		n, err := r.ReadAt(buf[:min(int64(len(buf)), max(x.size-pos, 0))], pos)
		if n < len(clusterID) {
			return cmp.Or(err, io.EOF)
		}
		for off := 0; ; {
			i := bytes.Index(buf[off:n], clusterID)
			if i < 0 {
				break
			}
			// A cluster starts with its time, or with a checksum before that.
			at := pos + int64(off+i)
			if err := x.seek(at); err != nil {
				return err
			}
			_, _, _ = x.header()
			if id, size, err := x.header(); err == nil && (id == idTimestamp && size <= 8 || id == 0xBF && size == 4) {
				return x.seek(at)
			} else if err != nil && !errors.Is(err, errNotMKV) {
				return err
			}
			off += i + 1
		}
		pos += int64(n - len(clusterID) + 1) // one can be on the edge
	}
}

// clusters goes through the clusters from where x is.
func (c *Coming) clusters(x *mkvReader, at func(int64)) error {
	wanted := func(track int64) bool {
		return slices.ContainsFunc(c.Tracks, func(t Track) bool { return t.number == track && t.Readable() })
	}
	var time int64
	for {
		if err := x.ctx.Err(); err != nil {
			return err
		}
		at(x.pos)
		id, size, err := x.header()
		if err == nil {
			switch id {
			case idCluster: // look inside
			case idTimestamp:
				time, err = x.uint(size)
			case idSimpleBlock:
				var b block
				var track int64
				var ok bool
				if b, track, ok, err = x.blockOf(size, time, wanted); ok {
					c.add(track, b)
				}
			case idBlockGroup:
				err = c.group(x, x.pos+size, time, wanted)
			default:
				err = x.skip(size)
			}
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (c *Coming) group(x *mkvReader, end, time int64, wanted func(int64) bool) error {
	b, track, ours, duration := block{}, int64(0), false, int64(-1)
	for x.pos < end {
		id, size, err := x.header()
		if err != nil {
			return err
		}
		switch id {
		case idBlock:
			if b, track, ours, err = x.blockOf(size, time, wanted); err == nil && !ours {
				return x.skip(end - x.pos)
			}
		case idBlockDuration:
			duration, err = x.uint(size)
		default:
			err = x.skip(size)
		}
		if err != nil {
			return err
		}
	}
	if ours {
		b.duration = duration
		c.add(track, b)
	}
	return nil
}

func (c *Coming) add(track int64, b block) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.blocks[track] == nil {
		c.blocks[track] = map[int64]block{}
	}
	// Styled text can have more than one at a time.
	key := b.start << 8
	for c.blocks[track][key].data != nil && !bytes.Equal(c.blocks[track][key].data, b.data) {
		key++
	}
	c.blocks[track][key] = b
}

// Cues is what there is so far of a track, in order.
func (c *Coming) Cues(t Track) ([]Cue, error) {
	c.mu.Lock()
	var list []block
	for _, b := range c.blocks[t.number] {
		list = append(list, b)
	}
	type placed struct {
		at  int64
		cue Cue
	}
	var cues []placed
	for at, cue := range c.cues[t.number] {
		cues = append(cues, placed{at, cue})
	}
	c.mu.Unlock()
	if c.scale == 0 {
		slices.SortFunc(cues, func(a, b placed) int { return cmp.Compare(a.at, b.at) })
		out := make([]Cue, 0, len(cues))
		for _, x := range cues {
			if x.cue.Text != "" {
				out = append(out, x.cue)
			}
		}
		return out, nil
	}
	slices.SortFunc(list, func(a, b block) int { return cmp.Or(cmp.Compare(a.start, b.start), bytes.Compare(a.data, b.data)) })
	text := func(s string) string { return s }
	if t.styled() {
		text = plainStyled
	}
	return blockCues(list, t.encoding, c.scale, text)
}

var (
	reDrawing  = regexp.MustCompile(`\{[^}]*\\p[1-9][^}]*\}`)
	reOverride = regexp.MustCompile(`\{[^}]*\}`)
	assBreaks  = strings.NewReplacer(`\N`, "\n", `\n`, "\n", `\h`, " ")
)

// plainStyled is what a line of styled text says. In a Matroska file it is its number,
// layer, style, name, three margins and effect, and then the text.
func plainStyled(s string) string {
	parts := strings.SplitN(s, ",", 9)
	if len(parts) < 9 || reDrawing.MatchString(parts[8]) {
		return ""
	}
	return assBreaks.Replace(reOverride.ReplaceAllString(parts[8], ""))
}
