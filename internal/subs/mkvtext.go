package subs

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/zlib"
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"time"
)

// ErrNotText is returned for subtitle tracks that are pictures or styled.
var ErrNotText = errors.New("seer can't open subtitles made of pictures or styled text")

// More Matroska element ids, for reading the subtitles themselves.
const (
	idSeekHead       = 0x114D9B74
	idSeek           = 0x4DBB
	idSeekID         = 0x53AB
	idSeekPosition   = 0x53AC
	idInfo           = 0x1549A966
	idTimestampScale = 0x2AD7B1
	idTimestamp      = 0xE7
	idSimpleBlock    = 0xA3
	idBlockGroup     = 0xA0
	idBlock          = 0xA1
	idBlockDuration  = 0x9B
	idCues           = 0x1C53BB6B
	idCuePoint       = 0xBB
	idCuePositions   = 0xB7
	idCueTrack       = 0xF7
	idCueCluster     = 0xF1
	idCueRelative    = 0xF0
	idEncoding       = 0x6240
	idCompression    = 0x5034
	idCompAlgo       = 0x4254
	idCompSettings   = 0x4255
	idEncryption     = 0x5035
)

// ErrNoIndex is returned when a file doesn't say where its subtitles are.
var ErrNoIndex = errors.New("the video has no index of its subtitles")

// contentEncoding is how the blocks of a track are packed.
type contentEncoding struct {
	kind   encodingKind
	prefix string // header stripping: what to put back in front
}

type encodingKind int

const (
	encodingNone encodingKind = iota
	encodingZlib
	encodingStripped
	encodingUnknown
)

func (e *ebmlReader) contentEncodings(end int64) (contentEncoding, error) {
	var out contentEncoding
	n := 0
	for e.pos < end {
		id, size, err := e.header()
		if err != nil {
			return out, err
		}
		switch id {
		case idEncoding:
			if n++; n > 1 {
				out.kind = encodingUnknown
			}
			// Its children follow.
		case idCompression:
			if out.kind == encodingNone {
				out.kind = encodingZlib // the default algorithm
			}
		case idEncryption:
			out.kind = encodingUnknown
			err = e.skip(size)
		case idCompAlgo:
			var v int64
			v, err = e.uint(size)
			switch {
			case out.kind == encodingUnknown:
			case v == 0:
				out.kind = encodingZlib
			case v == 3:
				out.kind = encodingStripped
			default:
				out.kind = encodingUnknown
			}
		case idCompSettings:
			var b []byte
			b, err = e.bytes(size)
			out.prefix = string(b)
		default:
			err = e.skip(size)
		}
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

func (c contentEncoding) decode(b []byte) ([]byte, error) {
	switch c.kind {
	case encodingNone:
		return b, nil
	case encodingStripped:
		return append([]byte(c.prefix), b...), nil
	case encodingZlib:
		z, err := zlib.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		return io.ReadAll(io.LimitReader(z, 1<<20))
	}
	return nil, ErrNotText
}

// block is one subtitle as stored, in units of the timestamp scale.
type block struct {
	start, duration int64 // duration -1 when not stored
	data            []byte
}

// MKVText reads the subtitles of a text track of a Matroska file. With an
// index of the track's subtitles it reads only those; otherwise it walks
// through the whole file, skipping the pictures and sound. progress is told
// how far it is, from 0 to 1.
func MKVText(ctx context.Context, path string, t Track, progress func(float64)) ([]Cue, error) {
	if !t.Text() || t.encoding.kind == encodingUnknown {
		return nil, ErrNotText
	}
	return mkvText(ctx, path, t, progress, true)
}

// MKVIndexedText is MKVText for files with an index, which takes a moment.
// For other files it returns ErrNoIndex.
func MKVIndexedText(ctx context.Context, path string, t Track) ([]Cue, error) {
	if !t.Text() || t.encoding.kind == encodingUnknown {
		return nil, ErrNotText
	}
	return mkvText(ctx, path, t, nil, false)
}

func mkvText(ctx context.Context, path string, t Track, progress func(float64), walk bool) ([]Cue, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	x := &mkvReader{ebmlReader: ebmlReader{r: bufio.NewReaderSize(f, 8<<10), s: f}, ctx: ctx, track: t.number,
		size: fi.Size(), scale: 1_000_000, progress: progress}
	if err := x.open(); err != nil {
		return nil, err
	}
	blocks, err := x.indexed()
	if err != nil || len(blocks) == 0 {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !walk {
			return nil, ErrNoIndex
		}
		if blocks, err = x.walk(); err != nil {
			return nil, err
		}
	}
	return x.cues(blocks, t.encoding)
}

type mkvReader struct {
	ebmlReader
	ctx      context.Context
	track    int64
	size     int64
	scale    int64 // ns per timestamp unit
	data     int64 // where the segment's children start
	cuesAt   int64 // position of the index, 0 when unknown
	progress func(float64)
}

// open reads up to the first cluster.
func (x *mkvReader) open() error {
	id, size, err := x.header()
	if err != nil || id != idEBML {
		return errNotMKV
	}
	if err := x.skip(size); err != nil {
		return err
	}
	if id, _, err = x.header(); err != nil || id != idSegment {
		return errNotMKV
	}
	x.data = x.pos
	var seekID int64
	for {
		at := x.pos
		id, size, err := x.header()
		if err != nil {
			return err
		}
		switch id {
		case idCluster:
			return x.seek(at)
		case idCues:
			x.cuesAt = at
			err = x.skip(size)
		case idSeekHead, idSeek, idInfo: // look inside
		case idSeekID:
			seekID, err = x.uint(size)
		case idSeekPosition:
			var v int64
			if v, err = x.uint(size); seekID == idCues {
				x.cuesAt = x.data + v
			}
		case idTimestampScale:
			if x.scale, err = x.uint(size); x.scale <= 0 {
				return errNotMKV
			}
		default:
			err = x.skip(size)
		}
		if err != nil {
			return err
		}
	}
}

type cueRef struct{ cluster, relative int64 }

// MKVLines counts the subtitles of every track that the index of a Matroska
// file lists, by track number, without reading them.
func MKVLines(path string) (map[int64]int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	x := &mkvReader{ebmlReader: ebmlReader{r: bufio.NewReaderSize(f, 8<<10), s: f}, ctx: context.Background(), size: fi.Size(), scale: 1_000_000}
	if err := x.open(); err != nil {
		return nil, err
	}
	all, err := x.positions()
	if err != nil {
		return nil, err
	}
	out := map[int64]int{}
	for track, refs := range all {
		// Without exact places, there is one for many subtitles.
		if !slices.ContainsFunc(refs, func(r cueRef) bool { return r.relative < 0 }) {
			slices.SortFunc(refs, func(a, b cueRef) int {
				return cmp.Or(cmp.Compare(a.cluster, b.cluster), cmp.Compare(a.relative, b.relative))
			})
			out[track] = len(slices.Compact(refs))
		}
	}
	return out, nil
}

// index lists where the subtitles of the track are, if the file says so.
func (x *mkvReader) index() ([]cueRef, error) {
	all, err := x.positions()
	refs := all[x.track]
	if err != nil || slices.ContainsFunc(refs, func(r cueRef) bool { return r.relative < 0 }) {
		return nil, err // no exact places: walking is as fast
	}
	return refs, nil
}

// positions reads the index: where the blocks of each track are.
func (x *mkvReader) positions() (map[int64][]cueRef, error) {
	if x.cuesAt <= 0 || x.cuesAt >= x.size {
		return nil, nil
	}
	if err := x.seek(x.cuesAt); err != nil {
		return nil, err
	}
	id, size, err := x.header()
	if err != nil || id != idCues || size < 0 {
		return nil, err
	}
	refs := map[int64][]cueRef{}
	for end := x.pos + size; x.pos < end; {
		id, size, err := x.header()
		if err != nil {
			return nil, err
		}
		switch id {
		case idCuePoint:
		case idCuePositions:
			ref, track := cueRef{relative: -1}, int64(0)
			for end := x.pos + size; x.pos < end; {
				id, size, err := x.header()
				if err != nil {
					return nil, err
				}
				switch id {
				case idCueTrack:
					track, err = x.uint(size)
				case idCueCluster:
					ref.cluster, err = x.uint(size)
				case idCueRelative:
					ref.relative, err = x.uint(size)
				default:
					err = x.skip(size)
				}
				if err != nil {
					return nil, err
				}
			}
			refs[track] = append(refs[track], ref)
		default:
			if err := x.skip(size); err != nil {
				return nil, err
			}
		}
	}
	return refs, nil
}

// indexed reads the blocks the index points at. It returns an error when the
// index turns out to be wrong.
func (x *mkvReader) indexed() ([]block, error) {
	start := x.pos
	defer func() { _ = x.seek(start) }()
	refs, err := x.index()
	if err != nil || len(refs) == 0 {
		return nil, err
	}
	slices.SortFunc(refs, func(a, b cueRef) int {
		return int(min(max(a.cluster+a.relative-b.cluster-b.relative, -1), 1))
	})
	refs = slices.Compact(refs)
	var (
		out         []block
		cluster     = int64(-1)
		children    int64
		clusterTime int64
	)
	for _, ref := range refs {
		if err := x.ctx.Err(); err != nil {
			return nil, err
		}
		if ref.cluster != cluster {
			if err := x.seek(x.data + ref.cluster); err != nil {
				return nil, err
			}
			id, _, err := x.header()
			if err != nil || id != idCluster {
				return nil, errNotMKV
			}
			cluster, children = ref.cluster, x.pos
			for { // the timestamp comes first, but for a checksum
				id, size, err := x.header()
				if err != nil || id == idSimpleBlock || id == idBlockGroup {
					return nil, errNotMKV
				}
				if id == idTimestamp {
					if clusterTime, err = x.uint(size); err != nil {
						return nil, err
					}
					break
				}
				if err := x.skip(size); err != nil {
					return nil, err
				}
			}
		}
		if err := x.seek(children + ref.relative); err != nil {
			return nil, err
		}
		id, size, err := x.header()
		if err != nil || (id != idSimpleBlock && id != idBlockGroup) || size < 0 {
			return nil, errNotMKV
		}
		b, ok := block{duration: -1}, false
		if id == idSimpleBlock {
			b, ok, err = x.block(size, clusterTime)
		} else {
			for end := x.pos + size; x.pos < end && err == nil; {
				var id, size int64
				if id, size, err = x.header(); err != nil {
					break
				}
				switch id {
				case idBlock:
					d := b.duration
					b, ok, err = x.block(size, clusterTime)
					b.duration = d
				case idBlockDuration:
					b.duration, err = x.uint(size)
				default:
					err = x.skip(size)
				}
			}
		}
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errNotMKV
		}
		out = append(out, b)
		x.report()
	}
	return out, nil
}

// block reads a block and reports whether it belongs to the track.
func (x *mkvReader) block(size, clusterTime int64) (block, bool, error) {
	b, _, ok, err := x.blockOf(size, clusterTime, func(track int64) bool { return track == x.track })
	return b, ok, err
}

// blockOf reads a block of one of the wanted tracks, and which of them that is. It
// skips those of the others.
func (x *mkvReader) blockOf(size, clusterTime int64, wanted func(int64) bool) (block, int64, bool, error) {
	end := x.pos + size
	track, _, err := x.vint(false)
	if err != nil {
		return block{}, 0, false, err
	}
	if !wanted(track) {
		return block{}, track, false, x.skip(end - x.pos)
	}
	b, err := x.bytes(end - x.pos)
	if err != nil {
		return block{}, track, false, err
	}
	if len(b) < 3 || b[2]&0x06 != 0 { // laced: not used for subtitles
		return block{}, track, false, errNotMKV
	}
	return block{start: clusterTime + int64(int16(uint16(b[0])<<8|uint16(b[1]))), duration: -1, data: b[3:]}, track, true, nil
}

// walk goes through every cluster. Containers are entered by just reading on,
// so clusters of unknown size need no special care.
func (x *mkvReader) walk() ([]block, error) {
	var (
		out         []block
		clusterTime int64
		current     = -1 // the block of this group that is ours
		duration    = int64(-1)
	)
	for {
		if err := x.ctx.Err(); err != nil {
			return nil, err
		}
		id, size, err := x.header()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		switch id {
		case idCluster:
			x.report()
		case idTimestamp:
			clusterTime, err = x.uint(size)
		case idBlockGroup:
			current, duration = -1, -1
		case idBlock, idSimpleBlock:
			if id == idSimpleBlock {
				duration = -1
			}
			var b block
			var ok bool
			if b, ok, err = x.block(size, clusterTime); ok {
				b.duration = duration
				current = len(out)
				out = append(out, b)
			}
			if id == idSimpleBlock {
				current = -1
			}
		case idBlockDuration:
			if duration, err = x.uint(size); current >= 0 {
				out[current].duration = duration
			}
		default:
			err = x.skip(size)
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return out, nil // cut off
		}
		if err != nil {
			return nil, err
		}
	}
}

func (x *mkvReader) report() {
	if x.progress != nil && x.size > 0 {
		x.progress(min(float64(x.pos)/float64(x.size), 1))
	}
}

func (x *mkvReader) cues(blocks []block, enc contentEncoding) ([]Cue, error) {
	return blockCues(blocks, enc, x.scale, func(s string) string { return s })
}

// blockCues makes text of blocks. scale is how many ns a unit of their time is, and
// text gets out of a block what it says.
func blockCues(blocks []block, enc contentEncoding, scale int64, text func(string) string) ([]Cue, error) {
	slices.SortStableFunc(blocks, func(a, b block) int { return int(min(max(a.start-b.start, -1), 1)) })
	out := make([]Cue, 0, len(blocks))
	for i, b := range blocks {
		data, err := enc.decode(b.data)
		if err != nil {
			return nil, err
		}
		d := time.Duration(b.duration * scale)
		if b.duration < 0 { // until the next one, at most 5 seconds
			d = 5 * time.Second
			if i+1 < len(blocks) {
				d = min(d, time.Duration((blocks[i+1].start-b.start)*scale))
			}
		}
		start := time.Duration(b.start * scale)
		if t := strings.TrimSpace(text(strings.TrimRight(Decode(data), "\x00"))); t != "" {
			out = append(out, Cue{Timing: srtTiming(start, start+d), Text: t})
		}
	}
	return out, nil
}
