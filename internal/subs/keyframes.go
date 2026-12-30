package subs

import (
	"bufio"
	"cmp"
	"context"
	"encoding/binary"
	"io"
	"slices"
)

// Keyframe is a whole picture of a video, from which a player can start.
type Keyframe struct {
	At     float64 // seconds
	Offset int64   // where in the file it is, or shortly before it
}

const (
	idCueTime      = 0xB3
	trackTypeVideo = 1
)

// Keyframes lists the pictures that a file has in its index, in order. container is mkv,
// webm or mp4. There are none for a file without an index, or of another kind.
func Keyframes(ctx context.Context, r io.ReaderAt, size int64, container string) ([]Keyframe, error) {
	f := io.NewSectionReader(r, 0, size)
	var out []Keyframe
	var err error
	switch container {
	case "mkv", "webm":
		x := &mkvReader{ebmlReader: ebmlReader{r: bufio.NewReaderSize(f, 16<<10), s: f}, ctx: ctx, size: size, scale: 1_000_000}
		out, err = x.keyframes()
	case "mp4":
		var moov []byte
		if moov, err = readMoov(f); err == nil {
			out = moovKeyframes(moov)
		}
	}
	slices.SortFunc(out, func(a, b Keyframe) int { return cmp.Compare(a.At, b.At) })
	return out, err
}

// video is the number of the first video track, 0 when there is none. It comes before the
// first cluster.
func (x *mkvReader) video() (int64, error) {
	if err := x.seek(x.data); err != nil {
		return 0, err
	}
	for {
		id, size, err := x.header()
		if err != nil || id == idCluster {
			return 0, err
		}
		if id != idTracks {
			if err := x.skip(size); err != nil {
				return 0, err
			}
			continue
		}
		for end := x.pos + size; x.pos < end; {
			id, size, err := x.header()
			if err != nil {
				return 0, err
			}
			if id != idTrackEntry {
				if err := x.skip(size); err != nil {
					return 0, err
				}
				continue
			}
			t, kind, err := x.trackEntry(x.pos + size)
			if err != nil || kind == trackTypeVideo {
				return t.number, err
			}
		}
		return 0, nil
	}
}

func (x *mkvReader) keyframes() ([]Keyframe, error) {
	if err := x.open(); err != nil {
		return nil, err
	}
	video, err := x.video()
	if err != nil || video == 0 || x.cuesAt <= 0 || x.cuesAt >= x.size {
		return nil, err
	}
	if err := x.seek(x.cuesAt); err != nil {
		return nil, err
	}
	id, size, err := x.header()
	if err != nil || id != idCues || size < 0 {
		return nil, err
	}
	var out []Keyframe
	var time, track int64
	for end := x.pos + size; x.pos < end; {
		if err := x.ctx.Err(); err != nil {
			return nil, err
		}
		id, size, err := x.header()
		if err != nil {
			return nil, err
		}
		switch id {
		case idCuePoint, idCuePositions: // look inside
		case idCueTime:
			time, err = x.uint(size)
		case idCueTrack:
			track, err = x.uint(size)
		case idCueCluster: // which comes after the track
			var at int64
			if at, err = x.uint(size); track == video {
				out = append(out, Keyframe{float64(time) * float64(x.scale) / 1e9, x.data + at})
			}
		default:
			err = x.skip(size)
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// moovKeyframes reads them from the tables of an MP4.
func moovKeyframes(moov []byte) []Keyframe {
	var out []Keyframe
	children(moov, func(typ string, trak []byte) {
		hdlr := findBox(trak, "mdia/hdlr")
		if typ != "trak" || out != nil || len(hdlr) < 12 || string(hdlr[8:12]) != "vide" {
			return
		}
		scale, stbl := timescale(findBox(trak, "mdia/mdhd")), findBox(trak, "mdia/minf/stbl")
		stsz := findBox(stbl, "stsz")
		if scale == 0 || len(stsz) < 12 {
			return
		}
		same, count := int64(binary.BigEndian.Uint32(stsz[4:])), int(binary.BigEndian.Uint32(stsz[8:]))
		var sizes [][]uint32
		if same == 0 {
			if sizes = table(stsz[4:], 1); len(sizes) < count {
				return
			}
		}
		whole := map[int]bool{}
		for _, row := range table(findBox(stbl, "stss"), 1) {
			whole[int(row[0])-1] = true
		}
		var chunks []int64
		for _, row := range table(findBox(stbl, "stco"), 1) {
			chunks = append(chunks, int64(row[0]))
		}
		for _, row := range table(findBox(stbl, "co64"), 2) {
			chunks = append(chunks, int64(row[0])<<32|int64(row[1]))
		}
		perChunk := table(findBox(stbl, "stsc"), 3)
		if len(whole) == 0 || len(perChunk) == 0 {
			return
		}
		lasts, later := runs{rows: table(findBox(stbl, "stts"), 2)}, runs{rows: table(findBox(stbl, "ctts"), 2)}
		time := mp4Offset(trak, timescale(findBox(moov, "mvhd")), scale)
		i, run := 0, 0
		for c, offset := range chunks {
			for run+1 < len(perChunk) && int(perChunk[run+1][0]) <= c+1 {
				run++
			}
			for range perChunk[run][1] {
				if i >= count {
					return
				}
				shows := int64(int32(later.next())) //nolint:gosec // can be negative
				if whole[i] {
					out = append(out, Keyframe{max(float64(time+shows)/float64(scale), 0), offset})
				}
				time += int64(lasts.next())
				if same > 0 {
					offset += same
				} else {
					offset += int64(sizes[i][0])
				}
				i++
			}
		}
	})
	return out
}

// runs goes through a table of values that each count for a number of samples.
type runs struct {
	rows [][]uint32
	used uint32
}

func (r *runs) next() uint32 {
	for len(r.rows) > 0 && r.used >= r.rows[0][0] {
		r.rows, r.used = r.rows[1:], 0
	}
	if len(r.rows) == 0 {
		return 0
	}
	r.used++
	return r.rows[0][1]
}
